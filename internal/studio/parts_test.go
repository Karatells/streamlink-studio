package studio

import (
	"testing"
	"time"
)

func TestArrangeParts(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	mk := func(at, start, dur float64) partInfo {
		return partInfo{recPart: recPart{Time: t0.Add(time.Duration(at * float64(time.Second)))}, start: start, dur: dur}
	}
	for _, c := range []struct {
		name          string
		a, b          partInfo
		keep, content float64
	}{
		{"missing", mk(0, 1000, 600), mk(660, 1640, 60), 0, 640},
		{"repeated", mk(0, 1000, 600), mk(610, 1590, 60), 590, 590},
		{"clock restarted", mk(0, 0, 600), mk(660, 0, 60), 0, 660},
		{"short part, clock restarted", mk(0, 0, 10), mk(20, 0, 60), 0, 20},
		{"another clock", mk(0, 1000, 600), mk(660, 90000, 60), 0, 660},
	} {
		ps := []partInfo{c.a, c.b}
		arrange(ps, t0)
		if ps[0].keep != c.keep || ps[1].content != c.content {
			t.Errorf("%s: keep %v content %v", c.name, ps[0].keep, ps[1].content)
		}
	}
}

func TestConcatQuote(t *testing.T) {
	if got := concatQuote("/a/it's.mp4"); got != `'/a/it'\''s.mp4'` {
		t.Fatal(got)
	}
}
