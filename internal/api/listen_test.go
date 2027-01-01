package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/Karatells/streamlink-studio/internal/api/apitest"
	"github.com/Karatells/streamlink-studio/internal/listen"
)

// The whole way: a change over one address is proved by a request to the other.
func TestListenAPI(t *testing.T) {
	p, _ := apitest.New(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	srv, err := listen.New(p.Routes(http.NotFoundHandler()), t.TempDir(), fmt.Sprintf("127.0.0.1:%d", port), func(string, string) {})
	if err != nil {
		t.Fatal(err)
	}
	p.Listen = srv
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown(context.Background())
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	do := func(method, ip, path, body string) (out listen.Status, code int) {
		t.Helper()
		req, _ := http.NewRequest(method, fmt.Sprintf("http://%s:%d%s", ip, port, path), strings.NewReader(body))
		resp, err := client.Do(req)
		if err != nil {
			return out, 0
		}
		defer resp.Body.Close()
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out, resp.StatusCode
	}
	change := fmt.Sprintf(`{"hosts":["127.0.0.2"],"port":%d}`, port)
	if st, code := do("PUT", "127.0.0.1", "/api/listen", change); code != 200 || st.Trial == nil || len(st.Trial.Addrs) != 1 {
		t.Fatalf("change: %d %+v", code, st)
	}
	if st, _ := do("DELETE", "127.0.0.1", "/api/listen", ""); st.Trial != nil {
		t.Fatal("not cancelled")
	}
	do("PUT", "127.0.0.1", "/api/listen", change)
	if _, code := do("GET", "127.0.0.2", "/healthz", ""); code != 200 {
		t.Fatal("the new address does not answer")
	}
	if st, code := do("GET", "127.0.0.1", "/api/listen", ""); code != 200 || st.Trial == nil {
		t.Fatal("a request without a sign-in must not count as a proof")
	}
	do("GET", "127.0.0.2", "/api/state", "")
	if _, code := do("GET", "127.0.0.1", "/healthz", ""); code != 0 {
		t.Fatal("the old address is still open")
	}
	if _, code := do("PUT", "127.0.0.2", "/api/listen", `{"hosts":[],"port":8080}`); code != 400 {
		t.Fatal("no network at all was accepted")
	}
}
