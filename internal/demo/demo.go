package demo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/jmjlabs/net-netcat/internal/netcat"
)

// Request configures an interactive netcat relay, hex-dump, or zero-I/O port scan run.
type Request struct {
	Mode     string `json:"mode"`
	Target   string `json:"target"`
	PortSpec string `json:"port_spec"`
	Payload  string `json:"payload"`
	HexDump  bool   `json:"hex_dump"`
}

// Response captures netcat stdout, bidirectional hex dump, scan results, and byte stats.
type Response struct {
	Mode        string              `json:"mode"`
	Output      string              `json:"output"`
	HexTrace    string              `json:"hex_trace"`
	ScanResults []netcat.ScanResult `json:"scan_results,omitempty"`
	Stats       netcat.RelayStats   `json:"stats"`
	Error       string              `json:"error,omitempty"`
}

// Engine simulates virtual TCP/UDP peers over net.Pipe for deterministic netcat execution.
type Engine struct{}

// NewEngine creates a stateless virtualized netcat demonstration engine.
func NewEngine() *Engine {
	return &Engine{}
}

// DispatchJSON parses a JSON Request and returns a JSON Response for WASM callers.
func (e *Engine) DispatchJSON(raw string) string {
	var req Request
	_ = json.Unmarshal([]byte(raw), &req)
	res := e.Execute(req)
	out, _ := json.Marshal(res)
	return string(out)
}

// Execute runs netcat.ScanPorts or netcat.RelayStream against virtual service responders.
func (e *Engine) Execute(req Request) Response {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "tcp-relay"
	}
	host := strings.TrimSpace(req.Target)
	if host == "" {
		host = "10.20.0.15"
	}

	if mode == "scan" {
		spec := strings.TrimSpace(req.PortSpec)
		if spec == "" {
			spec = "20-26"
		}
		pr, err := netcat.ParsePortRange(spec)
		if err != nil {
			return Response{Mode: mode, Error: err.Error()}
		}
		if pr.End-pr.Start > 64 {
			pr.End = pr.Start + 64
		}

		openSet := map[int]string{
			22:   "SSH-2.0-OpenSSH_9.9",
			25:   "ESMTP mx.jmjlabs.local",
			80:   "HTTP/1.1 net-web-server",
			443:  "TLS 1.3 ingress",
			6379: "RESP3 db-redis",
			7007: "RFC 862 net-echo-server",
			8080: "HTTP Layer-7 lb",
		}

		results := netcat.ScanPorts(context.Background(), host, pr, 200*time.Millisecond, func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, pStr, _ := net.SplitHostPort(addr)
			p, _ := strconv.Atoi(pStr)
			if _, ok := openSet[p]; ok {
				c1, c2 := net.Pipe()
				_ = c2.Close()
				return c1, nil
			}
			return nil, errors.New("connection refused")
		})

		var summary strings.Builder
		openCount := 0
		for _, r := range results {
			if r.Open {
				openCount++
				fmt.Fprintf(&summary, "[OPEN]   %s:%d (%s) succeeded!\n", r.Host, r.Port, openSet[r.Port])
			} else {
				fmt.Fprintf(&summary, "[CLOSED] %s:%d (connection refused)\n", r.Host, r.Port)
			}
		}
		fmt.Fprintf(&summary, "\nZero-I/O scan complete: %d/%d ports open", openCount, len(results))
		return Response{
			Mode:        mode,
			Output:      summary.String(),
			ScanResults: results,
		}
	}

	cConn, sConn := net.Pipe()
	go func() {
		defer sConn.Close()
		in, _ := io.ReadAll(sConn)
		var reply string
		switch mode {
		case "udp-echo":
			reply = "[UDP-DATAGRAM-ECHO] " + string(in)
		case "banner-grab":
			reply = "SSH-2.0-jmjlabs_bastion_1.0\r\nProtocol mismatch.\r\n"
		default:
			if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(string(in))), "GET ") ||
				strings.HasPrefix(strings.ToUpper(strings.TrimSpace(string(in))), "HEAD ") {
				reply = "HTTP/1.1 200 OK\r\nServer: jmjlabs-edge\r\nContent-Length: 19\r\n\r\nnetcat-raw-http-ok\n"
			} else {
				reply = "ACK (" + strconv.Itoa(len(in)) + " bytes): " + string(in)
			}
		}
		_, _ = io.WriteString(sConn, reply)
	}()

	var stdout bytes.Buffer
	var hexBuf bytes.Buffer
	var dumpWriter io.Writer
	if req.HexDump {
		dumpWriter = &hexBuf
	}

	stats := netcat.RelayStream(
		context.Background(),
		cConn,
		strings.NewReader(req.Payload),
		&stdout,
		2*time.Second,
		dumpWriter,
	)
	_ = cConn.Close()

	return Response{
		Mode:     mode,
		Output:   stdout.String(),
		HexTrace: hexBuf.String(),
		Stats:    stats,
	}
}

// RunCLI executes a scripted walkthrough of TCP stream relay, wire hex dumping, and -zv port scanning.
func RunCLI(w io.Writer) error {
	eng := NewEngine()
	_, _ = fmt.Fprintln(w, "=== net-netcat TCP/UDP Stream Relay, Hex-Dump & Zero-I/O Scanner Demonstration ===")

	r1 := eng.Execute(Request{
		Mode:    "tcp-relay",
		Payload: "GET /healthz HTTP/1.1\r\nHost: 10.20.0.15\r\n\r\n",
		HexDump: true,
	})
	_, _ = fmt.Fprintf(w, "\n--- 1. Raw TCP HTTP Probe + Canonical Hex Dump (-x) ---\nResponse:\n%s\nWire Hex Dump:\n%s", r1.Output, r1.HexTrace)

	r2 := eng.Execute(Request{
		Mode:     "scan",
		Target:   "10.20.0.15",
		PortSpec: "20-25",
	})
	_, _ = fmt.Fprintf(w, "\n--- 2. Zero-I/O Port Range Scan (-zv 10.20.0.15 20-25) ---\n%s\n", r2.Output)

	return nil
}
