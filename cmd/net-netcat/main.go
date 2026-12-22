package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/jmjlabs/net-netcat/internal/demo"
	"github.com/jmjlabs/net-netcat/internal/netcat"
)

func main() {
	opts, err := netcat.ParseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "net-netcat: %v\n", err)
		os.Exit(2)
	}

	if opts.RunDemo {
		if err := demo.RunCLI(os.Stdout); err != nil {
			os.Exit(1)
		}
		return
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	var dumpWriter io.Writer
	if opts.HexDump {
		dumpWriter = os.Stderr
	}

	pr, err := netcat.ParsePortRange(opts.PortSpec)
	if err != nil {
		fmt.Fprintf(os.Stderr, "net-netcat: %v\n", err)
		os.Exit(2)
	}

	if opts.ZeroIO {
		results := netcat.ScanPorts(ctx, opts.Host, pr, opts.Timeout, nil)
		anyOpen := false
		for _, r := range results {
			if r.Open {
				anyOpen = true
				if opts.Verbose {
					fmt.Fprintf(os.Stderr, "Connection to %s %d port [tcp/*] succeeded! (%dms)\n", r.Host, r.Port, r.LatencyMs)
				}
			} else if opts.Verbose {
				fmt.Fprintf(os.Stderr, "net-netcat: connect to %s port %d (tcp) failed: %s\n", r.Host, r.Port, r.Error)
			}
		}
		if !anyOpen {
			os.Exit(1)
		}
		return
	}

	addr := net.JoinHostPort(opts.Host, strconv.Itoa(pr.Start))

	if opts.Listen {
		if err := runListener(ctx, opts, addr, dumpWriter); err != nil && !errors.Is(err, context.Canceled) {
			fmt.Fprintf(os.Stderr, "net-netcat: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if opts.UDP {
		_, uErr := netcat.RelayUDPClient(ctx, addr, os.Stdin, os.Stdout, opts.Timeout, dumpWriter)
		if uErr != nil {
			fmt.Fprintf(os.Stderr, "net-netcat: %v\n", uErr)
			os.Exit(1)
		}
		return
	}

	dialer := &net.Dialer{Timeout: opts.Timeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "net-netcat: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close()
	if opts.Verbose {
		fmt.Fprintf(os.Stderr, "Connected to %s\n", conn.RemoteAddr().String())
	}
	netcat.RelayStream(ctx, conn, os.Stdin, os.Stdout, opts.IdleTimeout, dumpWriter)
}

func runListener(ctx context.Context, opts netcat.Options, addr string, dumpWriter io.Writer) error {
	if opts.UDP {
		pc, err := net.ListenPacket("udp", addr)
		if err != nil {
			return err
		}
		defer pc.Close()
		go func() {
			<-ctx.Done()
			_ = pc.Close()
		}()

		buf := make([]byte, 65535)
		var rxOff uint64
		for {
			n, peer, rErr := pc.ReadFrom(buf)
			if n > 0 {
				if dumpWriter != nil {
					_, _ = io.WriteString(dumpWriter, netcat.FormatHexDump("RX", buf[:n], rxOff))
				}
				rxOff += uint64(n)
				_, _ = os.Stdout.Write(buf[:n])
				if opts.Verbose {
					fmt.Fprintf(os.Stderr, "UDP packet (%d bytes) from %s\n", n, peer.String())
				}
				if !opts.KeepOpen {
					return nil
				}
			}
			if rErr != nil {
				return nil
			}
		}
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	if opts.Verbose {
		fmt.Fprintf(os.Stderr, "Listening on %s\n", ln.Addr().String())
	}

	for {
		conn, aErr := ln.Accept()
		if aErr != nil {
			if ctx.Err() != nil || errors.Is(aErr, net.ErrClosed) {
				return nil
			}
			return aErr
		}
		if opts.Verbose {
			fmt.Fprintf(os.Stderr, "Connection received from %s\n", conn.RemoteAddr().String())
		}
		netcat.RelayStream(ctx, conn, os.Stdin, os.Stdout, opts.IdleTimeout, dumpWriter)
		_ = conn.Close()
		if !opts.KeepOpen {
			return nil
		}
	}
}
