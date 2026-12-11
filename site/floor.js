// usr.games' one script. On the front page the wall is the menu, as tty1's floor is: the screen
// you point at, or reach with the arrow keys, is the one you face. It plays, and its words show
// on it. Without this script the screens are still links, the first one plays, and its words
// show under the wall.
"use strict";

(() => {
  const rows = [...document.querySelectorAll(".wall .row")];
  const words = [...document.querySelectorAll(".faced .att")];
  if (!rows.length || rows.length !== words.length) return;
  const cells = rows.map((row) => row.parentElement);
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
    const i = rows.indexOf(e.target.closest(".row"));
    if (i < 0 || i === on) return;
    pick(i);
    if (document.activeElement?.closest(".wall")) rows[i].focus({ preventScroll: true });
  });
  // A tap or a click focuses a link in some browsers. Facing it then would move the rows under the
  // finger before the click lands, so only a focus the keys made, which the page rings, faces.
  const keyed = (row) => { try { return row.matches(":focus-visible"); } catch { return true; } };
  rows.forEach((row, i) => row.addEventListener("focus", () => { if (on !== i && keyed(row)) pick(i); }));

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
