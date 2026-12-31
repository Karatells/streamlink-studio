package studio

import (
	"context"
	"time"

	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/streamlink"
)

// Doors into the package for its tests that run a whole panel (package studio_test).

type ActiveRec = activeRec

const TrashDirName = trashDirName

var (
	CatchUp    = catchUp
	StopOrphan = stopOrphan
)

func (m *Manager) SetMeta(names []string, v RecMeta)              { m.meta.set(names, v) }
func (m *Manager) Meta() map[string]RecMeta                       { return m.meta.snapshot() }
func (m *Manager) ChatWanted(ch store.Channel) (string, []string) { return m.chatWanted(ch) }
func (m *Manager) Tick()                                          { m.tick(context.Background(), make(chan struct{}, 4)) }
func (m *Manager) SetLastTick(t time.Time)                        { m.lastTick.Store(t.UnixNano()) }
func (m *Manager) StorageOnce()                                   { m.storageOnce() }
func (m *Manager) AutoCompressOnce()                              { m.autoCompressOnce() }
func (m *Manager) ExpireTrash(now time.Time) (int, int64)         { return m.expireTrash(now) }
func (m *Manager) ThumbDir() string                               { return m.thumbDir() }
func (m *Manager) WaitIdle()                                      { m.wg.Wait() }
func (m *Manager) SetJob(j *Job, f func(*Job))                    { m.setJob(j, f) }
func (m *Manager) PutActive(a ActiveRec)                          { m.active.put(a) }
func (m *Manager) Finalize(a ActiveRec)                           { m.finalize(a) }

// MetaFile reads a metadata file as the next start would.
func MetaFile(path string) map[string]RecMeta { return openMeta(path).snapshot() }

// ForgetLowDisk allows the next low-disk warning.
func ForgetLowDisk() {
	lowNotified.Lock()
	lowNotified.at = time.Time{}
	lowNotified.Unlock()
}

// Active returns what is remembered about an unfinished recording.
func (m *Manager) Active(name string) ActiveRec {
	m.active.mu.Lock()
	defer m.active.mu.Unlock()
	return m.active.data[name]
}

// Waiting tells whether a recording of the previous run waits to be continued.
func (m *Manager) Waiting(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.waiting[id] != nil
}

// Recording returns the file and the chat messages of the running recording ("" = none).
func (m *Manager) Recording(id string) (name string, chat int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rt := m.rt[id]
	if rt == nil || rt.rec == nil {
		return "", 0
	}
	if rt.rec.chat != nil {
		chat = rt.rec.chat.Count()
	}
	return rt.rec.TmpName, chat
}

// PretendRecording marks files as being recorded.
func (m *Manager) PretendRecording(id, tmp, final string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rt[id] = &Runtime{rec: &Rec{TmpName: tmp, Final: final}}
}

// AddJob puts a job into the list without running it.
func (m *Manager) AddJob(j *Job) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.jobs = append(m.jobs, j)
}

// NewMergeJob adds a running merge that reads the sources.
func (m *Manager) NewMergeJob(out string, sources ...string) *Job {
	j := m.newJob("merge", sources[0]+" +1", out)
	m.setJob(j, func(j *Job) { j.sources = sources })
	return j
}

// ApplyCheck handles the result of a check that has just run.
func (m *Manager) ApplyCheck(ch store.Channel, res streamlink.CheckResult) {
	m.mu.Lock()
	m.rtLocked(ch.ID).checking = true
	m.mu.Unlock()
	m.applyCheck(ch, res)
}

// AddPart tells where a session of the recorder begins in the file.
func (a *ActiveRec) AddPart(at int64, began time.Time) {
	a.Parts = append(a.Parts, recPart{At: at, Time: began})
}
