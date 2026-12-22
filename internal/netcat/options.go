package netcat

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// Options defines BSD/OpenBSD netcat-compatible operational flags.
type Options struct {
	Listen      bool
	KeepOpen    bool
	UDP         bool
	ZeroIO      bool
	HexDump     bool
	Verbose     bool
	PortSpec    string
	Host        string
	Timeout     time.Duration
	IdleTimeout time.Duration
	RunDemo     bool
}

// PortRange represents an inclusive TCP/UDP port scan range.
type PortRange struct {
	Start int
	End   int
}

// ParseArgs parses netcat CLI flags (-l, -k, -u, -z, -x, -v, -p, -w, -i, -demo) and positional host/port arguments.
func ParseArgs(args []string) (Options, error) {
	opts := Options{
		Timeout: 5 * time.Second,
	}
	var pos []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "-demo", "--demo":
			opts.RunDemo = true
			return opts, nil
		case "-l":
			opts.Listen = true
		case "-k":
			opts.KeepOpen = true
		case "-u":
			opts.UDP = true
		case "-z":
			opts.ZeroIO = true
		case "-x", "--hex":
			opts.HexDump = true
		case "-v":
			opts.Verbose = true
		case "-lk", "-kl":
			opts.Listen = true
			opts.KeepOpen = true
		case "-zv", "-vz":
			opts.ZeroIO = true
			opts.Verbose = true
		case "-lu", "-ul":
			opts.Listen = true
			opts.UDP = true
		case "-p":
			i++
			if i >= len(args) {
				return opts, errors.New("missing value for -p")
			}
			opts.PortSpec = args[i]
		case "-w":
			i++
			if i >= len(args) {
				return opts, errors.New("missing value for -w")
			}
			secs, err := strconv.ParseFloat(args[i], 64)
			if err != nil || secs <= 0 {
				return opts, errors.New("-w timeout must be positive seconds")
			}
			opts.Timeout = time.Duration(secs * float64(time.Second))
		case "-i":
			i++
			if i >= len(args) {
				return opts, errors.New("missing value for -i")
			}
			secs, err := strconv.ParseFloat(args[i], 64)
			if err != nil || secs <= 0 {
				return opts, errors.New("-i idle timeout must be positive seconds")
			}
			opts.IdleTimeout = time.Duration(secs * float64(time.Second))
		default:
			if strings.HasPrefix(a, "-") {
				return opts, errors.New("unknown flag: " + a)
			}
			pos = append(pos, a)
		}
	}

	if opts.Listen {
		if opts.ZeroIO {
			return opts, errors.New("cannot combine -l (listen) and -z (zero-I/O scan)")
		}
		switch len(pos) {
		case 0:
			if opts.PortSpec == "" {
				return opts, errors.New("listen mode requires a port")
			}
			opts.Host = "0.0.0.0"
		case 1:
			if opts.PortSpec == "" {
				opts.Host = "0.0.0.0"
				opts.PortSpec = pos[0]
			} else {
				opts.Host = pos[0]
			}
		case 2:
			opts.Host = pos[0]
			opts.PortSpec = pos[1]
		default:
			return opts, errors.New("too many positional arguments for listen mode")
		}
		return opts, nil
	}

	if len(pos) != 2 {
		return opts, errors.New("client mode requires <host> <port|start-end>")
	}
	opts.Host = pos[0]
	opts.PortSpec = pos[1]
	return opts, nil
}

// ParsePortRange parses either a single port ("8080") or an inclusive range ("8000-8005").
func ParsePortRange(spec string) (PortRange, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return PortRange{}, errors.New("empty port specification")
	}
	if dash := strings.IndexByte(trimmed, '-'); dash >= 0 {
		start, err1 := parseValidPort(trimmed[:dash])
		end, err2 := parseValidPort(trimmed[dash+1:])
		if err1 != nil || err2 != nil || start > end {
			return PortRange{}, errors.New("invalid port range: " + spec)
		}
		return PortRange{Start: start, End: end}, nil
	}
	p, err := parseValidPort(trimmed)
	if err != nil {
		return PortRange{}, err
	}
	return PortRange{Start: p, End: p}, nil
}

func parseValidPort(s string) (int, error) {
	p, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || p < 0 || p > 65535 {
		return 0, errors.New("port out of range (0..65535): " + s)
	}
	return p, nil
}
