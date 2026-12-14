package sitecheck

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

// wall opens the front page in a headless Chrome, with the page's focus as a window in front has
// it, and waits until floor.js has made the wall the menu and the letters have loaded. It asks only
// what the page can answer at once, never a promise that a navigation would cut short.
func wall(t *testing.T) tab {
	t.Helper()
	url, _ := served(t)
	p := open(t, url+"/")
	p.call("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true}, &struct{}{})
	for end := time.Now().Add(time.Minute); ; time.Sleep(100 * time.Millisecond) {
		if p.evaluate(`String(location.pathname === "/" && document.readyState === "complete" && document.fonts.status === "loaded" && !!document.querySelector(".floor.tile"))`) == "true" {
			return p
		}
		if time.Now().After(end) {
			t.Fatal("the front page: wanted it loaded, with the wall as its menu, within a minute")
		}
	}
}

// size sets the window's size in CSS pixels, and waits until the page has it.
func (p tab) size(t *testing.T, width, height int) {
	t.Helper()
	p.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": height, "deviceScaleFactor": 1, "mobile": false}, &struct{}{})
	want := fmt.Sprintf("%d by %d", width, height)
	for end := time.Now().Add(10 * time.Second); p.evaluate(`innerWidth + " by " + innerHeight`) != want; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("wanted the window %s pixels", want)
		}
	}
}

// state is which screen is lit and which holds the keyboard's focus, by their place on the wall,
// -1 for none.
type state struct{ Lit, Focus int }

