package cli

import (
	"errors"
	"fmt"
	"net"

	"github.com/spf13/cobra"

	"flokk/internal/nodeconn"
	"flokk/internal/proxy"
)

func newProxyCmd(a *app) *cobra.Command {
	var listen string
	var backlog, noMDNS bool
	cmd := &cobra.Command{
		Use:   "proxy",
		Short: "Share the daemon's node link over TCP, for the Meshtastic apps",
		Long: `Serve the node's TCP API (as on port 4403) from the daemon's link, so the
Meshtastic apps can connect alongside flokk commands and ircmesh instead
of taking the node's one connection. Each app connection gets its own
daemon session. The proxy advertises itself over Bonjour unless --no-mdns.

Anyone who can reach the listening address controls the node, including
its admin settings. Use --listen to bind a single address.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if a.DaemonSocket == "" || a.noDaemon {
				return errors.New("flokk proxy shares the daemon's node link and can't run with --no-daemon or FLOKK_NO_DAEMON")
			}
			r, err := a.resolveConn()
			if err != nil {
				return err
			}
			timeout := a.timeout
			if timeout == 0 {
				timeout = nodeconn.HandshakeTimeout(nodeconn.KindOf(r.Flags))
			}
			dial, err := a.daemonDial().RawDialer(r.Flags, backlog, timeout)
			if err != nil {
				return r.Wrap(err)
			}
			ln, err := net.Listen("tcp", listen)
			if err != nil {
				return fmt.Errorf("listen on %s: %w", listen, err)
			}
			defer ln.Close()
			if !noMDNS {
				if stop, err := a.advertise(cmd, listen, ln.Addr().(*net.TCPAddr).Port); err != nil {
					fmt.Fprintf(a.Stderr, "warning: not advertising over Bonjour: %v\n", err)
				} else {
					defer stop()
				}
			}
			fmt.Fprintf(a.Stderr, "proxy listening on %s for %s — anyone who can reach it controls the node\n", ln.Addr(), r)
			srv := &proxy.Server{Dial: dial, Logf: func(format string, args ...any) {
				fmt.Fprintf(a.Stderr, format+"\n", args...)
			}}
			return srv.Serve(cmdContext(cmd), ln)
		},
	}
	f := cmd.Flags()
	f.StringVar(&listen, "listen", ":4403", "address to listen on (host:port)")
	f.BoolVar(&backlog, "backlog", false, "give app connections the messages the daemon kept while no listener was attached (otherwise they stay for 'listen')")
	f.BoolVar(&noMDNS, "no-mdns", false, "don't advertise the proxy over Bonjour")
	return cmd
}

// advertise announces the proxy over Bonjour under the node's name, unless
// listen is a loopback address. The returned func withdraws it.
func (a *app) advertise(cmd *cobra.Command, listen string, port int) (func(), error) {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return nil, err
	}
	ifaces, ok, err := proxy.Interfaces(host)
	if err != nil || !ok {
		return func() {}, err
	}
	c, err := a.connect(cmd)
	if err != nil {
		return nil, fmt.Errorf("read the node's name: %w", err)
	}
	st := c.State()
	c.Close()
	instance := proxy.Instance(st)
	stop, err := proxy.Advertise(instance, port, proxy.TXT(st), ifaces)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(a.Stderr, "advertising %q over Bonjour\n", instance)
	return stop, nil
}
