//go:build !darwin

package proxy

import "os"

// localHostName is the name the system's mDNS responder (Avahi, Windows)
// answers for in .local: the host name.
func localHostName() (string, error) { return os.Hostname() }
