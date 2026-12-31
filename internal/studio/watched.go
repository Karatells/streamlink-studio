package studio

import (
	"math"
	"os"
	"time"

	"github.com/Karatells/streamlink-studio/internal/httpx"
)

// Watched is where watching a video was interrupted. It is kept with the other
// data of the video, so it follows a rename, a move and the trash.
type Watched struct {
	Pos  float64   `json:"pos"` // seconds
	Dur  float64   `json:"dur"`
	Done bool      `json:"done,omitempty"` // seen to the end
	At   time.Time `json:"at"`
}

// SetWatched remembers the position in a video. The very beginning is not worth
// remembering: it forgets the video.
func (m *Manager) SetWatched(ref string, pos, dur float64) error {
	if math.IsNaN(pos) || math.IsInf(pos, 0) || math.IsNaN(dur) || math.IsInf(dur, 0) || pos < 0 || dur <= 0 {
		return httpx.BadRequest("invalid position")
	}
	if m.Store.Settings().WatchHistoryOff {
		return nil
	}
	path, err := m.RefPath(ref)
	if err != nil {
		return err
	}
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return httpx.NewError(404, "file not found")
	}
	pos = min(pos, dur)
	if pos < min(5, dur*0.05) {
		m.meta.setWatched(ref, nil)
		return nil
	}
	done := dur-pos <= min(60, dur*0.05) && !m.ActiveFile(ref) // credits and goodbyes count as the end
	m.meta.setWatched(ref, &Watched{Pos: pos, Dur: dur, Done: done, At: time.Now()})
	return nil
}

// ForgetWatched clears the position of one video, or of all with "".
func (m *Manager) ForgetWatched(ref string) { m.meta.forgetWatched(ref) }

func (ms *metaStore) setWatched(ref string, w *Watched) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	v, ok := ms.data[ref]
	if !ok && w == nil || v.Watched == nil && w == nil {
		return
	}
	v.Watched = w
	ms.data[ref] = v
	ms.saveLocked()
}

func (ms *metaStore) forgetWatched(ref string) {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	changed := false
	for k, v := range ms.data {
		if v.Watched != nil && (ref == "" || k == ref) {
			v.Watched = nil
			ms.data[k] = v
			changed = true
		}
	}
	if changed {
		ms.saveLocked()
	}
}

func (ms *metaStore) watched(ref string) *Watched {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	return ms.data[ref].Watched
}
