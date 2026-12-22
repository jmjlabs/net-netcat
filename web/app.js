(function () {
  const badge = document.getElementById("wasmStatus");
  const term = document.getElementById("terminalOut");
  const modeBadge = document.getElementById("modeBadge");
  const modeEl = document.getElementById("mode");
  const hexEl = document.getElementById("hexFlag");
  const hostEl = document.getElementById("targetHost");
  const portEl = document.getElementById("portSpec");
  const payloadEl = document.getElementById("stdinPayload");

  const presets = {
    http: { mode: "tcp-relay", hex: "true", port: "80", payload: "GET /healthz HTTP/1.1\r\nHost: 10.20.0.15\r\n\r\n" },
    banner: { mode: "banner-grab", hex: "true", port: "22", payload: "SSH-2.0-probe\r\n" },
    udp: { mode: "udp-echo", hex: "true", port: "7007", payload: "udp-netcat-probe-packet" },
    scan: { mode: "scan", hex: "false", port: "20-26", payload: "" },
    "scan-web": { mode: "scan", hex: "false", port: "78-82", payload: "" }
  };

  document.querySelectorAll("[data-preset]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const p = presets[btn.dataset.preset];
      if (!p) return;
      modeEl.value = p.mode;
      hexEl.value = p.hex;
      portEl.value = p.port;
      payloadEl.value = p.payload;
      execute();
    });
  });

  function execute() {
    if (typeof window.jmjDemoDispatch !== "function") return;
    const res = JSON.parse(window.jmjDemoDispatch(JSON.stringify({
      mode: modeEl.value,
      target: hostEl.value,
      port_spec: portEl.value,
      payload: payloadEl.value,
      hex_dump: hexEl.value === "true"
    })));

    modeBadge.textContent = res.mode;
    if (res.error) {
      term.textContent = "net-netcat: " + res.error;
      return;
    }

    let text = res.output || "";
    if (res.hex_trace) {
      text += "\n\n--- Wire Hex Dump (-x) ---\n" + res.hex_trace;
    }
    term.textContent = text;
    document.getElementById("mTx").textContent = (res.stats && res.stats.tx_bytes) || 0;
    document.getElementById("mRx").textContent = (res.stats && res.stats.rx_bytes) || 0;
  }

  document.getElementById("runBtn").addEventListener("click", execute);

  async function bootWasm() {
    try {
      const go = new Go();
      const result = await WebAssembly.instantiateStreaming(fetch("./demo.wasm"), go.importObject);
      go.run(result.instance);
      badge.textContent = "Go 1.27 WASM Active";
      badge.classList.add("ready");
      execute();
    } catch (err) {
      badge.textContent = "WASM Load Failed";
      term.textContent = "Unable to load demo.wasm: " + err.message;
    }
  }

  bootWasm();
})();
