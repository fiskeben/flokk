package proxy

import "testing"

// macOS hostnames already end in .local; zeroconf's own Register would
// advertise them as "name.local.local.".
func TestHostName(t *testing.T) {
	for in, want := range map[string]string{
		"WOPR-2.local": "WOPR-2.local.", "WOPR-2.local.": "WOPR-2.local.",
		"raspberrypi": "raspberrypi.local.", "mylocal": "mylocal.local.",
	} {
		if got := hostName(in); got != want {
			t.Errorf("hostName(%q) = %q, want %q", in, got, want)
		}
	}
}
