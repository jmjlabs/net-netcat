package netcat

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"
)

// ScanResult captures the connectivity outcome of a single zero-I/O (-z) port probe.
type ScanResult struct {
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Open      bool   `json:"open"`
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

// RelayStats summarizes bytes transferred across both directions of a netcat session.
type RelayStats struct {
	TxBytes uint64 `json:"tx_bytes"`
	RxBytes uint64 `json:"rx_bytes"`
}

// RelayStream copies bidirectionally between local stdin/stdout and conn with TCP half-close propagation
// and optional hex-dump formatting onto dumpWriter.
func RelayStream(
	ctx context.Context,
	conn net.Conn,
	stdin io.Reader,
	stdout io.Writer,
	idleTimeout time.Duration,
	dumpWriter io.Writer,
) RelayStats {
	var txTotal uint64
	var rxTotal uint64
	var dumpMu sync.Mutex

	writeDump := func(prefix string, chunk []byte, offset uint64) {
		if dumpWriter == nil || len(chunk) == 0 {
			return
		}
		formatted := FormatHexDump(prefix, chunk, offset)
		dumpMu.Lock()
		_, _ = io.WriteString(dumpWriter, formatted)
		dumpMu.Unlock()
	}

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)

	// Outbound leg: stdin -> conn
	go func() {
		defer wg.Done()
		buf := make([]byte, 16*1024)
		for {
			n, err := stdin.Read(buf)
			if n > 0 {
				if idleTimeout > 0 {
					_ = conn.SetWriteDeadline(time.Now().Add(idleTimeout))
				}
				w, wErr := conn.Write(buf[:n])
				if w > 0 {
					writeDump("TX", buf[:w], txTotal)
					txTotal += uint64(w)
				}
				if wErr != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		if tcpConn, ok := conn.(*net.TCPConn); ok {
			_ = tcpConn.CloseWrite()
		} else if cw, ok := conn.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}()

	// Inbound leg: conn -> stdout
	go func() {
		defer wg.Done()
		buf := make([]byte, 16*1024)
		for {
			if idleTimeout > 0 {
				_ = conn.SetReadDeadline(time.Now().Add(idleTimeout))
			}
			n, err := conn.Read(buf)
			if n > 0 {
				writeDump("RX", buf[:n], rxTotal)
				rxTotal += uint64(n)
				_, _ = stdout.Write(buf[:n])
			}
			if err != nil {
				break
			}
		}
	}()

	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-ctx.Done():
		_ = conn.Close()
		<-done
	}

	return RelayStats{
		TxBytes: txTotal,
		RxBytes: rxTotal,
	}
}

// ScanPorts performs sequential TCP zero-I/O (-z) connect probes across [pr.Start..pr.End].
func ScanPorts(
	ctx context.Context,
	host string,
	pr PortRange,
	timeout time.Duration,
	dialFn func(ctx context.Context, network, addr string) (net.Conn, error),
) []ScanResult {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	if dialFn == nil {
		d := &net.Dialer{Timeout: timeout}
		dialFn = d.DialContext
	}

	results := make([]ScanResult, 0, pr.End-pr.Start+1)
	for port := pr.Start; port <= pr.End; port++ {
		if ctx.Err() != nil {
			break
		}
		target := net.JoinHostPort(host, strconv.Itoa(port))
		pCtx, cancel := context.WithTimeout(ctx, timeout)
		start := time.Now()
		conn, err := dialFn(pCtx, "tcp", target)
		elapsed := time.Since(start).Milliseconds()
		cancel()

		if err != nil {
			results = append(results, ScanResult{
				Host:      host,
				Port:      port,
				Open:      false,
				LatencyMs: elapsed,
				Error:     err.Error(),
			})
			continue
		}
		_ = conn.Close()
		results = append(results, ScanResult{
			Host:      host,
			Port:      port,
			Open:      true,
			LatencyMs: elapsed,
		})
	}
	return results
}

// RelayUDPClient sends stdin payload frames to a remote UDP endpoint and reads back responses until idleTimeout or ctx expiry.
func RelayUDPClient(
	ctx context.Context,
	addr string,
	stdin io.Reader,
	stdout io.Writer,
	waitTimeout time.Duration,
	dumpWriter io.Writer,
) (RelayStats, error) {
	raddr, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return RelayStats{}, err
	}
	conn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return RelayStats{}, err
	}
	defer conn.Close()

	payload, err := io.ReadAll(stdin)
	if err != nil {
		return RelayStats{}, err
	}

	var stats RelayStats
	if len(payload) > 0 {
		w, wErr := conn.Write(payload)
		if wErr != nil {
			return stats, wErr
		}
		stats.TxBytes = uint64(w)
		if dumpWriter != nil {
			_, _ = io.WriteString(dumpWriter, FormatHexDump("TX", payload[:w], 0))
		}
	}

	if waitTimeout <= 0 {
		waitTimeout = 300 * time.Millisecond
	}
	_ = conn.SetReadDeadline(time.Now().Add(waitTimeout))
	buf := make([]byte, 65535)
	for {
		if ctx.Err() != nil {
			break
		}
		n, rErr := conn.Read(buf)
		if n > 0 {
			if dumpWriter != nil {
				_, _ = io.WriteString(dumpWriter, FormatHexDump("RX", buf[:n], stats.RxBytes))
			}
			stats.RxBytes += uint64(n)
			_, _ = stdout.Write(buf[:n])
			_ = conn.SetReadDeadline(time.Now().Add(waitTimeout))
		}
		if rErr != nil {
			break
		}
	}
	return stats, nil
}

// FormatHexDump formats raw bytes in canonical 16-byte hex + printable ASCII columns prefixed by direction.
func FormatHexDump(direction string, data []byte, startOffset uint64) string {
	var out bytes.Buffer
	for off := 0; off < len(data); off += 16 {
		end := off + 16
		if end > len(data) {
			end = len(data)
		}
		row := data[off:end]
		fmt.Fprintf(&out, "%s %08x  ", direction, startOffset+uint64(off))

		for i := 0; i < 16; i++ {
			if i < len(row) {
				fmt.Fprintf(&out, "%02x ", row[i])
			} else {
				out.WriteString("   ")
			}
			if i == 7 {
				out.WriteByte(' ')
			}
		}

		out.WriteString(" |")
		for _, b := range row {
			if b >= 32 && b <= 126 {
				out.WriteByte(b)
			} else {
				out.WriteByte('.')
			}
		}
		out.WriteString("|\n")
	}
	return out.String()
}
