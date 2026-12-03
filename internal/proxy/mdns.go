package proxy

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"unicode/utf8"

	"github.com/libp2p/zeroconf/v2"

	"flokk/internal/device"
)

// ServiceType is the Bonjour service Meshtastic nodes advertise their TCP
// API under, and the apps browse for.
const ServiceType = "_meshtastic._tcp"

// maxInstance is the DNS-SD limit on an instance name, in bytes.
const maxInstance = 63

// Instance is the Bonjour name of the proxy for the node in st:
// "flokk proxy - Long (SHORT)" (or whichever name is set, else the node
// id), cut to 63 bytes on a rune boundary. It says "flokk proxy" so the
// app's list tells it apart from the node advertising itself.
func Instance(st *device.State) string {
	num := st.MyInfo.GetMyNodeNum()
	u := st.Nodes[num].GetUser()
	label := fmt.Sprintf("!%08x", num)
	switch long, short := u.GetLongName(), u.GetShortName(); {
	case long != "" && short != "":
		label = long + " (" + short + ")"
	case long != "":
		label = long
	case short != "":
		label = short
	}
	name := "flokk proxy - " + label
	for len(name) > maxInstance {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

// TXT is the node's TXT records as the firmware publishes them: shortname,
// id and pio_env (the firmware's build environment; here the proxy).
func TXT(st *device.State) []string {
	num := st.MyInfo.GetMyNodeNum()
	return []string{
		"shortname=" + st.Nodes[num].GetUser().GetShortName(),
		fmt.Sprintf("id=!%08x", num),
		"pio_env=flokk-proxy",
	}
}

// Interfaces picks where to advertise for a listen host: "" or an
// unspecified address: every interface (nil, true); loopback: nowhere
// (nil, false); another address: the interface that has it, or an error if
// none does. A hostname is resolved first, as net.Listen does.
func Interfaces(host string) ([]net.Interface, bool, error) {
	if host == "" {
		return nil, true, nil
	}
	ip := net.ParseIP(host)
	if ip == nil {
		ips, err := net.LookupIP(host)
		if err != nil {
			return nil, false, err
		}
		ip = ips[0]
	}
	switch {
	case ip.IsUnspecified():
		return nil, true, nil
	case ip.IsLoopback():
		return nil, false, nil
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, false, err
	}
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
				return []net.Interface{iface}, true, nil
			}
		}
	}
	return nil, false, fmt.Errorf("no network interface has address %s", ip)
}

// Advertise registers the service in the local. domain on ifaces (nil:
// every multicast interface) and returns the func that withdraws it.
func Advertise(instance string, port int, txt []string, ifaces []net.Interface) (stop func(), err error) {
	// The host name must be one the system answers address queries for:
	// zeroconf only sends the addresses along with its service answers.
	host, err := localHostName()
	if err != nil {
		return nil, fmt.Errorf("host name: %w", err)
	}
	if ifaces == nil {
		ifaces = multicastInterfaces()
	}
	if len(addrs(ifaces)) == 0 {
		return nil, errors.New("no network address to advertise")
	}
	// Domain "local" without the dot keeps zeroconf from appending it to a
	// host name that already ends in .local. No address list: zeroconf then
	// answers on each interface with that interface's own addresses, as the
	// system responder that owns the host name does.
	srv, err := zeroconf.RegisterProxy(escapeInstance(instance), ServiceType, "local", port, hostName(host), nil, txt, ifaces)
	if err != nil {
		return nil, err
	}
	return srv.Shutdown, nil
}

// escapeInstance escapes the dots and backslashes in an instance name for
// zeroconf, which puts it into a DNS name as it is. Decimal escapes, since
// zeroconf trims a trailing "." even after a backslash.
func escapeInstance(s string) string {
	return strings.NewReplacer(`\`, `\092`, ".", `\046`).Replace(s)
}

// hostName is the mDNS host name for the machine's host name: its first
// label in .local, as Bonjour and Avahi answer for it.
func hostName(h string) string {
	label, _, _ := strings.Cut(strings.Trim(h, "."), ".")
	return label + ".local."
}

// multicastInterfaces are the interfaces that are up and can multicast.
func multicastInterfaces() []net.Interface {
	all, _ := net.Interfaces()
	var out []net.Interface
	for _, iface := range all {
		if iface.Flags&net.FlagUp != 0 && iface.Flags&net.FlagMulticast != 0 {
			out = append(out, iface)
		}
	}
	return out
}

// addrs are the non-loopback addresses of ifaces.
func addrs(ifaces []net.Interface) []string {
	var out []string
	for _, iface := range ifaces {
		as, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() {
				out = append(out, n.IP.String())
			}
		}
	}
	return out
}
