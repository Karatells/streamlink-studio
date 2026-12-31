package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Karatells/streamlink-studio/internal/httpx"
)

// Clips for the Telegram bot. The person who asked gets the result in the chat,
// so these jobs make no notifications.

// ClipFolder is where the clips made from Telegram are kept.
const ClipFolder = "Clips"

const (
	fitAudio   = 96_000  // bits per second
	fitVideo   = 120_000 // less than this is not worth looking at
	fitTries   = 3
	fitReserve = 0.93 // of the limit: x264 does not hit the size exactly
)

// Clip cuts [start,end] seconds into the folder of clips, without re-encoding.
func (m *Manager) Clip(ref string, start, end float64, label string) (*Job, error) {
	dest := ClipFolder
	return m.trim(ref, start, end, "fast", &dest, label, true)
}

// WaitJob waits until a job is over and returns it.
func (m *Manager) WaitJob(ctx context.Context, id string) (Job, error) {
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for {
		found := false
		for _, j := range m.Jobs() {
			if j.ID != id {
				continue
			}
			found = true
			switch j.Status {
			case "done":
				return j, nil
			case "error":
				return j, fmt.Errorf("%s", j.Error)
			}
		}
		if !found {
			return Job{}, httpx.NewError(404, "job not found")
		}
		select {
		case <-ctx.Done():
			return Job{}, ctx.Err()
		case <-m.quit:
			return Job{}, httpx.NewError(503, "the panel is shutting down")
		case <-t.C:
		}
	}
}

// VideoInfo is the picture size and the length of a video.
type VideoInfo struct {
	Width, Height int
	Duration      float64
}

func (m *Manager) VideoInfo(path string) (v VideoInfo) {
	var r struct {
		Streams []struct{ Width, Height int }
	}
	b, err := exec.Command(m.ffprobeBin(), "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height", "-of", "json", path).Output()
	if err == nil && json.Unmarshal(b, &r) == nil && len(r.Streams) > 0 {
		v.Width, v.Height = r.Streams[0].Width, r.Streams[0].Height
	}
	v.Duration = m.ProbeDuration(path)
	return v
}

// fitArgs encodes a video of dur seconds so that it takes about size bytes.
func fitArgs(in, out string, size int64, dur float64) ([]string, error) {
	rate := int(float64(size)*8/dur) - fitAudio
	if dur <= 0 || rate < fitVideo {
		return nil, httpx.BadRequest("the video is too long for this size")
	}
	height := 360
	switch {
	case rate > 2_500_000:
		height = 1080
	case rate > 1_200_000:
		height = 720
	case rate > 500_000:
		height = 480
	}
	rate = min(rate, 8_000_000)
	return []string{"-i", in, "-map", "0:v:0", "-map", "0:a:0?", "-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
		"-b:v", fmt.Sprint(rate), "-maxrate", fmt.Sprint(rate * 3 / 2), "-bufsize", fmt.Sprint(rate * 2),
		"-vf", fmt.Sprintf("scale=-2:'min(ih,%d)'", height), "-c:a", "aac", "-b:a", fmt.Sprint(fitAudio), "-movflags", "+faststart", out}, nil
}

// Fit makes a copy of a video that is not larger than limit bytes. It is a
// temporary file: the caller deletes it. The video itself stays as it is.
func (m *Manager) Fit(ref string, limit int64) (string, error) {
	in, err := m.srcFile(ref)
	if err != nil {
		return "", err
	}
	dur := m.ProbeDuration(in)
	want := int64(float64(limit) * fitReserve)
	if _, err := fitArgs(in, "", want, dur); err != nil {
		return "", err
	}
	dir := filepath.Join(m.Config.DataDir, "tmp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "fit-*.mp4")
	if err != nil {
		return "", err
	}
	f.Close()
	m.wg.Add(1)
	defer m.wg.Done()
	j := m.addJob("compress", ref, ref, "queued", true)
	select {
	case m.enc <- struct{}{}: // one encode at a time
	case <-m.quit:
		os.Remove(f.Name())
		return "", httpx.NewError(503, "the panel is shutting down")
	}
	defer func() { <-m.enc }()
	for range fitTries {
		args, err := fitArgs(in, f.Name(), want, dur)
		if err == nil {
			m.setJob(j, func(j *Job) { j.Status, j.Started = "running", time.Now() })
			err = m.runFFmpeg(j, args, in, dur)
		}
		if err != nil {
			m.setJob(j, func(j *Job) { j.Status, j.Error = "error", err.Error() })
			os.Remove(f.Name())
			return "", err
		}
		fi, err := os.Stat(f.Name())
		if err != nil {
			return "", err
		}
		if fi.Size() <= limit {
			return f.Name(), nil
		}
		want = int64(float64(want) * 0.95 * float64(limit) / float64(fi.Size()))
	}
	os.Remove(f.Name())
	return "", httpx.NewError(500, "the video could not be made small enough")
}
