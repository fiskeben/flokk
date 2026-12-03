package cli

import (
	"context"
	"strings"
	"testing"

	"flokk/internal/fakedevice"
)

func TestProxyRefusesWithoutDaemon(t *testing.T) {
	_, _, err := runCLI(t, fakedevice.New(), "", "proxy", "--no-mdns")
	if err == nil || !strings.Contains(err.Error(), "--no-daemon") {
		t.Fatal(err)
	}
}

func TestProxyReportsListenError(t *testing.T) {
	td := newTestDaemon(t, fakedevice.New())
	_, _, err := td.run(t, context.Background(), "proxy", "--no-mdns", "--listen", "not-an-addr")
	if err == nil || !strings.Contains(err.Error(), "listen on not-an-addr") {
		t.Fatal(err)
	}
}