func (p tab) state(t *testing.T) state {
	t.Helper()
	var s state
	if err := json.Unmarshal([]byte(p.evaluate(`JSON.stringify((cells => ({lit: cells.findIndex(c => c.classList.contains("on")), focus: cells.findIndex(c => c.contains(document.activeElement))}))([...document.querySelectorAll(".wall .cell")]))`)), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// screens is how many screens the wall has.
func (p tab) screens(t *testing.T) int {
	t.Helper()
	n, err := strconv.Atoi(p.evaluate(`String(document.querySelectorAll(".wall .row").length)`))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// point moves the pointer to x, y in the window.
func (p tab) point(x, y float64) {
	p.call("Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": x, "y": y}, &struct{}{})
}

// middle scrolls the window so a screen of the wall sits in its middle, at once, and gives that
// screen's centre.
func (p tab) middle(t *testing.T, screen int) (x, y float64) {
	t.Helper()
	var at [2]float64
	if err := json.Unmarshal([]byte(p.evaluate(fmt.Sprintf(`JSON.stringify((s => (s.scrollIntoView({block: "center"}), (r => [r.x + r.width / 2, r.y + r.height / 2])(s.getBoundingClientRect())))(document.querySelectorAll(".wall .screen")[%d]))`, screen))), &at); err != nil {
		t.Fatal(err)
	}
	return at[0], at[1]
}

// press presses a key and lets it go.
func (p tab) press(key string, code int) {
	for _, kind := range []string{"rawKeyDown", "keyUp"} {
		p.call("Input.dispatchKeyEvent", map[string]any{"type": kind, "key": key, "code": key, "windowsVirtualKeyCode": code}, &struct{}{})
	}
}

// facedWords faces each screen of the wall's last row in turn and puts each game's blurb in its
// words, the motion of each change run to its end. It gives every way the words then fail: their
// box reaching the line under the wall or the install lines, or their Play and "or press return"
// not shown.
const facedWords = `JSON.stringify((() => {
  const cells = [...document.querySelectorAll(".wall .cell")];
  const blurbs = [...new Set([...document.querySelectorAll(".att p.dim")].map((p) => p.textContent))];
  const lastTop = Math.max(...cells.map((c) => c.offsetTop));
  const hint = document.querySelector(".hint"), home = document.querySelector(".homecol");
  const fails = [];
  for (const cell of cells.filter((c) => c.offsetTop === lastTop)) {
    const name = cell.querySelector(".cap").firstElementChild.textContent;
    cell.querySelector(".row").focus({ preventScroll: true });
    const words = cell.querySelector(".att:not([hidden])");
    if (!cell.classList.contains("on") || !words) { fails.push(name + ": not faced, or its words not on it"); continue; }
    const blurb = words.querySelector("p.dim"), was = blurb.textContent;
    for (const b of blurbs) {
      blurb.textContent = b;
      document.getAnimations().forEach((a) => a.finish());
      const box = words.getBoundingClientRect(), line = hint.getBoundingClientRect().top, lines = home.getBoundingClientRect().top;
      if (box.bottom > Math.min(line, lines)) fails.push(name + " with the blurb " + JSON.stringify(b) + ": its words end at " + Math.round(box.bottom) + ", the line under the wall starts at " + Math.round(line) + " and the install lines at " + Math.round(lines));
      for (const shown of [words.querySelector("a.rev"), words.querySelector(".blink")]) {
        const r = shown.getBoundingClientRect(), s = getComputedStyle(shown);
        if (!r.width || s.visibility !== "visible" || s.opacity !== "1") fails.push(name + ": " + JSON.stringify(shown.textContent.trim()) + " not shown on its words");
      }
    }
    blurb.textContent = was;
  }
  return fails;
})())`

// The front page's wall, in a headless Chrome. Above phone width each game's words hang from its
// screen when it is faced, over the row below, so no row moves: under the last row the wall keeps
// room for them, and at every width a window may have, from a phone's to a wide desktop's, they
// have to end above the line under the wall with every game's blurb, the longest included, and
// show their Play and "or press return". The arrows walk the wall as tty1's floor does, and the
// keyboard's focus is always on the lit screen, whether the keys or the pointer faced it. The
// pointer on the words keeps the face, and on the part of the screen below that they leave in view
// faces that screen; a move where the pointer already was faces nothing, nor does its first move,
// as a browser sends them when the page moves under a still pointer. A tap plays the screen
// tapped at once. Down onto a short last row takes its last screen, as on tty1's floor. Asked for less motion, the faced screen is lit without growing. It skips itself
// where there is no Chrome; CI runs it by name and fails it if it skipped.
func TestTheWallInABrowser(t *testing.T) {
	p := wall(t)
	p.size(t, 1280, 800)
	p.point(p.middle(t, 3))
	if got := p.state(t).Lit; got != 0 {
		t.Errorf("after the pointer's first move since the page loaded, onto the fourth screen, wanted the first still lit, got %d", got)
	}

	t.Run("the faced words end above the line under the wall at every width", func(t *testing.T) {
		widths := []int{819, 820, 821}
		for w := 320; w <= 1920; w += 10 {
			widths = append(widths, w)
		}
		for _, w := range widths {
			p.size(t, w, 800)
			var fails []string
			if err := json.Unmarshal([]byte(p.evaluate(facedWords)), &fails); err != nil {
				t.Fatal(err)
			}
			for _, f := range fails {
				t.Errorf("%d px wide: %s", w, f)
			}
		}
	})

	t.Run("the screen with focus is the one lit", func(t *testing.T) {
		p.size(t, 1280, 800)
		// The first screen faced, and nothing focused.
		p.evaluate(`document.querySelector(".wall .row").focus(), document.activeElement.blur(), scrollTo(0, 0), ""`)
		// Two columns wide; Down walks the first column to the bottom row, where it stays put.
		n := p.screens(t)
		if n < 4 {
			t.Fatalf("wanted at least two rows of two screens to walk, got %d screens", n)
		}
		type step struct {
			key  string
			code int
			want int
		}
		steps := []step{{"ArrowRight", 39, 1}, {"ArrowUp", 38, 1}, {"ArrowDown", 40, 3}, {"ArrowLeft", 37, 2}}
		for i := 4; i < n; i += 2 {
			steps = append(steps, step{"ArrowDown", 40, i})
		}
		steps = append(steps, step{"ArrowDown", 40, (n - 1) / 2 * 2})
		for _, k := range steps {
			p.press(k.key, k.code)
			if got := p.state(t); got != (state{k.want, k.want}) {
				t.Fatalf("after %s, wanted screen %d lit and focused, got %+v", k.key, k.want, got)
			}
		}
		p.point(p.middle(t, 0))
		if got := p.state(t); got != (state{0, 0}) {
			t.Errorf("after the pointer moved onto the first screen, wanted it lit and the focus with it, got %+v", got)
		}
	})

	t.Run("the pointer faces a screen by the part the words leave in view", func(t *testing.T) {
		p.size(t, 1280, 800)
		p.evaluate(`document.activeElement.blur(), ""`)
		// The first screen faced, with the screen below it in view, and where its words end.
		var g struct{ X, First, Words, Top, Bottom float64 }
		if err := json.Unmarshal([]byte(p.evaluate(`JSON.stringify((cells => {
		  scrollTo(0, cells[0].getBoundingClientRect().top + scrollY - 40);
		  const a = cells[0].querySelector(".screen").getBoundingClientRect(), b = cells[2].querySelector(".screen").getBoundingClientRect();
		  return {x: b.x + b.width / 2, first: a.y + a.height / 2, top: b.top, bottom: b.bottom};
		})([...document.querySelectorAll(".wall .cell")]))`)), &g); err != nil {
			t.Fatal(err)
		}
		p.point(g.X-1, g.First)
		if err := json.Unmarshal([]byte(p.evaluate(`JSON.stringify({words: document.querySelector(".cell.on .att").getBoundingClientRect().bottom})`)), &g); err != nil {
			t.Fatal(err)
		}
		if g.Words-10 <= g.Top || g.Words >= g.Bottom-20 {
			t.Fatalf("wanted the first screen's words over the top of the screen below and part of it left in view, got the words to %g and that screen from %g to %g", g.Words, g.Top, g.Bottom)
		}
		p.point(g.X, g.Words-10)
		if got := p.state(t).Lit; got != 0 {
			t.Errorf("with the pointer on the first screen's words, over the screen below, wanted the first still lit, got %d", got)
		}
		p.point(g.X, (g.Words+g.Bottom)/2)
		if got := p.state(t).Lit; got != 2 {
			t.Errorf("with the pointer on the screen below, under the words, wanted it lit, got %d", got)
		}
		// The pointer rests on the first screen's words while the face moves on and they go. A move
		// at the same place is a browser's, not the player's: it faces nothing.
		p.point(g.X-1, g.First)
		p.point(g.X, g.Words-10)
		p.evaluate(`document.querySelectorAll(".wall .row")[1].focus({preventScroll: true}), ""`)
		if got := p.evaluate(fmt.Sprintf(`String([...document.querySelectorAll(".wall .row")].indexOf(document.elementFromPoint(%g, %g).closest(".row")))`, g.X, g.Words-10)); got != "2" {
			t.Fatalf("wanted the third screen under the pointer once the first one's words went, got screen %s", got)
		}
		p.point(g.X, g.Words-10)
		if got := p.state(t).Lit; got != 1 {
			t.Errorf("after a move where the pointer already was, onto the third screen, wanted the second still lit, got %d", got)
		}
	})

	t.Run("a tap plays the screen tapped at once, its finger slipping a little", func(t *testing.T) {
		p.size(t, 390, 844)
		p.call("Emulation.setTouchEmulationEnabled", map[string]any{"enabled": true, "maxTouchPoints": 1}, &struct{}{})
		defer p.call("Emulation.setTouchEmulationEnabled", map[string]any{"enabled": false}, &struct{}{})
		// The first screen faced, its words under it, pushing the third screen down. The click is
		// kept from leaving the page, and where it went is noted.
		p.evaluate(`document.querySelector(".wall .row").focus(), document.activeElement.blur(), addEventListener("click", (e) => { e.preventDefault(); window.went = e.target.closest("a")?.getAttribute("href") ?? "no link"; }, {capture: true, once: true}), ""`)
		x, y := p.middle(t, 2)
		for _, step := range []struct {
			kind string
			at   []map[string]float64
		}{
			{"touchStart", []map[string]float64{{"x": x, "y": y}}},
			{"touchMove", []map[string]float64{{"x": x + 2, "y": y + 2}}},
			{"touchMove", []map[string]float64{{"x": x + 4, "y": y + 4}}},
			{"touchEnd", []map[string]float64{}},
		} {
			p.call("Input.dispatchTouchEvent", map[string]any{"type": step.kind, "touchPoints": step.at}, &struct{}{})
		}
		want := p.evaluate(`document.querySelectorAll(".wall .row")[2].getAttribute("href")`)
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			got := p.evaluate(`String(window.went)`)
			if got == want {
				break
			}
			if got != "undefined" || time.Now().After(end) {
				t.Fatalf("a tap on the third screen at phone width: wanted it to follow %s, got %s", want, got)
			}
		}
	})

	t.Run("asked for less motion, the faced screen does not grow", func(t *testing.T) {
		p.size(t, 1280, 800)
		scale := `getComputedStyle(document.querySelector(".cell.on")).transform`
		if got := p.evaluate(scale); got == "none" {
			t.Fatalf("wanted the faced screen a little larger, to know the test can see it, got transform %s", got)
		}
		p.call("Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "prefers-reduced-motion", "value": "reduce"}}}, &struct{}{})
		defer p.call("Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{}}, &struct{}{})
		if got := p.evaluate(scale); got != "none" {
			t.Errorf("asked for less motion, wanted the faced screen its own size, got transform %s", got)
		}
		if got := p.evaluate(`String([...document.querySelectorAll(".moving")].every(m => getComputedStyle(m).display === "none"))`); got != "true" {
			t.Error("asked for less motion, wanted no recording shown")
		}
	})

	t.Run("down onto a short last row takes its last screen", func(t *testing.T) {
		// The page again; an even count loses its last game before floor.js reads it: a short last row.
		p.call("Page.enable", nil, &struct{}{})
		p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `window.short = true; document.addEventListener("readystatechange", () => { if (document.querySelectorAll(".wall .cell").length % 2 === 0) for (const s of [".wall .cell", ".faced .att"]) [...document.querySelectorAll(s)].pop().remove(); }, {once: true});`}, &struct{}{})
		p.call("Page.navigate", map[string]any{"url": p.evaluate(`location.href`)}, &struct{}{})
		for end := time.Now().Add(time.Minute); p.evaluate(`String(window.short === true && document.readyState === "complete" && !!document.querySelector(".floor.tile"))`) != "true"; time.Sleep(100 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("wanted the front page loaded again, with an odd number of screens, within a minute")
			}
		}
		p.size(t, 1280, 800)
		// Down from the last full row's second screen, which has nothing under it.
		n := p.screens(t)
		p.evaluate(fmt.Sprintf(`document.querySelectorAll(".wall .row")[%d].focus({preventScroll: true}), ""`, n-2))
		p.press("ArrowDown", 40)
		if got := p.state(t); got != (state{n - 1, n - 1}) {
			t.Errorf("%d screens two columns wide, after the down arrow from screen %d, wanted the last, screen %d, lit and focused, got %+v", n, n-2, n-1, got)
		}
	})

	if log := p.stop(); strings.Contains(log, "Uncaught") {
		t.Errorf("wanted no error from the page's script, got %s", log)
	}
}
