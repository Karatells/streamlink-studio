package listen

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	for in, want := range map[string]Config{
		":8080":                 {nil, 8080},
		"0.0.0.0:80":            {nil, 80},
		"[::]:80":               {nil, 80},
		"127.0.0.1:8080":        {[]string{"127.0.0.1"}, 8080},
		"wg0:8080":              {[]string{"wg0"}, 8080},
		"wg0, localhost:9000":   {[]string{"wg0", "localhost"}, 9000},
		"[fd00::1],10.8.0.1:80": {[]string{"fd00::1", "10.8.0.1"}, 80},
		"eth0.10,eth0.10:80":    {[]string{"eth0.10"}, 80},
		"wg0,*:80":              {nil, 80},
	} {
		got, err := Parse(in)
		if err != nil || got.Port != want.Port || len(got.Hosts) != len(want.Hosts) || len(want.Hosts) > 0 && !reflect.DeepEqual(got.Hosts, want.Hosts) {
			t.Errorf("%q: %v %v", in, got, err)
		}
		if again, err := Parse(got.String()); err != nil || again.String() != got.String() {
			t.Errorf("%q does not survive writing: %q", in, got.String())
		}
	}
	for _, in := range []string{"", "8080", "wg0", "wg0:x", "a b:80", "http://x:80", "[::1]", ":70000"} {
		if c, err := Parse(in); err == nil {
			t.Errorf("%q was accepted as %v", in, c)
		}
	}
}

// devices are the fake network devices of a test.
type devices struct {
	mu sync.Mutex
	m  map[string]string
}

func (d *devices) set(name, ip string) { d.mu.Lock(); d.m[name] = ip; d.mu.Unlock() }

func fakeDevices(t *testing.T) *devices {
	d := &devices{m: map[string]string{}}
	old := resolve
	resolve = func(h string) []netip.Addr {
		d.mu.Lock()
		defer d.mu.Unlock()
		if ip := d.m[h]; ip != "" {
			return []netip.Addr{netip.MustParseAddr(ip)}
		}
		if ip, err := netip.ParseAddr(h); err == nil {
			return []netip.Addr{ip}
		}
		return nil
	}
	t.Cleanup(func() { resolve = old })
	return d
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func start(t *testing.T, dir, env string) *Server {
	t.Helper()
	var s *Server
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.Seen(Local(r)); fmt.Fprint(w, "ok") })
	s, err := New(h, dir, env, func(string, string) {})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); _ = s.Shutdown(context.Background()) })
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	return s
}

func reach(ip string, port int) bool {
	c := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	r, err := c.Get("http://" + join(ip, port) + "/")
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, r.Body)
	r.Body.Close()
	return true
}

func at(ip string, port int) netip.AddrPort {
	return netip.AddrPortFrom(netip.MustParseAddr(ip), uint16(port))
}

func (s *Server) again() { s.mu.Lock(); s.sync(); s.mu.Unlock() }

func TestDeviceThatComesLater(t *testing.T) {
	d, port := fakeDevices(t), freePort(t)
	s := start(t, t.TempDir(), fmt.Sprintf("wg0:%d", port)) // does not fail although there is no wg0
	if reach("127.0.0.1", port) || len(s.Status().Missing) != 1 {
		t.Fatal("open without the device")
	}
	d.set("wg0", "127.0.0.2")
	s.again()
	if !reach("127.0.0.2", port) || reach("127.0.0.1", port) {
		t.Fatal("must be open on the device only")
	}
	d.set("wg0", "127.0.0.3")
	s.again()
	if reach("127.0.0.2", port) || !reach("127.0.0.3", port) {
		t.Fatal("does not follow the address of the device")
	}
}

