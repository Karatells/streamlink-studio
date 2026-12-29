package studio

import (
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/util"
)

// HealthCheck is one line of the health report.
type HealthCheck struct {
	ID     string `json:"id"`
	Status string `json:"status"` // ok | warn | error
	Detail string `json:"detail,omitempty"`
}

// Health is the health report of the panel.
type Health struct {
	Status string        `json:"status"`
	Checks []HealthCheck `json:"checks"`
	Uptime float64       `json:"uptime_seconds"`
}

// HealthRank orders the states: 0 ok, 1 warn, 2 error.
func HealthRank(s string) int {
	switch s {
	case "error":
		return 2
	case "warn":
		return 1
	}
	return 0
}

func writable(dir string) error {
	f, err := os.CreateTemp(dir, ".health-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

// Health evaluates everything that can silently stop recordings.
func (m *Manager) Health() Health {
	var cs []HealthCheck
	add := func(id, st, detail string) { cs = append(cs, HealthCheck{id, st, detail}) }

	if t := m.lastTick.Load(); t == 0 {
		add("poller", "warn", "not started yet")
	} else if age := time.Since(time.Unix(0, t)); age > 30*time.Second {
		add("poller", "error", "last tick "+age.Round(time.Second).String()+" ago")
	} else {
		add("poller", "ok", "")
	}
	for _, d := range []struct{ id, dir string }{{"data_dir", m.Config.DataDir}, {"rec_dir", m.Config.RecDir}} {
		if err := writable(d.dir); err != nil {
			add(d.id, "error", err.Error())
		} else {
			add(d.id, "ok", d.dir)
		}
	}
	if d := fsutil.Disk(m.Config.RecDir); d == nil {
		add("disk", "warn", "cannot read disk usage")
	} else {
		pct := float64(d.Free) / float64(d.Total) * 100
		detail := util.FormatBytes(int64(d.Free)) + " free"
		switch {
		case d.Free < 1<<30 || pct < 2:
			add("disk", "error", detail)
		case d.Free < 5<<30 || pct < 5:
			add("disk", "warn", detail)
		default:
			add("disk", "ok", detail)
		}
	}
	for _, t := range []struct{ id, bin string }{{"streamlink", m.Streamlink.Bin()}, {"ffmpeg", m.FFmpegBin()}} {
		if p, err := exec.LookPath(t.bin); err != nil {
			add(t.id, "error", "not found: "+t.bin)
		} else {
			add(t.id, "ok", p)
		}
	}
	bad := 0
	m.mu.Lock()
	for _, rt := range m.rt {
		if rt.Status == StatusError || rt.Status == StatusAuthError {
			bad++
		}
	}
	m.mu.Unlock()
	if bad > 0 {
		add("channels", "warn", strconv.Itoa(bad)+" channel(s) with errors")
	} else {
		add("channels", "ok", "")
	}
	if s := m.Store.Settings(); s.GotifyOn {
		if e, _ := m.Gotify.Status()["last_error"].(string); e != "" {
			add("gotify", "warn", e)
		} else {
			add("gotify", "ok", "")
		}
	}
	h := Health{Checks: cs, Status: "ok", Uptime: time.Since(ProcessStart).Seconds()}
	for _, c := range cs {
		if HealthRank(c.Status) > HealthRank(h.Status) {
			h.Status = c.Status
		}
	}
	return h
}

// Stalled reports that the poller has stopped working.
func (m *Manager) Stalled() bool {
	t := m.lastTick.Load()
	return t != 0 && time.Since(time.Unix(0, t)) > 60*time.Second
}
