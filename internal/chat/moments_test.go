package chat

import "testing"

// chat: 1 msg per 5s as background, with bursts at 300s and 900s (and a smaller one at 1500s)
func fakeChat() []Message {
	var msgs []Message
	for s := 0.0; s < 1800; s += 5 {
		msgs = append(msgs, Message{Offset: s, Kind: "msg", Text: "hello there"})
	}
	burst := func(at float64, n int, text string) {
		for i := 0; i < n; i++ {
			msgs = append(msgs, Message{Offset: at + float64(i)*0.2, Kind: "msg", Text: text})
		}
	}
	burst(300, 80, "KEKW so funny")
	burst(900, 120, "POG POG")
	burst(1500, 20, "ok")
	return msgs
}

func TestDetectMoments(t *testing.T) {
	ms := Detect(fakeChat(), 1800, 8, "normal")
	if len(ms) < 2 {
		t.Fatalf("%+v", ms)
	}
	for _, m := range ms {
		if m.Start < 0 || m.End > 1800 || m.End-m.Start < 5 {
			t.Errorf("bad range %+v", m)
		}
	}
	has := func(near float64) *Moment {
		for i := range ms {
			if ms[i].Start <= near && ms[i].End >= near {
				return &ms[i]
			}
		}
		return nil
	}
	if m := has(305); m == nil || len(m.Top) == 0 || m.Top[0] != "KEKW" {
		t.Fatalf("burst at 300 not found: %+v", ms)
	}
	if has(905) == nil {
		t.Fatalf("burst at 900 not found: %+v", ms)
	}
	for i := 1; i < len(ms); i++ {
		if ms[i].Start < ms[i-1].Start || ms[i].Peak-ms[i-1].Peak < momentMinGap {
			t.Errorf("not sorted / too close: %+v", ms)
		}
	}
	if got := Detect(fakeChat(), 1800, 1, "normal"); len(got) != 1 || got[0].Peak < 900 || got[0].Peak > 925 {
		t.Fatalf("n=1 must keep the strongest burst: %+v", got)
	}
	// steady chat, empty chat, tiny chat -> nothing
	var flat []Message
	for s := 0.0; s < 600; s++ {
		flat = append(flat, Message{Offset: s, Kind: "msg", Text: "x"})
	}
	if got := Detect(flat, 600, 8, "normal"); len(got) != 0 {
		t.Fatalf("steady chat has no moments: %+v", got)
	}
	if len(Detect(nil, 100, 8, "normal")) != 0 || len(Detect(fakeChat()[:3], 100, 8, "normal")) != 0 {
		t.Fatal("tiny chat")
	}
	// events weigh more: a few raids make a moment where plain messages would not
	var ev []Message
	for s := 0.0; s < 600; s += 10 {
		ev = append(ev, Message{Offset: s, Kind: "msg", Text: "x"})
	}
	for i := 0; i < 4; i++ {
		ev = append(ev, Message{Offset: 300 + float64(i), Kind: "event", Text: "gift"})
	}
	if got := Detect(ev, 600, 8, "normal"); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
}
