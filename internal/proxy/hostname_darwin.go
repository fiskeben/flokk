package proxy

import (
	"os"
	"os/exec"
	"strings"
)

// localHostName is the name macOS answers for in .local: the Bonjour name
// (System Settings > Sharing), which can differ from os.Hostname.
func localHostName() (string, error) {
	out, err := exec.Command("scutil", "--get", "LocalHostName").Output()
	if name := strings.TrimSpace(string(out)); err == nil && name != "" {
		return name, nil
	}
	return os.Hostname()
}
