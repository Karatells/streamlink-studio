package studio

import (
	"strings"
	"testing"
)

func TestCompressArgs(t *testing.T) {
	o := CompressOpts{Codec: "h265", Level: "strong", MaxHeight: 720}
	if err := o.Normalize(); err != nil {
		t.Fatal(err)
	}
	a := strings.Join(compressArgs("in.ts", "out.mp4", o), " ")
	for _, want := range []string{"libx265", "-crf 30", "hvc1", "scale=-2:'min(ih,720)'", "-c:a copy"} {
		if !strings.Contains(a, want) {
			t.Fatalf("args miss %q: %s", want, a)
		}
	}
	for _, bad := range []CompressOpts{{Codec: "vp9"}, {Level: "insane"}, {MaxHeight: 123}} {
		if bad.Normalize() == nil {
			t.Fatalf("%+v should be rejected", bad)
		}
	}
}
