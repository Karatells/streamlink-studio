package studio

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Karatells/streamlink-studio/internal/chat"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/httpx"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/util"
)

// Storage rules keep the recordings folder from filling the disk. They only
// ever touch the Recordings list: the Saved file manager is the place for
// things that must be kept.

const gib = int64(1) << 30

// CleanupItem is one recording that the storage rules delete.
type CleanupItem struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"` // including the chat files
	ModTime time.Time `json:"mod_time"`
	Reason  string    `json:"reason"` // age | quota | low_disk
}

// CleanupPlan lists what the storage rules would delete now.
type CleanupPlan struct {
	Items     []CleanupItem `json:"items"`
	Count     int           `json:"count"`
	Size      int64         `json:"size"`
	LibSize   int64         `json:"lib_size"`   // all recordings
	LibCount  int           `json:"lib_count"`  //
	FreeAfter int64         `json:"free_after"` // free space once the plan ran (-1: unknown)
}

// CleanupRules are the thresholds a plan is made from (0 = rule off).
type CleanupRules struct {
	Days      int    `json:"days"`
	MaxGB     int    `json:"max_gb"`
	MinFreeGB int    `json:"min_free_gb"`
	Action    string `json:"min_free_action"` // warn | clean
}

// RulesFrom takes the storage rules out of the settings.
func RulesFrom(s store.Settings) CleanupRules {
	a := s.MinFreeAction
	if a != "clean" {
		a = "warn"
	}
	return CleanupRules{Days: s.RetainDays, MaxGB: s.RetainMaxGB, MinFreeGB: s.MinFreeGB, Action: a}
}

func (r CleanupRules) Any() bool {
	return r.Days > 0 || r.MaxGB > 0 || (r.MinFreeGB > 0 && r.Action == "clean")
}

// BusyFile: being recorded, or read / written by a running or queued job.
func (m *Manager) BusyFile(ref string) bool { return m.BusyErr(ref) != nil }

// BusyErr explains why a file (or a folder with such a file inside) must not be
// deleted or moved right now; nil = it is free.
func (m *Manager) BusyErr(ref string) error {
	if m.ActiveFile(ref) {
		return httpx.NewError(409, "file is being recorded")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.uses(ref) {
			return httpx.NewError(409, "file is being processed")
		}
	}
	return nil
}

// PlanCleanup works out which recordings the rules would delete right now.
func (m *Manager) PlanCleanup(r CleanupRules, now time.Time) CleanupPlan {
	type file struct {
		name string
		size int64
		mod  time.Time
		busy bool
	}
	var files []file
	var total int64
	es, _ := os.ReadDir(m.Config.RecDir)
	for _, e := range es {
		n := e.Name()
		if e.IsDir() || !fsutil.IsMedia(n) || strings.HasPrefix(n, ".") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		size := fi.Size()
		for _, f := range chat.FormatsOf(m.Config.RecDir, n) { // chat files go with their video
			if cfi, err := os.Stat(filepath.Join(m.Config.RecDir, chat.Name(chat.Stem(n), f))); err == nil {
				size += cfi.Size()
			}
		}
		total += size
		files = append(files, file{n, size, fi.ModTime(), m.BusyFile(n)})
	}
	plan := CleanupPlan{Items: []CleanupItem{}, LibSize: total, LibCount: len(files), FreeAfter: -1}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) }) // oldest first
	picked := map[string]bool{}
	var freed int64
	pick := func(f file, reason string) {
		picked[f.name] = true
		freed += f.size
		plan.Items = append(plan.Items, CleanupItem{Name: f.name, Size: f.size, ModTime: f.mod, Reason: reason})
	}
	if r.Days > 0 {
		cutoff := now.AddDate(0, 0, -r.Days)
		for _, f := range files {
			if !f.busy && f.mod.Before(cutoff) {
				pick(f, "age")
			}
		}
	}
	if r.MaxGB > 0 {
		limit := int64(r.MaxGB) * gib
		for _, f := range files {
			if total-freed <= limit {
				break
			}
			if !f.busy && !picked[f.name] {
				pick(f, "quota")
			}
		}
	}
	d := fsutil.Disk(m.Config.RecDir)
	if d != nil {
		plan.FreeAfter = int64(d.Free)
		if r.MinFreeGB > 0 && r.Action == "clean" {
			need := int64(r.MinFreeGB)*gib - int64(d.Free)
			for _, f := range files {
				if need-freed <= 0 {
					break
				}
				if !f.busy && !picked[f.name] {
					pick(f, "low_disk")
				}
			}
		}
		plan.FreeAfter = int64(d.Free) + freed
	}
	for _, it := range plan.Items {
		plan.Count++
		plan.Size += it.Size
	}
	return plan
}

