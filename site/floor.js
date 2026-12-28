// usr.games' one script. On the front page the wall is the menu, as tty1's floor is: the screen
// you point at, or reach with the arrow keys, is the one you face. It plays, and its words show
// on it. Without this script the screens are still links, the first one plays, and its words
// show under the wall.
"use strict";

(() => {
  // The word of the link a visitor came by, as hn in /?hn, goes on to the games' pages and to
  // /account, whose scripts read it, by the wall or without it. This page keeps and sends nothing
  // of it.
  if (/^\?[a-z]{1,16}$/.test(location.search)) {
    for (const a of document.querySelectorAll('.wall a, .faced a, a[href="/account"]')) a.search = location.search;
  }

  const all = [...document.querySelectorAll(".wall .row")];
  const said = [...document.querySelectorAll(".faced .att")];
  if (!all.length || all.length !== said.length) return;

  // A player's favourites are kept in this browser by the games' names alone, and sent nowhere.
  // What else the key may hold counts for nothing: a value that is not a list, a name the wall
  // lacks, a name twice, or one too long to be a list of the wall's names. The next mark writes
  // over it. Storage that cannot be read leaves the wall without favourites.
  const key = "favourites";
  const names = all.map((row) => row.pathname.slice(1));
  let store = null, kept = null, list = [];
  try {
    store = localStorage;
    kept = store.getItem(key);
  } catch {
    store = null;
  }
  try {
    if (kept && kept.length <= 4096) list = JSON.parse(kept);
  } catch { /* not a list: no favourites */ }
  const fav = new Set(Array.isArray(list) ? names.filter((n) => list.includes(n)) : []);

  // The favourites come first, each part in the wall's own order, and the page is put in that
  // order before anything reads it, so the keys, the face and what is drawn agree. A mark made
  // since moves its screen at the next visit, never while choosing, as on tty1's floor.
  const order = names.map((_, i) => i).sort((a, b) => fav.has(names[b]) - fav.has(names[a]));
  const rows = order.map((i) => all[i]), words = order.map((i) => said[i]);
  const shown = order.map((i) => names[i]);
  const cells = rows.map((row) => row.parentElement);
  if (fav.size) {
    document.querySelector(".wall").append(...cells);
    document.querySelector(".faced").prepend(...words);
  }
  document.querySelector(".floor").classList.add("tile");

  let on = 0;
  const pick = (i) => {
    on = i;
    cells.forEach((cell, k) => cell.classList.toggle("on", k === i));
    rows.forEach((row, k) => { row.querySelector(".moving").hidden = k !== i; });
    words.forEach((w, k) => { w.hidden = k !== i; });
    // A game's words move once into its own screen's cell, after its link, and stay there.
    cells[i].append(words[i]);
  };

  // A mouse faces the screen it moves onto; a tap only follows the link. The wall moving under a
  // still pointer does not: browsers send a move then, at the same place, which would fight the
  // keys, so the first move after load and any move at the last one's place face nothing, wherever
  // the pointer rests. Words hanging over a screen are its neighbour's, not its link, so a pointer
  // on them keeps the face; on the part of the screen they leave in view, it faces that screen.
  // Where the keys were in the wall, they follow the face, so the screen with focus is always the
  // one lit, and return plays it.
  let at = null;
  document.addEventListener("pointermove", (e) => {
    const was = at;
    at = `${e.clientX},${e.clientY}`;
    if (was === null || at === was || e.pointerType !== "mouse" || !(e.target instanceof Element)) return;
    const i = cells.indexOf(e.target.closest(".cell"));
    if (i < 0 || i === on) return;
    pick(i);
    if (document.activeElement?.closest(".wall")) rows[i].focus({ preventScroll: true });
  });
  // A tap or a click focuses a link in some browsers. Facing it then would move the rows under the
  // finger before the click lands, so only a focus the keys made, which the page rings, faces.
  const keyed = (el) => { try { return el.matches(":focus-visible"); } catch { return true; } };
  rows.forEach((row, i) => row.addEventListener("focus", () => { if (on !== i && keyed(row)) pick(i); }));

  // Each screen has a button that marks its game a favourite, or unmarks it; F does the same for
  // the screen faced. The marks are kept in the wall's order, and with none the key goes. A write
  // that fails is passed over, and the mark holds while the page is open, as on tty1's floor.
  const marks = store ? cells.map((cell, i) => {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "mark";
    b.textContent = "*";
    b.addEventListener("click", () => favour(i));
    b.addEventListener("focus", () => { if (on !== i && keyed(b)) pick(i); });
    cell.append(b);
    return b;
  }) : [];
  const show = (i) => {
    const marked = fav.has(shown[i]);
    cells[i].classList.toggle("fav", marked);
    marks[i].setAttribute("aria-label", `${marked ? "Unmark" : "Mark"} ${shown[i]} as a favourite`);
  };
  const favour = (i) => {
    if (!store) return;
    if (fav.has(shown[i])) fav.delete(shown[i]);
    else fav.add(shown[i]);
    show(i);
    try {
      if (fav.size) store.setItem(key, JSON.stringify(names.filter((n) => fav.has(n))));
      else store.removeItem(key);
    } catch { /* kept for this visit alone */ }
  };
  marks.forEach((_, i) => show(i));

  // The columns are however many screens share the first one's line.
  const cols = () => cells.filter((c) => c.offsetTop === cells[0].offsetTop).length;
  const still = matchMedia("(prefers-reduced-motion: reduce)");

  // The arrows walk the wall from anywhere on the page that is not a place to type, and the
  // screen faced stays in the middle of the window. Return on a screen follows its link; with
  // nothing focused, it follows the faced one's.
  document.addEventListener("keydown", (e) => {
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    if (e.target instanceof Element && e.target.closest("input, textarea, select, [contenteditable]")) return;
    if (e.key === "Enter" && e.target === document.body) {
      rows[on].click();
      return;
    }
    if (e.key === "f" || e.key === "F") {
      if (!e.repeat) favour(on);
      return;
    }
    const c = cols(), n = rows.length;
    // As on tty1's floor: Up and Down keep the column and stop at the wall's edge, but Down onto a
    // short last row takes its last screen.
    const next = {
      ArrowLeft: Math.max(0, on - 1),
      ArrowRight: Math.min(n - 1, on + 1),
      ArrowUp: on - c >= 0 ? on - c : on,
      ArrowDown: on + c < n ? on + c : Math.floor(on / c) < Math.floor((n - 1) / c) ? n - 1 : on,
    }[e.key];
    if (next === undefined) return;
    e.preventDefault();
    rows[next].focus({ preventScroll: true });
    rows[next].scrollIntoView({ block: "center", behavior: still.matches ? "auto" : "smooth" });
  });

  pick(0);
})();
