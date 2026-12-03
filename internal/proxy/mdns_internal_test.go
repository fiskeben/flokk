package proxy

import "testing"

// macOS hostnames already end in .local; zeroconf's own Register would
// advertise them as "name.local.local.". Avahi answers for the first label
// of a fully qualified host name only.
func TestHostName(t *testing.T) {
	for in, want := range map[string]string{
		"WOPR-2.local": "WOPR-2.local.", "WOPR-2.local.": "WOPR-2.local.",
		"raspberrypi": "raspberrypi.local.", "mylocal": "mylocal.local.",
		"box.example.com": "box.local.",
	} {
		if got := hostName(in); got != want {
			t.Errorf("hostName(%q) = %q, want %q", in, got, want)
		}
	}
}

// zeroconf puts the instance name into a DNS name unescaped: a dot would
// split it into two labels and a backslash would escape what follows.
func TestEscapeInstance(t *testing.T) {
	for in, want := range map[string]string{
		"flokk proxy - Base (BS)":     "flokk proxy - Base (BS)",
		"flokk proxy - v2.5 base":     `flokk proxy - v2\0465 base`,
		`flokk proxy - a\b`:           `flokk proxy - a\092b`,
		"flokk proxy - trailing dot.": `flokk proxy - trailing dot\046`,
	} {
		if got := escapeInstance(in); got != want {
			t.Errorf("escapeInstance(%q) = %q, want %q", in, got, want)
		}
	}
}
