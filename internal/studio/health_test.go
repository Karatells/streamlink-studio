package studio_test

import (
	"testing"
	"time"

	"github.com/Karatells/streamlink-studio/internal/api/apitest"
)

func TestHealthzStalls(t *testing.T) {
	p, _ := apitest.New(t)
	rec := apitest.Raw(p, "GET", "/healthz", nil)
	if rec.Code != 200 {
		t.Fatalf("fresh process must be healthy: %d", rec.Code)
	}
	p.M.SetLastTick(time.Now().Add(-2 * time.Minute))
	rec = apitest.Raw(p, "GET", "/healthz", nil)
	if rec.Code != 503 {
		t.Fatalf("stalled poller must fail the probe: %d", rec.Code)
	}
}
