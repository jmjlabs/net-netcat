package netcat_test

import (
	"bytes"
	"context"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jmjlabs/net-netcat/internal/netcat"
)

func TestParseArgsAndPortRanges(t *testing.T) {
	opts, err := netcat.ParseArgs([]string{"-zv", "-w", "2", "127.0.0.1", "8000-8003"})
	if err != nil {
		t.Fatalf("ParseArgs: %v", err)
	}
	if !opts.ZeroIO || !opts.Verbose || opts.Host != "127.0.0.1" {
		t.Fatalf("unexpected options: %+v", opts)
	}
	pr, err := netcat.ParsePortRange(opts.PortSpec)
	if err != nil || pr.Start != 8000 || pr.End != 8003 {
		t.Fatalf("unexpected port range: %+v err=%v", pr, err)
	}

	listenOpts, err := netcat.ParseArgs([]string{"-lk", "9090"})
	if err != nil || !listenOpts.Listen || !listenOpts.KeepOpen || listenOpts.PortSpec != "9090" {
		t.Fatalf("unexpected listen options: %+v err=%v", listenOpts, err)
	}
}

func TestTCPBidirectionalRelayHalfCloseAndHexDump(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()

	serverDone := make(chan string, 1)
	go func() {
		srvConn, aErr := ln.Accept()
		if aErr != nil {
			return
		}
		defer srvConn.Close()
		var srvOut bytes.Buffer
		netcat.RelayStream(
			context.Background(),
			srvConn,
			strings.NewReader("pong-from-listener"),
			&srvOut,
			2*time.Second,
			nil,
		)
		serverDone <- srvOut.String()
	}()

	clientConn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer clientConn.Close()

	var clientOut bytes.Buffer
	var hexDump bytes.Buffer
	stats := netcat.RelayStream(
		context.Background(),
		clientConn,
		strings.NewReader("ping-from-client"),
		&clientOut,
		2*time.Second,
		&hexDump,
	)

	gotByServer := <-serverDone
	if gotByServer != "ping-from-client" {
		t.Fatalf("server received %q, want ping-from-client", gotByServer)
	}
	if clientOut.String() != "pong-from-listener" {
		t.Fatalf("client received %q, want pong-from-listener", clientOut.String())
	}
	if stats.TxBytes != 16 || stats.RxBytes != 18 {
		t.Fatalf("unexpected byte stats: %+v", stats)
	}
	if !strings.Contains(hexDump.String(), "TX 00000000") || !strings.Contains(hexDump.String(), "RX 00000000") {
		t.Fatalf("expected TX and RX hex dump frames, got:\n%s", hexDump.String())
	}
}

func TestZeroIOPortScannerAndUDPExchange(t *testing.T) {
	// Open one real TCP port and scan [openPort .. openPort+1]
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, aErr := ln.Accept()
			if aErr != nil {
				return
			}
			_ = c.Close()
		}
	}()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	openPort, _ := strconv.Atoi(portStr)

	results := netcat.ScanPorts(
		context.Background(),
		"127.0.0.1",
		netcat.PortRange{Start: openPort, End: openPort},
		time.Second,
		nil,
	)
	if len(results) != 1 || !results[0].Open {
		t.Fatalf("expected open port %d detected, got %+v", openPort, results)
	}

	// Verify UDP datagram relay against ephemeral UDP echo listener
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ListenPacket: %v", err)
	}
	defer pc.Close()

	go func() {
		buf := make([]byte, 2048)
		n, peer, rErr := pc.ReadFrom(buf)
		if rErr == nil {
			_, _ = pc.WriteTo(append([]byte("ACK:"), buf[:n]...), peer)
		}
	}()

	var udpOut bytes.Buffer
	udpStats, err := netcat.RelayUDPClient(
		context.Background(),
		pc.LocalAddr().String(),
		strings.NewReader("datagram-test"),
		&udpOut,
		150*time.Millisecond,
		io.Discard,
	)
	if err != nil {
		t.Fatalf("RelayUDPClient: %v", err)
	}
	if udpOut.String() != "ACK:datagram-test" || udpStats.TxBytes != 13 {
		t.Fatalf("unexpected UDP result: out=%q stats=%+v", udpOut.String(), udpStats)
	}
}
