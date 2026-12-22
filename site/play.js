// usr.games' script for a game's page: Play starts the game right here, in place of its screen.
// It is the game's own release, built for a browser, run by glonk's player from site/play/glonk:
// glonk.js starts it, hands it the keys and draws it on a canvas of its own. Nothing of either
// loads until a visitor asks to play, by Play here or by arriving at #play from the front page.
// Without scripts, or without a keyboard and room, the page is the same with a note in place of
// Play. A game whose page posts its runs, played by someone signed in on /account, is handed a pass
// from the relay, as tty1 hands one; a guest's page, and the page of any other game, asks the relay
// nothing.
"use strict";

(() => {
  const screen = document.getElementById("play");
  const page = screen?.closest(".page");
  if (!page || !screen.dataset.game) return;
  const { name, game, exec, player, posts } = screen.dataset;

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

  // The handle /account keeps, held to a handle's shape. Declared before show, which reads it at load.
  const handleShape = /^[a-z0-9]{3,16}$/;
  const hint = () => {
    try {
      const h = localStorage.getItem("handle");
      return h && handleShape.test(h) ? h : "";
    } catch {
      return "";
    }
  };

  const button = el("button", { type: "button", className: "rev start", textContent: "Play" });
  const offer = el("p", { className: "offer" });
  const say = (text) => offer.replaceChildren(el("span", { className: "dim", textContent: text }));
  // Beside Play, on a page that posts its runs, who it will play as, by the handle /account keeps.
  const as = () => {
    if (posts === undefined) return [];
    const h = hint();
    return [el("span", { className: "dim" }, ...(h ? [` Playing as ${h}.`] : [" Playing as a guest. ", el("a", { href: "/account", textContent: "Sign in" }), " to keep your scores."]))];
  };
  const show = () => {
    if (page.classList.contains("playing")) return;
    if (canPlay()) offer.replaceChildren(button, ...as());
    else say(`With a keyboard and a wider screen, ${name} plays right here. Or take it home.`);
  };
  screen.append(offer);
  show();
  addEventListener("resize", show);

  // The relay a pass is asked of and handed with, written here alone: never read from the page, an
  // address or the browser's storage. The pass is held to the shape tty1 holds it to
  // (usrgames/tty1, internal/arcade).
  const relay = "https://relay.usr.games";
  const passShape = /^p1\.[A-Za-z0-9_-]{54}\.[A-Za-z0-9_-]{43}$/;

  // A pass for a game whose page posts its runs, asked of the relay with the session's cookie, and
  // only where /account left the handle: 5 seconds at most and no redirect followed, as tty1 asks.
  // It gives the game's environment, both variables tty1 run gives or neither, and what to say of
  // it. A 401 is a session that ended, and takes the handle with it; anything else plays as a guest.
  // It never fails.
  const pass = async () => {
    if (posts === undefined || !hint()) return { env: {}, said: "" };
    try {
      const answer = await fetch(relay + "/v2/play", { method: "POST", credentials: "include", redirect: "error", signal: AbortSignal.timeout(5000) });
      if (answer.status === 401) {
        try {
          localStorage.removeItem("handle");
        } catch { /* nothing was kept */ }
        return { env: {}, said: "Your sign-in has ended. Sign in again to keep your scores." };
      }
      const p = answer.ok ? await answer.json() : null;
      if (typeof p?.token === "string" && passShape.test(p.token) && typeof p.handle === "string" && handleShape.test(p.handle)) {
        return { env: { TTY1_PLAY: p.token, TTY1_RELAY: relay }, said: `Playing as ${p.handle}.` };
      }
    } catch { /* no answer the arcade wrote, in time */ }
    return { env: {}, said: "Playing as a guest: the arcade could not be reached." };
  };

  // glonk.js makes the Go that runs the game, so the Go class is wrapped once it is loaded, to hand
  // the game its environment, the pass or nothing. Its argument stays the one wasm_exec.js gives,
  // since a game given any other exits.
  let wrapped = false, env = {};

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
      const asked = pass();
      for (const src of [exec, player + "glonk.js"]) await load(src);
      if (!wrapped) {
        wrapped = true;
        const Go = globalThis.Go;
        globalThis.Go = class extends Go { constructor() { super(); this.env = env; } };
      }
      const given = await asked;
      env = given.env;
      if (given.said) bar.append(el("span", { className: "dim", textContent: given.said }));
      document.documentElement.classList.add("played");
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
      // A browser scrolls to #play as the page loads, but not where the game came in first, nor as
      // the page is loaded again. A game already in the window whole stays where it is.
      if (location.hash === "#play") box.scrollIntoView({ block: "nearest" });
      stop.addEventListener("click", running.stop);
      end(await running.done);
    } catch (err) {
      end(err.message);
    }
  }

  button.addEventListener("click", play);
  if (location.hash === "#play") play();
})();
