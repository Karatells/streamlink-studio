// Package listen opens the addresses where the panel can be reached. An address
// may be a network device such as wg0: the panel follows it when it appears,
// disappears or gets another IP, and nothing else in the program has to wait.
package listen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	anyHost  = ""
	fileName = "listen.json" // written by the panel, see load
)

// Config is where to listen. No hosts means every network.
type Config struct {
	Hosts []string `json:"hosts"` // IP addresses, network devices or localhost
	Port  int      `json:"port"`
}

// Parse reads STUDIO_ADDR: ":8080", "127.0.0.1:8080", "wg0:8080" or several
// hosts with one port, "wg0,localhost:8080".
func Parse(addr string) (Config, error) {
	addr = strings.TrimSpace(addr)
	i := strings.LastIndexByte(addr, ':')
	if i < 0 || i < strings.LastIndexByte(addr, ']') {
		return Config{}, fmt.Errorf("%q has no port, it must look like :8080, 127.0.0.1:8080 or wg0:8080", addr)
	}
	port, err := net.LookupPort("tcp", addr[i+1:])
	if err != nil {
		return Config{}, fmt.Errorf("%q is not a port", addr[i+1:])
	}
	hosts, err := cleanHosts(strings.Split(addr[:i], ","))
	return Config{Hosts: hosts, Port: port}, err
}

func cleanHosts(in []string) ([]string, error) {
	out, all := []string{}, len(in) == 0
	for _, h := range in {
		h = strings.TrimSpace(h)
		h = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
		ip, err := netip.ParseAddr(h)
		switch {
		case h == "", h == "*", h == "all", err == nil && ip.IsUnspecified():
			all = true
			continue
		case err == nil:
			h = ip.Unmap().String()
		case len(h) > 253 || strings.ContainsAny(h, " \t\r\n/:%\"'\\$`#=;"):
			return nil, fmt.Errorf("%q is not an IP address or a network device", h)
		}
		if !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	if all {
		return nil, nil
	}
	return out, nil
}

func (c Config) String() string {
	hosts := slices.Clone(c.Hosts)
	for i, h := range hosts {
		if strings.Contains(h, ":") {
			hosts[i] = "[" + h + "]"
		}
	}
	return strings.Join(hosts, ",") + ":" + strconv.Itoa(c.Port)
}

// targets are the addresses to open now; missing lists hosts that have none.
func (c Config) targets() (addrs, missing []string) {
	if len(c.Hosts) == 0 {
		return []string{join(anyHost, c.Port)}, nil
	}
	for _, h := range c.Hosts {
		ips := resolve(h)
		if len(ips) == 0 {
			missing = append(missing, h)
		}
		for _, ip := range ips {
			if a := join(ip.String(), c.Port); !slices.Contains(addrs, a) {
				addrs = append(addrs, a)
			}
		}
	}
	return addrs, missing
}

func join(host string, port int) string { return net.JoinHostPort(host, strconv.Itoa(port)) }

// resolve is replaced in tests.
var resolve = func(host string) []netip.Addr {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip}
	}
	if ifc, err := net.InterfaceByName(host); err == nil {
		return deviceAddrs(ifc)
	}
	// A name such as localhost or studio.lan. Devices that are off do not get here
	// (wg0, eth0.10), otherwise they would be looked up on the internet for ever.
	last := host[strings.LastIndexByte(host, '.')+1:]
	if host != "localhost" && (last == host || strings.ContainsAny(last, "0123456789")) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ips, _ := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	for i := range ips {
		ips[i] = ips[i].Unmap()
	}
	return ips
}

func deviceAddrs(ifc *net.Interface) (out []netip.Addr) {
	if ifc.Flags&net.FlagUp == 0 {
		return nil
	}
	as, _ := ifc.Addrs()
	for _, a := range as {
		if p, err := netip.ParsePrefix(a.String()); err == nil && !p.Addr().IsLinkLocalUnicast() {
			out = append(out, p.Addr().Unmap())
		}
	}
	return out
}

// covers reports whether a connection to this local address belongs to the targets.
func covers(targets []string, local netip.AddrPort) bool {
	port := int(local.Port())
	return slices.Contains(targets, join(anyHost, port)) || slices.Contains(targets, join(local.Addr().Unmap().WithZone("").String(), port))
}

// ------------------------------------------------------------ file

// saved is what was chosen in the panel. It counts as long as STUDIO_ADDR is the
// same as at that time: whoever changes STUDIO_ADDR later wants it to count.
type saved struct {
	Config
	Env string `json:"env"`
}

// Load returns the addresses in force and whether they were chosen in the panel.
func Load(dataDir, env string) (c Config, fromPanel bool, err error) {
	if b, e := os.ReadFile(filepath.Join(dataDir, fileName)); e == nil {
		var s saved
		if json.Unmarshal(b, &s) == nil && s.Env == env && s.Port > 0 && s.Port < 65536 {
			if s.Hosts, e = cleanHosts(s.Hosts); e == nil {
				return s.Config, true, nil
			}
		}
	}
	c, err = Parse(env)
	return c, false, err
}

// Healthy asks the running panel whether it is well. For the health check of Docker.
func Healthy(dataDir, env string) error {
	c, _, err := Load(dataDir, env)
	if err != nil {
		return err
	}
	addrs, missing := c.targets()
	err = fmt.Errorf("no address on %s", strings.Join(missing, ", "))
	client := http.Client{Timeout: 2 * time.Second}
	for _, a := range addrs {
		if strings.HasPrefix(a, ":") {
			a = "127.0.0.1" + a
		}
		resp, e := client.Get("http://" + a + "/healthz")
		if e != nil {
			err = e
			continue
		}
		resp.Body.Close()
		if resp.StatusCode == 200 {
			return nil
		}
		err = errors.New(resp.Status)
	}
	return err
}
