"use strict";

const $ = (selector) => document.querySelector(selector);
const host = $("#term");
const demo = $("#demo");
const hint = $("#hint");
hint.textContent = "Loading the local demo…";
const copy = $("#copy");
const expand = $("#expand");
const scenes = document.querySelectorAll("[data-scene]");
const hints = {
  chat: "Click the terminal, type a message and press Enter.",
  browse: "Press r to reply or o to inspect a picture.",
  explore: "Pick a channel with the arrows, then press Enter.",
  search: "Type music and press Enter to switch channels.",
  voice: "Press Enter then y to join muted. Press m to toggle mute.",
  media: "Enter opens the picture. Esc returns to chat.",
};
const keys = { esc: "\x1b", up: "\x1b[A", down: "\x1b[B", enter: "\r" };

if (navigator.clipboard) {
  copy.hidden = false;
  copy.onclick = async () => {
    try {
      await navigator.clipboard.writeText($("code").textContent);
      copy.textContent = "Copied";
    } catch {
      copy.textContent = "Select text to copy";
    }
  };
}

async function start() {
  const go = new Go();
  const response = await fetch("demo.wasm");
  if (!response.ok) throw Error("demo unavailable");
  const { instance } =
    response.headers.get("Content-Type") === "application/wasm"
      ? await WebAssembly.instantiateStreaming(response, go.importObject)
      : await WebAssembly.instantiate(
          await response.arrayBuffer(),
          go.importObject,
        );
  go.run(instance).then(failed, failed);
  const small = matchMedia("(max-width: 700px)");
  const term = new Terminal({
    fontSize: small.matches ? 12 : 15,
    lineHeight: 1.12,
    fontFamily: "monospace",
    scrollback: 0,
    convertEol: true,
    screenReaderMode: true,
    theme: {
      background: "#080e16",
      foreground: "#e3ebf2",
      brightBlack: "#8ea5b8",
      brightCyan: "#68e0c9",
      cyan: "#68e0c9",
    },
  });
  const fit = new FitAddon.FitAddon();
  term.loadAddon(fit);
  term.open(host);
  term.attachCustomKeyEventHandler((event) => event.key !== "Tab");
  let lastScene;
  function draw(data = "", action = "") {
    const [text, scene] = demoFrame(data, term.cols, term.rows, action);
    if (scene !== lastScene) {
      for (const button of scenes)
        button.setAttribute(
          "aria-pressed",
          String(button.dataset.scene === scene),
        );
      hint.textContent = hints[scene];
      lastScene = scene;
    }
    term.write("\x1b[?25l\x1b[H" + text, () => {
      $("#fallback").hidden = true;
      demo.dataset.ready = "true";
    });
  }
  function resize() {
    term.options.fontSize = small.matches ? 12 : 15;
    fit.fit();
    term.resize(Math.min(240, term.cols), Math.min(100, term.rows));
    draw();
  }
  resize();
  new ResizeObserver(resize).observe(host);
  term.onData((data) => draw(data));
  for (const button of [
    ...scenes,
    $("#reset"),
    ...document.querySelectorAll("[data-key]"),
  ]) {
    button.disabled = false;
    button.onclick = () => {
      draw(
        keys[button.dataset.key],
        button === $("#reset") ? "reset" : button.dataset.scene,
      );
      if (button.dataset.scene) demo.scrollIntoView({ block: "nearest" });
      term.focus();
    };
  }
  expand.hidden = !document.fullscreenEnabled;
  expand.onclick = () =>
    document.fullscreenElement
      ? document.exitFullscreen()
      : demo.requestFullscreen();
  document.addEventListener("fullscreenchange", () => {
    expand.setAttribute(
      "aria-label",
      document.fullscreenElement ? "Exit fullscreen" : "Enter fullscreen",
    );
  });
}

function failed() {
  host.hidden = true;
  $("#fallback").hidden = false;
  hint.textContent =
    "Demo unavailable. Reload to retry or follow the setup guide below.";
  for (const button of [...scenes, ...demo.querySelectorAll("button")])
    button.disabled = true;
}

start().catch(failed);