// RemoveRecording deletes a recording with everything that belongs to it.
func (m *Manager) RemoveRecording(name string) error {
	if err := os.Remove(filepath.Join(m.Config.RecDir, name)); err != nil && !os.IsNotExist(err) {
		return err
	}
	chat.Remove(m.Config.RecDir, name)
	m.meta.remove(name)
	return nil
}

// RunCleanup deletes what the plan lists. Returns the number of files and bytes.
func (m *Manager) RunCleanup(r CleanupRules) (int, int64) {
	if r.MinFreeGB > 0 && r.Action == "clean" { // the trash goes before anything still in the library
		if d := fsutil.Disk(m.Config.RecDir); d != nil {
			if freed := m.trashForSpace(int64(r.MinFreeGB)*gib - int64(d.Free)); freed > 0 {
				m.Log.Add(store.Channel{}, "cleanup", "info", "storage cleanup: trash emptied for space, "+util.FormatBytes(freed)+" freed", "")
			}
		}
	}
	plan := m.PlanCleanup(r, time.Now())
	n, size := 0, int64(0)
	for _, it := range plan.Items {
		if m.BusyFile(it.Name) { // became busy meanwhile
			continue
		}
		if m.RemoveRecording(it.Name) == nil {
			n++
			size += it.Size
		}
	}
	if n > 0 {
		m.LibraryChanged()
		m.Counters.Add("streamlink_studio_cleanup_files_total", float64(n))
		m.Counters.Add("streamlink_studio_cleanup_bytes_total", float64(size))
		m.Log.Add(store.Channel{}, "cleanup", "info", fmt.Sprintf("storage cleanup: %d recordings deleted, %s freed", n, util.FormatBytes(size)), "")
	}
	return n, size
}

var lowNotified struct {
	sync.Mutex
	at time.Time
}

// storageOnce is one pass of the background job.
func (m *Manager) storageOnce() {
	s := m.Store.Settings()
	m.expireTrash(time.Now())
	r := RulesFrom(s)
	if s.RetainAuto && r.Any() {
		if n, size := m.RunCleanup(r); n > 0 {
			m.Notes.Notify("cleanup_done", "", map[string]string{"count": strconv.Itoa(n), "size": util.FormatBytes(size)}, "")
		}
	}
	if r.MinFreeGB > 0 {
		if d := fsutil.Disk(m.Config.RecDir); d != nil && int64(d.Free) < int64(r.MinFreeGB)*gib {
			lowNotified.Lock()
			due := time.Since(lowNotified.at) > 6*time.Hour
			if due {
				lowNotified.at = time.Now()
			}
			lowNotified.Unlock()
			if due {
				m.Notes.Notify("disk_low", "", map[string]string{"free": util.FormatBytes(int64(d.Free)), "limit": fmt.Sprintf("%d GB", r.MinFreeGB)}, "")
			}
		}
	}
}

// RunStorage runs the storage rules in the background.
func (m *Manager) RunStorage(ctx context.Context) {
	t := time.NewTimer(2 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		m.storageOnce()
		t.Reset(15 * time.Minute)
	}
}
