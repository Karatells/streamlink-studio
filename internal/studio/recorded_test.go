package studio_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/api/apitest"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/notify"
	"github.com/Karatells/streamlink-studio/internal/testkit"
)

func TestRecordedIsToldWhenTheFileIsReady(t *testing.T) {
	s, id := newResumeSite(t, nil, false)
	type told struct{ id, ref string }
	got := make(chan told, 4)
	var mu sync.Mutex
	var jobs []notify.Notification
	s.a.M.OnRecorded = func(id, ref string) { got <- told{id, ref} }
	s.a.M.ExtraSink = func(n notify.Notification) {
		if strings.HasPrefix(n.Type, "job_") {
			mu.Lock()
			jobs = append(jobs, n)
			mu.Unlock()
		}
	}
	next := func() told {
		t.Helper()
		select {
		case x := <-got:
			return x
		case <-time.After(15 * time.Second):
			t.Fatal("nothing was told")
		}
		return told{}
	}
	if err := s.a.M.StopRecording(id); err != nil {
		t.Fatal(err)
	}
	x := next()
	if x.id != id || !strings.HasSuffix(x.ref, ".mp4") || !fsutil.Exists(s.path(x.ref)) || s.a.M.BusyErr(x.ref) != nil {
		t.Fatalf("%+v", x)
	}
	mu.Lock()
	if len(jobs) != 2 || jobs[0].Params["auto"] != "1" || jobs[1].Params["auto"] != "1" {
		t.Fatalf("the processing belongs to the recording: %+v", jobs)
	}
	mu.Unlock()

	// the file stays a .ts
	st := s.a.M.Store.Settings()
	st.RemuxAfter = false
	s.a.M.Store.SetSettings(st)
	if err := s.a.M.StartRecording(id); err != nil {
		t.Fatal(err)
	}
	testkit.WaitFor(t, "the second recording", func() bool { return s.sessions() == 2 })
	if err := s.a.M.StopRecording(id); err != nil {
		t.Fatal(err)
	}
	if x = next(); !strings.HasSuffix(x.ref, ".ts") || !fsutil.Exists(s.path(x.ref)) {
		t.Fatalf("%+v", x)
	}

	// there was no data
	os.Truncate(s.file("part.ts"), 0)
	if err := s.a.M.StartRecording(id); err != nil {
		t.Fatal(err)
	}
	testkit.WaitFor(t, "the third recording", func() bool { return s.sessions() == 3 })
	if err := s.a.M.StopRecording(id); err != nil {
		t.Fatal(err)
	}
	if x = next(); x.ref != "" || x.id != id {
		t.Fatalf("%+v", x)
	}
}

func TestFrame(t *testing.T) {
	a, rec := apitest.New(t)
	ctx := context.Background()
	testkit.MakeSilentVideo(t, filepath.Join(rec, "v.mp4"), 6)
	p, err := a.M.Frame(ctx, "v.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if b := testkit.ReadFile(t, p); len(b) < 500 || b[0] != 0xFF {
		t.Fatal("not a picture")
	}
	if again, _ := a.M.Frame(ctx, "v.mp4"); again != p {
		t.Fatal("made twice")
	}
	os.WriteFile(filepath.Join(rec, "junk.mp4"), []byte("not a video"), 0o644)
	for _, bad := range []string{"", "junk.mp4", "../v.mp4", "missing.mp4", "saved/../../etc/passwd"} {
		if _, err := a.M.Frame(ctx, bad); err == nil {
			t.Fatalf("%q", bad)
		}
	}
	left, _ := filepath.Glob(filepath.Join(a.M.ThumbDir(), "*.tmp.jpg"))
	if len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestFrameOfARunningRecording(t *testing.T) {
	s, id := newResumeSite(t, nil, false)
	name, _ := s.rec(id)
	var one string
	testkit.WaitFor(t, "a picture", func() bool { one, _ = s.a.M.Frame(context.Background(), name); return one != "" })
	old := time.Now().Add(-time.Hour)
	os.Chtimes(one, old, old)
	two, err := s.a.M.Frame(context.Background(), name)
	if err != nil || two != one {
		t.Fatalf("one file for the whole recording: %q %q %v", one, two, err)
	}
	if fi, _ := os.Stat(two); fi.ModTime().Before(time.Now().Add(-time.Minute)) {
		t.Fatal("the picture is an old one")
	}
}
