package ircmesh

import (
	"bytes"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// logBuf is a Config.Log tests can read while the server writes.
type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// wait waits until a line matching re has been logged.
func (l *logBuf) wait(t *testing.T, re string) {
	t.Helper()
	rx := regexp.MustCompile(re)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for line := range strings.SplitSeq(l.String(), "\n") {
			if rx.MatchString(line) {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("nothing logged matching %q; got:\n%s", re, l.String())
}

func TestLogDefaultIsQuiet(t *testing.T) {
	log := &logBuf{}
	h := newHarness(t, withNodes(newFake()), func(c *Config) { c.Log = log })
	c := h.dial(t)
	c.register("foo")
	h.d.Inject(rx(arveNum, 0, "hello"))
	c.expect(`PRIVMSG #LongFast :?hello$`)
	c.send("PRIVMSG #LongFast :hi there")
	settle()
	if got := log.String(); got != "" {
		t.Fatalf("logged without -verbose:\n%s", got)
	}
}

func TestLogVerbose(t *testing.T) {
	log := &logBuf{}
	h := newHarness(t, withNodes(newFake()), func(c *Config) {
		c.Log, c.Level, c.Password = log, LogVerbose, "secret"
	})
	bad := h.dial(t)
	bad.send("PASS wrong")
	bad.send("NICK foo")
	bad.send("USER u 0 * :r")
	log.wait(t, `127\.0\.0\.1:\d+: wrong password$`)
	log.wait(t, `127\.0\.0\.1:\d+: closing: Closing link \(bad password\)$`)

	c := h.dial(t)
	c.send("CAP LS 302")
	c.send("CAP REQ :server-time message-tags")
	c.send("PASS secret")
	c.send("CAP END")
	c.register("foo")
	log.wait(t, `127\.0\.0\.1:\d+: connected$`)
	log.wait(t, `: registered as foo \(capabilities: message-tags server-time\)$`)

	h.d.Inject(rx(0x0a0b0c0d, 0, "secret words"))
	c.expect(`PRIVMSG #LongFast :?secret words$`)
	log.wait(t, `n0c0d joined #LongFast \(heard there\)$`)
	log.wait(t, `message from n0c0d on #LongFast$`)

	c.send("PRIVMSG #LongFast :more secret words")
	log.wait(t, `: message to #LongFast, 1 part$`)
	log.wait(t, `message to #LongFast \(id [0-9a-f]{8}\): `)

	c.send("QUIT")
	log.wait(t, `: closing: Closing link \(quit\)$`)
	log.wait(t, `: disconnected$`)
	if strings.Contains(log.String(), "secret words") || strings.Contains(log.String(), " <- ") {
		t.Fatalf("-verbose logged message text or IRC lines:\n%s", log.String())
	}
}

func TestLogDebug(t *testing.T) {
	log := &logBuf{}
	h := newHarness(t, withNodes(newFake()), func(c *Config) {
		c.Log, c.Level, c.Password = log, LogDebug, "hunter2"
	})
	c := h.dial(t)
	c.send("PASS hunter2")
	c.register("foo")
	log.wait(t, `127\.0\.0\.1:\d+ <- PASS \*\*\*\*$`)
	log.wait(t, `127\.0\.0\.1:\d+ <- NICK foo$`)
	log.wait(t, `127\.0\.0\.1:\d+ -> :ircmesh 001 Ricco :Welcome to the mesh, Ricco$`)
	log.wait(t, `: registered as foo`) // debug includes verbose

	h.d.Inject(rx(arveNum, 4, "from the mesh"))
	c.expect(`PRIVMSG #Ryfylke :?from the mesh$`)
	log.wait(t, `node -> from !1bf0411d to \^all ch 4 TEXT_MESSAGE_APP id [0-9a-f]{8} "from the mesh"$`)

	c.send("PRIVMSG AS02 :to the mesh")
	log.wait(t, `node <- from !ab2c9b0a to !1bf0411d ch 0 TEXT_MESSAGE_APP id [0-9a-f]{8} "to the mesh"$`)
	if strings.Contains(log.String(), "hunter2") {
		t.Fatalf("the password was logged:\n%s", log.String())
	}
}
