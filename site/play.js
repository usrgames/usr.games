// usr.games' script for a game's page: Play starts the game right here, in place of its screen.
// It is the game's own release, built for a browser, run by glonk's player from site/play/glonk:
// glonk.js starts it, hands it the keys and draws it on a canvas of its own. Nothing of either
// loads until a visitor asks to play, by Play here or by arriving at #play from the front page.
// Full screen gives the running game the whole screen: its letters grow and its grid stays as it is.
// Without scripts, or without a keyboard and room, the page is the same with a note in place of
// Play. A game whose page posts its runs, played by someone signed in on /account, is handed a pass
// from the relay, as tty1 hands one, and what they use of its prizes. Under the game stand the day's
// best, and what the game gives to copy, a result or an invite. For those the page asks the relay for
// the day's board and tells it of a start, a finished run of the day and a copy, signed in or not,
// with no cookie: a guest's page asks it nothing else.
"use strict";

(() => {
  const screen = document.getElementById("play");
  const page = screen?.closest(".page");
  if (!page || !screen.dataset.game) return;
  const { name, game, exec, player, posts } = screen.dataset;

  // The games lay themselves out for the size they are given, which games.json sets for each: a
  // game whose drawing costs more for each cell plays smaller, and so faster. In the page's column
  // its font is never smaller than 10 pixels nor larger than 24, and its cell is never wider than
  // half its font, so at its smallest no wider than 5 pixels.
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

  // The word of the link a visitor came by, as shared in ?shared, to this page or to the front page,
  // which hands it on. It is sent with what is counted, and the page's links to /account carry it to
  // where it is sent with a new account.
  const src = /^\?[a-z]{1,16}$/.test(location.search) ? location.search.slice(1) : "";
  const account = "/account" + (src && "?" + src);
  for (const a of document.querySelectorAll('a[href="/account"]')) a.href = account;

  // An address with #join=CODE, an invite's, starts the game as #play does, and hands it the code of
  // the room to join: four letters, none of them I or O, in either case. With anything else after
  // #join= the game starts and is handed no code.
  const arrived = () => /^#(play$|join(=|$))/.test(location.hash);
  const code = (text) => (typeof text === "string" && /^[A-HJ-NP-Z]{4}$/i.test(text) ? text.toUpperCase() : "");
  const room = () => (location.hash.startsWith("#join=") ? code(location.hash.slice(6)) : "");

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
    return [el("span", { className: "dim" }, ...(h ? [` Playing as ${h}.`] : [" Playing as a guest. ", el("a", { href: account, textContent: "Sign in" }), " to keep your scores."]))];
  };
  const show = () => {
    if (page.classList.contains("playing")) return;
    if (canPlay()) offer.replaceChildren(button, ...as());
    else say(`With a keyboard and a wider screen, ${name} plays right here. Or take it home.`);
  };
  screen.append(offer);
  show();
  // What is said changes only with the answer: said again it would take the focus off Play, and the
  // line of how a game stopped with it, as the window shrinks back out of full screen.
  addEventListener("resize", () => { if (canPlay() !== button.isConnected) show(); });

  // The relay a pass is asked of and handed with, written here alone: never read from the page, an
  // address or the browser's storage. The pass is held to the shape tty1 holds it to
  // (usrgames/tty1, internal/arcade).
  const relay = "https://relay.usr.games";
  const passShape = /^p1\.[A-Za-z0-9_-]{54}\.[A-Za-z0-9_-]{43}$/;

  // What the player uses of each kind, as tty1 hands it to a game: cue=maple,felt=blue, by kind, each
  // kind and name held to the shape tty1 holds it to.
  const pairs = (uses) => Object.entries(uses ?? {})
    .filter(([kind, used]) => /^[a-z]{1,16}$/.test(kind) && typeof used === "string" && /^[a-z][a-z-]{0,23}$/.test(used))
    .map((pair) => pair.join("=")).sort().join(",");

  // A pass for a game whose page posts its runs, asked of the relay with the session's cookie, and
  // only where /account left the handle: 5 seconds at most and no redirect followed, as tty1 asks.
  // It gives the game's environment, the variables tty1 run gives or none, and what to say of it.
  // The handle kept is the one the arcade answers, which may have been changed since. A 401 is a
  // session that ended, and takes the handle with it; anything else plays as a guest. It never fails.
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
        try {
          if (hint() && hint() !== p.handle) localStorage.setItem("handle", p.handle);
        } catch { /* kept as it was */ }
        const uses = pairs(p.uses);
        return { env: { TTY1_PLAY: p.token, TTY1_RELAY: relay, ...(uses && { TTY1_USES: uses }) }, said: `Playing as ${p.handle}.` };
      }
    } catch { /* no answer the arcade wrote, in time */ }
    return { env: {}, said: "Playing as a guest: the arcade could not be reached." };
  };

  // The two calls anyone's page makes carry no cookie. A count is sent once and waited for by nobody;
  // one that does not arrive is not counted, and nothing is said of it.
  const count = async (event) => {
    try {
      await fetch(relay + "/v2/count", {
        method: "POST", credentials: "omit", redirect: "error", signal: AbortSignal.timeout(5000),
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ game: name, event, ...(src && { src }) }),
      });
    } catch { /* not counted */ }
  };

  // What stands under the game: a result and an invite to copy, and the day's board. It comes into
  // the page with the first of them, so that a page with none is as it was.
  const result = el("div"), invite = el("div"), board = el("section");
  const under = el("div", { className: "under" }, result, invite, board);
  const put = (at, ...what) => {
    at.replaceChildren(...what);
    if (what.length && !under.isConnected) screen.after(under);
  };

  // The day's ten best, held to the shapes tty1 holds them to, and with its day, so that a page left
  // open past midnight UTC does not call yesterday's today's. Nobody on it shows nothing. No answer,
  // or one that is no board, changes nothing.
  const marks = [..."•♠♣♥♦♪★☼☺☻♫►◄▲▼◆◇○●■□☆"]; // the marks tty1 prints beside a handle
  const placed = (p) => typeof p?.handle === "string" && handleShape.test(p.handle) && [p.rank, p.score].every((n) => Number.isSafeInteger(n) && n > 0);
  const ask = async () => {
    try {
      const answer = await fetch(relay + "/v2/board/" + name, { credentials: "omit", redirect: "error", signal: AbortSignal.timeout(5000) });
      const b = answer.ok ? await answer.json() : null;
      if (!/^\d{4}-\d{2}-\d{2}$/.test(b?.day) || !Array.isArray(b.board) || !b.board.every(placed)) return;
      const rows = b.board.slice(0, 10).map((p) => el("li", {},
        el("span", { className: "dim", textContent: p.rank }),
        el("span", { textContent: marks.includes(p.mark) ? `${p.handle} ${p.mark}` : p.handle }),
        el("span", { className: "hot", textContent: p.score })));
      put(board, ...(rows.length ? [
        el("h2", {}, "The day's best ", el("span", { className: "dim", textContent: `${b.day} (UTC)` })),
        el("ol", { className: "board" }, ...rows),
      ] : []));
    } catch { /* no board, in time */ }
  };
  ask();

  // Words to copy and the button that copies them, or nothing. Where the browser refuses, they are
  // selected, so that a visitor's own copy takes them. The keyboard goes back to a game that plays.
  const give = (at, text, label) => {
    if (!text) return put(at);
    const words = el("p", { className: "words", textContent: text });
    const told = el("span", { className: "dim", role: "status" });
    const copy = el("button", { type: "button", className: "rev start", textContent: label });
    copy.addEventListener("click", async () => {
      count("copy");
      try {
        await navigator.clipboard.writeText(text);
        told.textContent = "Copied.";
        page.querySelector(".game canvas")?.focus({ preventScroll: true });
      } catch {
        getSelection().selectAllChildren(words);
        told.textContent = "Your browser did not copy it. It is selected, so you can copy it yourself.";
      }
    });
    put(at, words, el("p", {}, copy, " ", told));
  };

  // What a playing game tells the page, by events of the window's: a finished run of the day, with
  // the two lines of its result, and the code of a room whose host waits, or "" once nobody does.
  // Neither is shown but in its own shape: a result is this game's line and its address, under 200
  // characters, all of them printed.
  const home = "https://usr.games/" + name;
  const finished = ({ detail }) => {
    const [line, at, ...more] = typeof detail === "string" ? detail.split("\n") : [""];
    if (!line.startsWith(`usr.games ${name} `) || at !== home + "?shared" || more.length || [...detail].length >= 200 || /[\p{C}\p{Zl}\p{Zp}]/u.test(line)) return;
    count("end");
    give(result, detail, "Copy");
    setTimeout(ask, 5000); // by when the arcade has the run, if it was posted
  };
  const waiting = (at) => give(invite, at && `${home}?invite#join=${at}`, "Copy invite");

  // glonk.js makes the Go that runs the game, so the Go class is wrapped once it is loaded, to hand
  // the game its environment, the pass and a room to join, or nothing. Its argument stays the one
  // wasm_exec.js gives, since a game given any other exits.
  let wrapped = false, env = {};

  const loaded = {};
  const load = (src) => (loaded[src] ??= new Promise((ok, fail) => {
    document.head.append(el("script", { src, onload: ok, onerror: () => fail(new Error("it could not be loaded")) }));
  }));

  // What the button that fills the window says in the page, and what it says once it has.
  const fullWindow = "Full window", backToPage = "Back to page";

  async function play() {
    if (button.disabled || !canPlay()) return;
    const join = room();
    button.disabled = true;
    button.textContent = "Loading";
    const box = el("div", { className: "game", role: "application", ariaLabel: `${name}, playing. Tab leaves the game.` });
    const stop = el("button", { type: "button", className: "rev start", textContent: "Stop" });
    const bar = el("p", { className: "bar" }, stop, el("span", { className: "dim", textContent: "Tab leaves the game." }));

    // glonk.js makes a cell as tall as the font's size and half as wide, rounded down to whole
    // pixels of the screen, so a game's half-block pixels come out square. Where a pixel of the
    // page is one or two of the screen's, a font of 10 is a cell 5 pixels wide, and 160 columns
    // are 800; at other ratios, and for a font of an odd size at a ratio of 1, the cell comes out
    // a little narrower, never wider. In full screen the box is the screen, and in the window it
    // is all the window but the line of buttons: there the game takes all of it that its shape can.
    const filling = () => document.fullscreenElement === box;
    const root = document.documentElement;
    const windowed = () => root.classList.contains("windowed");
    const fit = () => filling() || windowed()
      ? Math.min(2 * box.clientWidth / cols, box.clientHeight / rows)
      : Math.max(narrowest, Math.min(widest, Math.floor(column() / (cols * 0.5))));

    // A box taken off the page while it fills the screen leaves full screen by itself. One taken off
    // while the browser is still opening the screen for it can leave the browser there with nothing
    // in it, so the opening asked for last is waited for, though never for long.
    let opening;
    // Where the page was scrolled to as the game took the window. The page closes up then, so it is
    // put back there after.
    let was = 0;
    const over = new AbortController();
    const end = async (how) => {
      over.abort();
      waiting("");
      await Promise.race([opening, new Promise((ok) => setTimeout(ok, 3000))]);
      box.remove();
      bar.remove();
      page.classList.remove("playing");
      if (windowed()) {
        root.classList.remove("windowed");
        scrollTo(0, was);
      }
      if (arrived()) history.replaceState(null, "", location.pathname);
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
      env = { ...given.env, ...(join && { TTY1_JOIN: join }) };
      if (given.said) bar.append(el("span", { className: "dim", textContent: given.said }));
      root.classList.add("played");
      page.classList.add("playing");
      page.prepend(box, bar);
      // oto plays the games' sound; its audio worklet is a blob: script the policy refuses, and
      // without audioWorklet it plays through a ScriptProcessorNode, which needs none (#31).
      // shortcut: that node is deprecated and runs on the page's main thread; if a browser drops
      // it, oto must take its worklet from a file of the site.
      delete globalThis.BaseAudioContext?.prototype.audioWorklet;
      addEventListener("usrgames:result", finished, { signal: over.signal });
      addEventListener("usrgames:invite", ({ detail }) => waiting(code(detail)), { signal: over.signal });
      const running = await glonkPlay(box, {
        game, cols, rows,
        font: `${fit()}px "VT323", monospace`,
        colors: { foreground: "#45ff86", background: "#030a05" },
      });
      stop.addEventListener("click", running.stop);
      count("start");

      const on = (target, type, fn) => target.addEventListener(type, fn, { capture: true, signal: over.signal });
      // A new size takes the player a few milliseconds, and a browser tells of a resize once a frame
      // at most. Most change nothing: the column's sizes are whole, and the size it has costs nothing.
      const resize = () => running.size(fit());
      on(window, "resize", resize);
      resize(); // the window may have changed while the game loaded
      // A browser scrolls to #play as the page loads, but not where the game came in first, nor as
      // the page is loaded again, nor to a #join. A game already in the window whole stays where it is.
      if (arrived()) box.scrollIntoView({ block: "nearest" });

      const focus = () => box.querySelector("canvas").focus({ preventScroll: true });
      // The game hears the repeats and the release of Escape and Return only where it heard them go
      // down, and the focus has not left it since. So it hears nothing of an Escape pressed in full
      // screen, which is the browser's and leaves it, nor of the Return that pressed Full window or
      // Full screen. What is kept from the game does nothing else either, as what it hears does not:
      // an Escape would leave Safari's own full screen window.
      const down = new Set();
      const key = (e) => {
        if (e.key !== "Escape" && e.key !== "Enter") return;
        if (e.type === "keydown" && !e.repeat && !(e.key === "Escape" && filling())) down.add(e.key);
        if (!down.has(e.key)) {
          e.preventDefault();
          e.stopPropagation();
        }
        if (e.type === "keyup") down.delete(e.key);
      };
      on(document, "focusout", () => down.clear());
      on(document, "keydown", key);
      on(document, "keyup", key);

      // The game fills the browser's window by one class on the whole page, with which the stylesheet
      // hides all that the game would cover: from Tab and from a screen reader too. No key is taken.
      const fill = el("button", { type: "button", className: "rev start", textContent: fullWindow });
      fill.addEventListener("click", () => {
        if (!windowed()) was = scrollY;
        root.classList.toggle("windowed");
        fill.textContent = windowed() ? backToPage : fullWindow;
        resize();
        if (!windowed()) scrollTo(0, was);
        focus();
      });
      stop.after(fill);

      // WebKit hands a page in full screen on an iPad no letter and no digit, so there is no button
      // there. An iPad may call itself a Mac, but no Mac has a touch screen.
      const iPad = navigator.maxTouchPoints > 0 && /^(Mac|iP)/.test(navigator.platform);
      if (document.fullscreenEnabled && !iPad) {
        const full = el("button", { type: "button", className: "rev start", textContent: "Full screen" });
        // The box leaves its place in the page while it fills the screen, and the page under it closes
        // up and may scroll, so where the page was is put back.
        let top = 0;
        full.addEventListener("click", () => {
          top = scrollY;
          focus();
          opening = box.requestFullscreen().catch(() => { /* refused: the game plays on in the page */ });
        });
        fill.after(full);
        on(document, "fullscreenchange", () => {
          resize();
          if (filling()) focus();
          else scrollTo(0, top);
        });
        // The box covers the page, so the focus leaving it leaves full screen too, and lands on Stop,
        // where Tab leads in the page. Tab is taken here, before the browser moves the focus: Chrome
        // lets nothing under the box have it, and would give it to its own toolbar. A window left for
        // another keeps the game its focused element, and stays as it is.
        const leave = () => document.exitFullscreen().then(() => stop.focus(), () => { /* left already */ });
        on(document, "focusout", () => {
          if (filling() && !box.contains(document.activeElement)) leave();
        });
        on(document, "keydown", (e) => {
          if (e.key !== "Tab" || e.ctrlKey || e.altKey || e.metaKey || !filling()) return;
          e.preventDefault();
          leave();
        });
      }
      end(await running.done);
    } catch (err) {
      end(err.message);
    }
  }

  button.addEventListener("click", play);
  if (arrived()) play();
  // Another invite pasted over the one the page was opened with loads nothing again.
  addEventListener("hashchange", () => { if (arrived()) play(); });
})();
