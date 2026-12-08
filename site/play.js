// usr.games' script for a game's page: Play starts the game right here, in place of its screen.
// It is the game's own release, built for a browser, run by glonk's player from site/play/glonk:
// glonk.js starts it, hands it the keys and draws it on a canvas of its own. Nothing of either
// loads until a visitor asks to play, by Play here or by arriving at #play from the front page.
// Without scripts, or without a keyboard and room, the page is the same with a note in place of
// Play.
"use strict";

(() => {
  const screen = document.getElementById("play");
  const page = screen?.closest(".page");
  if (!page || !screen.dataset.game) return;
  const { name, game, exec, player, open } = screen.dataset;

  // The games lay themselves out for the size they are given, which games.json sets for each: a
  // game whose drawing costs more for each cell plays smaller, and so faster. Its font is never
  // smaller than 10 pixels nor larger than 24, and its cell is never wider than half its font, so
  // at its smallest no wider than 5 pixels.
  const cols = Number(screen.dataset.cols), rows = Number(screen.dataset.rows), narrowest = 10, widest = 24;

  // glonk.js draws the game on a WebGL2 canvas, and cannot draw it without one, so a browser with
  // none is not offered Play.
  let webgl;
  const hasWebGL = () => {
    if (webgl === undefined) {
      try {
        const gl = document.createElement("canvas").getContext("webgl2");
        webgl = !!gl;
        gl?.getExtension("WEBGL_lose_context")?.loseContext();
      } catch {
        webgl = false;
      }
    }
    return webgl;
  };

  const el = (tag, props, ...children) => {
    const e = Object.assign(document.createElement(tag), props);
    e.append(...children);
    return e;
  };

  // A keyboard, and room for the game: a fine pointer is the best a page can tell of the first, and
  // the game has room where the page's column, which the window's margins and scrollbar leave it,
  // holds it at its smallest.
  const column = () => page.getBoundingClientRect().width;
  const canPlay = () =>
    typeof WebAssembly === "object" && "DecompressionStream" in window &&
    matchMedia("(any-pointer: fine)").matches && column() >= cols * narrowest * 0.5 && hasWebGL();

  const button = el("button", { type: "button", className: "rev start", textContent: "Play" });
  const offer = el("p", { className: "offer" });
  const say = (text) => offer.replaceChildren(el("span", { className: "dim", textContent: text }));
  const show = () => {
    if (page.classList.contains("playing")) return;
    if (canPlay()) offer.replaceChildren(button);
    else say(`With a keyboard and a wider screen, ${name} plays right here. Or take it home.`);
  };
  screen.append(offer);
  show();
  addEventListener("resize", show);

  // A game of a program that holds several plays in the program's build, opened at that game, and
  // stays with it: the program takes the game's name as its argument, which wasm_exec.js hands it
  // in argv, and glonk.js makes the Go that runs it. So the Go class is wrapped once it is loaded.
  let opened = !open;

  const loaded = {};
  const load = (src) => (loaded[src] ??= new Promise((ok, fail) => {
    document.head.append(el("script", { src, onload: ok, onerror: () => fail(new Error("it could not be loaded")) }));
  }));

  async function play() {
    if (page.classList.contains("playing") || !canPlay()) return;
    button.disabled = true;
    button.textContent = "Loading";
    const box = el("div", { className: "game", role: "application", ariaLabel: `${name}, playing. Tab leaves the game.` });
    const stop = el("button", { type: "button", className: "rev start", textContent: "Stop" });
    const bar = el("p", { className: "bar" }, stop, el("span", { className: "dim", textContent: "Tab leaves the game." }));

    const end = (how) => {
      box.remove();
      bar.remove();
      page.classList.remove("playing");
      if (location.hash === "#play") history.replaceState(null, "", location.pathname);
      button.disabled = false;
      button.textContent = "Play";
      show();
      if (how !== "quit") offer.append(el("span", { className: "dim", textContent: ` The game stopped: ${how}.` }));
      button.focus();
    };

    try {
      for (const src of [exec, player + "glonk.js"]) await load(src);
      if (!opened) {
        opened = true;
        const Go = globalThis.Go;
        globalThis.Go = class extends Go { constructor() { super(); this.argv = ["js", open]; } };
      }
      page.classList.add("playing");
      page.prepend(box, bar);
      // glonk.js makes a cell as tall as the font's size and half as wide, rounded down to whole
      // pixels of the screen, so a game's half-block pixels come out square. Where a pixel of the
      // page is one or two of the screen's, a font of 10 is a cell 5 pixels wide, and 160 columns
      // are 800; at other ratios, and for a font of an odd size at a ratio of 1, the cell comes out
      // a little narrower, never wider.
      const size = Math.max(narrowest, Math.min(widest, Math.floor(column() / (cols * 0.5))));
      // oto plays the games' sound; its audio worklet is a blob: script the policy refuses, and
      // without audioWorklet it plays through a ScriptProcessorNode, which needs none (#31).
      // shortcut: that node is deprecated and runs on the page's main thread; if a browser drops
      // it, oto must take its worklet from a file of the site.
      delete globalThis.BaseAudioContext?.prototype.audioWorklet;
      const running = await glonkPlay(box, {
        game, cols, rows,
        font: `${size}px "VT323", monospace`,
        colors: { foreground: "#45ff86", background: "#030a05" },
      });
      stop.addEventListener("click", running.stop);
      end(await running.done);
    } catch (err) {
      end(err.message);
    }
  }

  button.addEventListener("click", play);
  if (location.hash === "#play") play();
})();
