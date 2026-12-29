// Package apitest runs a whole panel on temporary folders for the tests of
// several packages.
package apitest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/api"
	"github.com/Karatells/streamlink-studio/internal/auth"
	"github.com/Karatells/streamlink-studio/internal/ftp"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/telegram"
	"github.com/Karatells/streamlink-studio/internal/update"
)

// Panel is the program without its background loops.
type Panel struct {
	*api.API
	M        *studio.Manager
	Telegram *telegram.Bot
}

// New starts a panel in a new folder; rec is its recordings folder.
func New(t *testing.T) (p *Panel, rec string) {
	t.Helper()
	dir := t.TempDir()
	return Open(t, dir), filepath.Join(dir, "rec")
}

// Open starts a panel on the data in dir, as after a restart.
func Open(t *testing.T, dir string) *Panel {
	t.Helper()
	st, err := store.Open(filepath.Join(dir, "studio.json"))
	if err != nil {
		t.Fatal(err)
	}
	rec := filepath.Join(dir, "rec")
	os.MkdirAll(rec, 0o755)
	m := studio.New(studio.Config{DataDir: dir, RecDir: rec, SavedDir: filepath.Join(dir, "saved")}, st)
	upd := update.New(st, m.Notes)
	tg := telegram.New(m, upd)
	m.ExtraSink = tg.Enqueue
	return &Panel{API: api.New(m, auth.New("", "", dir), upd, tg, ftp.New(m)), M: m, Telegram: tg}
}

// Call sends a JSON request.
func Call(t *testing.T, p *Panel, method, path string, body any) (int, []byte) {
	t.Helper()
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	p.Routes(http.NotFoundHandler()).ServeHTTP(w, req)
	return w.Code, w.Body.Bytes()
}

// Raw sends any request.
func Raw(p *Panel, method, target string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	w := httptest.NewRecorder()
	p.Routes(http.NotFoundHandler()).ServeHTTP(w, req)
	return w
}

// WaitJob waits until a job is over.
func WaitJob(t *testing.T, p *Panel, id string) studio.Job {
	t.Helper()
	for i := 0; i < 200; i++ {
		for _, j := range p.M.Jobs() {
			if j.ID == id && j.Status != "running" && j.Status != "queued" {
				return j
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("job timeout")
	return studio.Job{}
}
