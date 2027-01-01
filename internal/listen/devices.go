package listen

import (
	"net"
	"os"
	"path/filepath"
	"strings"
)

// Device is a network device of this computer.
type Device struct {
	Name  string   `json:"name"`
	Kind  string   `json:"kind"` // local, wireguard, vpn, wifi, docker or lan
	Addrs []string `json:"addrs"`
}

const sysNet = "/sys/class/net"

// Devices lists the devices that have an address.
func Devices() []Device {
	out := []Device{}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		d := Device{Name: i.Name, Kind: kind(i), Addrs: []string{}}
		for _, a := range deviceAddrs(&i) {
			d.Addrs = append(d.Addrs, a.String())
		}
		if len(d.Addrs) > 0 {
			out = append(out, d)
		}
	}
	return out
}

func kind(i net.Interface) string {
	dir := filepath.Join(sysNet, i.Name)
	has := func(f string) bool { _, err := os.Stat(filepath.Join(dir, f)); return err == nil }
	ev, _ := os.ReadFile(filepath.Join(dir, "uevent"))
	switch {
	case i.Flags&net.FlagLoopback != 0:
		return "local"
	case strings.Contains(string(ev), "DEVTYPE=wireguard"):
		return "wireguard"
	case has("tun_flags"), i.Flags&net.FlagPointToPoint != 0:
		return "vpn"
	case has("wireless"), strings.Contains(string(ev), "DEVTYPE=wlan"):
		return "wifi"
	case i.Name == "docker0", strings.HasPrefix(i.Name, "br-"), strings.HasPrefix(i.Name, "veth"):
		return "docker"
	}
	return "lan"
}

// Bridged reports whether a container has its own network: then the devices here
// are not those of the server, and Docker decides who reaches the panel.
func Bridged() bool {
	ifs, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagUp == 0 {
			continue
		}
		read := func(f string) string { b, _ := os.ReadFile(filepath.Join(sysNet, i.Name, f)); return string(b) }
		if read("iflink") == read("ifindex") { // a device of its own, not the end of a cable to the server
			return false
		}
	}
	return true
}
