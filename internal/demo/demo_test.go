package demo

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestNetcatDemoEngine(t *testing.T) {
	eng := NewEngine()
	raw := eng.DispatchJSON(`{"mode":"scan","target":"10.20.0.15","port_spec":"21-25"}`)
	var scanRes Response
	if err := json.Unmarshal([]byte(raw), &scanRes); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !strings.Contains(scanRes.Output, "10.20.0.15:22") || !strings.Contains(scanRes.Output, "[OPEN]") {
		t.Fatalf("expected open port 22 in scan output:\n%s", scanRes.Output)
	}

	relayRes := eng.Execute(Request{Mode: "tcp-relay", Payload: "hello-nc", HexDump: true})
	if relayRes.Stats.TxBytes != 8 || !strings.Contains(relayRes.HexTrace, "TX 00000000") {
		t.Fatalf("unexpected relay output: %+v", relayRes)
	}

	var buf bytes.Buffer
	if err := RunCLI(&buf); err != nil {
		t.Fatalf("RunCLI: %v", err)
	}
	if !strings.Contains(buf.String(), "Zero-I/O scan complete") {
		t.Fatalf("unexpected CLI walkthrough output")
	}
}
