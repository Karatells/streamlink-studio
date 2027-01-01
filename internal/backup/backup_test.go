package backup

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestSealedFile(t *testing.T) {
	in := map[string]string{"token": "very-secret"}
	b, err := Write("v1", in, "пароль-123")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("very-secret")) || bytes.Contains(b, []byte("token")) {
		t.Fatal("the secret is readable")
	}
	if _, data, err := Read(b, "пароль-123"); err != nil || !strings.Contains(string(data), "very-secret") {
		t.Fatal(err)
	}
	for _, p := range []string{"", "пароль-124"} {
		if f, data, err := Read(b, p); err != ErrPassword || data != nil || !f.Secrets {
			t.Fatalf("%q: %v", p, err)
		}
	}
	var f File
	_ = json.Unmarshal(b, &f)
	f.Sealed[3] ^= 1
	x, _ := json.Marshal(f)
	if _, _, err := Read(x, "пароль-123"); err != ErrPassword {
		t.Fatal("a damaged file was accepted")
	}
	f.Sealed[3] ^= 1
	f.Version = "v2"
	x, _ = json.Marshal(f)
	if _, _, err := Read(x, "пароль-123"); err != ErrPassword {
		t.Fatal("a changed header was accepted")
	}
	f.KDF.Iter = 2_000_000_000
	x, _ = json.Marshal(f)
	if _, _, err := Read(x, "пароль-123"); err != ErrFile {
		t.Fatal("endless work was accepted")
	}
	if _, err := Write("v1", in, "short"); err != ErrShort {
		t.Fatal("a short password was accepted")
	}
	again, _ := Write("v1", in, "пароль-123")
	if bytes.Equal(b, again) {
		t.Fatal("salt and nonce repeat")
	}
}

func TestReadableFile(t *testing.T) {
	b, _ := Write("v1", map[string]int{"a": 1}, "")
	if f, data, err := Read(b, ""); err != nil || f.Secrets || !json.Valid(data) {
		t.Fatal(err)
	}
	for in, want := range map[string]error{"": ErrFile, "{}": ErrFile, "[]": ErrFile, `{"app":"streamlink-studio","format":1}`: ErrFile,
		`{"app":"streamlink-studio","format":9}`: ErrNewer, `{"app":"streamlink-studio","format":1,"secrets":true}`: ErrFile} {
		if _, _, err := Read([]byte(in), "x"); err != want {
			t.Errorf("%q: %v", in, err)
		}
	}
}
