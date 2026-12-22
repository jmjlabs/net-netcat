# net-netcat

BSD/OpenBSD `nc`-compatible TCP and UDP socket Swiss-army utility in Go 1.27 featuring full-duplex stream splicing, TCP half-close (`SHUT_WR`) propagation, persistent multi-session listening (`-lk`), zero-I/O port-range scanning (`-zv`), canonical 16-column wire hex dumping (`-x`), and a Go WebAssembly playground.

## System Intention & Functional Specification

`net-netcat` provides arbitrary stream and datagram plumbing across raw network sockets for ad-hoc protocol debugging, pipe transfers, banner grabbing, and port reachability verification:

- **Client & Persistent Listener Modes:** Connects outbound to `<host> <port>` over TCP or UDP (`-u`), or binds local sockets (`-l`, `-p`) with optional keep-open session recycling (`-k` / `-lk`).
- **Full-Duplex Half-Close Relay:** Pumps `stdin -> socket` and `socket -> stdout` concurrently in independent goroutines; when `stdin` reaches `EOF`, `RelayStream` invokes `CloseWrite()` (`FIN`) while continuing to drain inbound bytes from the remote peer until remote `EOF`.
- **Zero-I/O Port Range Scanner (`-z`):** Evaluates single ports or inclusive `start-end` port ranges with bounded per-port `-w` dial timeouts and `-v` latency reporting without transmitting application payload bytes.
- **Canonical Wire Hex Inspector (`-x`):** Formats live `TX` and `RX` byte chunks in synchronized 16-byte hexadecimal + printable ASCII columns without corrupting binary `stdout` pipes (emitting diagnostics to `stderr`).

## Architecture & Data Flow

```text
  Stdin / Pipe                                    Stdout / Pipe
       |                                                ^
       v                                                |
 +------------------------------------------------------+-----+
 |                         net-netcat                         |
 |                                                            |
 |  +------------------+    +------------------------------+  |
 |  | ParseArgs        |--->| Mode Dispatcher              |  |
 |  | -l -k -u -z -x -w|    | - Client TCP / UDP           |  |
 |  +------------------+    | - Listener (-l / -lk)        |  |
 |                          | - Zero-I/O Port Scanner (-z) |  |
 |                          +--------------+---------------+  |
 |                                         |                  |
 |                                         v                  |
 |                          +------------------------------+  |
 |                          | Full-Duplex RelayStream      |  |
 |                          | - TX Goroutine + CloseWrite()|  |
 |                          | - RX Goroutine + IdleTimer   |  |
 |                          | - Mutex-Synced Hex Dumper    |  |
 |                          +--------------+---------------+  |
 +-----------------------------------------|------------------+
                                           v
                                  TCP / UDP net.Conn
```

## Module Responsibilities

| Module / File | Responsibility |
| :--- | :--- |
| `cmd/net-netcat/main.go` | CLI entrypoint handling OS signal cancellation (`SIGINT`/`SIGTERM`), TCP/UDP dialers, `-l`/`-lk` listeners, and exit-code semantics. |
| `internal/netcat/options.go` | POSIX/BSD short and combined flag parser (`-lk`, `-zv`, `-lu`, `-w`, `-i`, `-x`, `-p`) and `start-end` port-range validator. |
| `internal/netcat/engine.go` | Concurrent `RelayStream` half-close pump, `ScanPorts` zero-I/O TCP prober, `RelayUDPClient` datagram exchanger, and 16-byte `FormatHexDump` formatter. |
| `internal/demo/demo.go` | In-memory `net.Pipe()` service responder and port-scan simulator driving `make demo` and the Go WebAssembly browser UI. |
| `cmd/wasm-demo/main.go` | `GOOS=js GOARCH=wasm` bridge exporting live socket relay, hex inspection, and port-range scanning to `web/`. |
| `internal/netcat/engine_test.go` | Unit and integration tests verifying flag combinations, full-duplex half-close TCP relays, TX/RX hex dumps, `-z` port scanning, and UDP round-trips. |

## Design Decisions & Trade-offs

- **Asymmetric Half-Close vs. Immediate Socket Close on Stdin EOF:** Naive pipes like `printf "GET / HTTP/1.0\r\n\r\n" | nc host 80` reach `stdin` `EOF` microseconds after writing the request—long before the remote HTTP server responds. Calling `CloseWrite()` on the outbound leg while keeping the inbound read goroutine alive prevents premature socket teardown.
- **Hex Dump Isolation onto `stderr`:** Writing `-x` hex diagnostics to `dumpWriter` (`os.Stderr` in CLI mode) under a dedicated mutex keeps `os.Stdout` byte-exact so `net-netcat -x host port > artifact.bin` can capture binary transfers while simultaneously displaying wire frames.
- **Combined Short-Flag Compatibility:** Supporting BSD idioms like `-zv`, `-lk`, and `-lu` alongside individual flags matches operator muscle memory in shell scripts and container health probes.

## Time & Space Complexity

*Note: Complexity assumes stream volume $N$ bytes with 16 KiB relay buffers, or a `-z` scan across $P$ ports.*

| Operation | Time Complexity | Space Complexity |
| :--- | :--- | :--- |
| Flag & Port-Range Parsing | $O(A)$ for $A$ CLI arguments | $O(1)$ |
| Bidirectional TCP Stream Relay ($N$ bytes) | $O(N)$ across 2 goroutines | $O(1)$ fixed (two 16 KiB buffers) |
| Hex-Dump Formatting ($B$-byte chunk) | $O(B)$ | $O(B)$ formatted line buffer |
| Zero-I/O Port Range Scan ($P$ ports) | $O(P \cdot T)$ bounded by timeout $T$ | $O(P)$ scan result slice |

## Edge Cases Handled

- **Immediate `stdin` EOF on Piped Probes:** Flushes all outbound bytes and half-closes only the write channel so delayed server responses still stream completely to `stdout`.
- **Conflicting Mode Flags:** Rejects invalid flag combinations such as `-l` paired with `-z`, inverted port ranges (`9000-8000`), or ports outside `0..65535` with exit status `2`.
- **Non-Printable Binary Bytes in Hex Dumps:** Maps byte values outside printable ASCII (`0x20..0x7E`) to `.` in the right-hand ASCII gutter so control characters cannot corrupt terminal state.
- **Signal Interrupt Mid-Transfer:** Context cancellation closes active sockets/listeners cleanly to unblock blocking `Read`/`Accept` syscalls without hanging the shell.

## Usage & Verification Commands

```bash
# Run formatting check, static analysis, and race-detector test suite
make lint
make test

# Run self-contained local CLI stream, hex-dump & port-scan walkthrough
make demo

# Build standalone binary and static GitHub Pages WASM playground (./dist)
make build
make build-pages

# Probe raw HTTP with bidirectional hex dump
printf "HEAD / HTTP/1.1\r\nHost: example.com\r\nConnection: close\r\n\r\n" | ./bin/net-netcat -x example.com 80

# Scan local port range with 1-second timeout
./bin/net-netcat -zv -w 1 127.0.0.1 8000-8010
```

## Key Engineering Learnings

- **Interface-Aware Half-Close Support:** Checking both `*net.TCPConn` and a generic `interface{ CloseWrite() error }` allows custom stream wrappers and TLS connections to participate in graceful half-closes without type-assertion panics.
- **UDP Read Framing Without Connection State:** Because UDP lacks `FIN`/`EOF` packets, `RelayUDPClient` refreshes a sliding read deadline after each inbound datagram so multi-packet replies complete cleanly without blocking indefinitely.
