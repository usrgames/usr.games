// usr.games' one script. On the front page the wall is the menu, as tty1's floor is: the screen
// you point at, or reach with the arrow keys, is the one you face. It plays in its own colours,
// and its words show under the wall. Without this script the screens are still links and the
// first one plays.
"use strict";

(() => {
  const rows = [...document.querySelectorAll(".wall .row")];
  const words = [...document.querySelectorAll(".faced .att")];
  if (!rows.length || rows.length !== words.length) return;

  let on = 0;
  const pick = (i) => {
    on = i;
    rows.forEach((row, k) => {
      row.classList.toggle("on", k === i);
      row.querySelector(".moving").hidden = k !== i;
    });
    words.forEach((w, k) => { w.hidden = k !== i; });
  };

  // A pointer faces the screen it moves onto. The wall scrolling under a still pointer does not:
  // browsers send a move then, at the same place, which would fight the keys.
  let at = "";
  rows.forEach((row, i) => {
    row.addEventListener("mousemove", (e) => {
      const here = `${e.clientX},${e.clientY}`;
      if (here === at) return;
      at = here;
      if (on !== i) pick(i);
    });
    row.addEventListener("focus", () => pick(i));
  });

  // The columns are however many screens share the first one's line.
  const cols = () => rows.filter((r) => r.offsetTop === rows[0].offsetTop).length;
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
    const step = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -cols(), ArrowDown: cols() }[e.key];
    if (!step) return;
    e.preventDefault();
    const next = Math.max(0, Math.min(rows.length - 1, on + step));
    rows[next].focus({ preventScroll: true });
    rows[next].scrollIntoView({ block: "center", behavior: still.matches ? "auto" : "smooth" });
  });

  pick(0);
})();