func TestChangeWaitsForProof(t *testing.T) {
	d, port, dir := fakeDevices(t), freePort(t), t.TempDir()
	env := fmt.Sprintf(":%d", port)
	s := start(t, dir, env)
	d.set("wg0", "127.0.0.2")
	wg := Config{Hosts: []string{"wg0"}, Port: port}
	if err := s.Set(wg, at("127.0.0.1", port)); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); st.Trial == nil || st.FromPanel || !reach("127.0.0.1", port) || s.Status().Trial == nil {
		t.Fatal("the old address must work until the new one is opened")
	}
	if _, err := os.Stat(filepath.Join(dir, fileName)); err == nil {
		t.Fatal("saved before the proof")
	}
	if !reach("127.0.0.2", port) {
		t.Fatal("the new address does not work")
	}
	if st := s.Status(); st.Trial != nil || !st.FromPanel || reach("127.0.0.1", port) || !reach("127.0.0.2", port) {
		t.Fatalf("the proof did not count: %+v", st)
	}

	if c, panel, _ := Load(dir, env); !panel || c.Hosts[0] != "wg0" {
		t.Fatal("not kept for the next start")
	}
	if c, panel, _ := Load(dir, fmt.Sprintf("0.0.0.0:%d", port)); panel || c.Hosts != nil {
		t.Fatal("a later STUDIO_ADDR must win")
	}
	if Healthy(dir, env) == nil { // the handler answers "ok" to everything
		return
	}
	t.Fatal("the health check does not find the panel")
}

func TestChangeThatIsNotProved(t *testing.T) {
	d, port := fakeDevices(t), freePort(t)
	s := start(t, t.TempDir(), fmt.Sprintf("127.0.0.1:%d", port))
	d.set("wg0", "127.0.0.2")
	s.timeout = -time.Second
	if err := s.Set(Config{Hosts: []string{"wg0"}, Port: port}, at("127.0.0.1", port)); err != nil {
		t.Fatal(err)
	}
	s.again()
	if s.Status().Trial != nil || !reach("127.0.0.1", port) || reach("127.0.0.2", port) {
		t.Fatal("must go back by itself")
	}
}

func TestChangeAtOnce(t *testing.T) {
	d, port, dir := fakeDevices(t), freePort(t), t.TempDir()
	s := start(t, dir, fmt.Sprintf(":%d", port))
	d.set("wg0", "127.0.0.2")
	if err := s.Set(Config{Hosts: []string{"wg0", "127.0.0.1"}, Port: port}, at("127.0.0.1", port)); err != nil {
		t.Fatal(err)
	}
	if s.Status().Trial != nil || !reach("127.0.0.1", port) || !reach("127.0.0.2", port) || reach("127.0.0.3", port) {
		t.Fatal("the address in use stays, so there is nothing to wait for")
	}
	if err := s.Set(Config{Port: port}, at("127.0.0.1", port)); err != nil || !reach("127.0.0.3", port) {
		t.Fatal("back to every network", err)
	}
}

func TestBadChangesKeepTheOldAddress(t *testing.T) {
	fakeDevices(t)
	port := freePort(t)
	s := start(t, t.TempDir(), fmt.Sprintf("127.0.0.1:%d", port))
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	third, err := net.Listen("tcp", fmt.Sprintf("127.0.0.3:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer third.Close()
	from := at("127.0.0.1", port)
	for what, x := range map[string]struct {
		c    Config
		want error
	}{
		"busy port":     {Config{[]string{"127.0.0.1"}, other.Addr().(*net.TCPAddr).Port}, ErrBusy},
		"every network": {Config{nil, port}, ErrBusy}, // 127.0.0.3 belongs to another program
		"no device":     {Config{[]string{"wg9"}, port}, ErrMissing},
		"nothing":       {Config{[]string{}, port}, ErrHost},
		"nonsense":      {Config{[]string{"a b"}, port}, ErrHost},
		"no port":       {Config{nil, 0}, ErrPort},
	} {
		if err := s.Set(x.c, from); err != x.want {
			t.Errorf("%s: %v, want %v", what, err, x.want)
		}
		if s.Status().Trial != nil || s.Status().FromPanel || !reach("127.0.0.1", port) {
			t.Errorf("%s: the old address is lost", what)
		}
	}
}

func TestBusyAtStart(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	s, err := New(http.NotFoundHandler(), t.TempDir(), l.Addr().String(), func(string, string) {})
	if err != nil {
		t.Fatal(err)
	}
	if s.Start(context.Background()) == nil {
		t.Fatal("must say that the port is taken")
	}
}
