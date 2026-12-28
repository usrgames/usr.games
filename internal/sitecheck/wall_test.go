package sitecheck

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/usrgames/usr.games/internal/games"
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

// The word of the link a visitor came by, as hn in /?hn, goes from the front page to a game's page
// and to /account, by every way the wall opens one, with #play kept, and with the wall not whole. The
// game's page then counts its start with it. A query that is no such word changes no link, nor does
// none. The favourites stay the games' names. In a headless Chrome, with a stand-in for the relay; it
// skips itself where there is no Chrome, and CI runs it by name and fails it if it skipped.
func TestTheFrontPageCarriesTheWordOfALink(t *testing.T) {
	var az []string
	for _, g := range games.ByName(games.Rows(list(t))) {
		az = append(az, g.Name)
	}
	// The links of the page as it is served, and those that carry ?hn.
	plain, carried := []string{}, []string{}
	for _, m := range regexp.MustCompile(`<a [^>]*href="([^"]+)"`).FindAllStringSubmatch(read(t, "site", "index.html"), -1) {
		to, hash, _ := strings.Cut(m[1], "#")
		plain = append(plain, m[1])
		if to == "/account" || slices.Contains(az, strings.TrimPrefix(to, "/")) {
			to += "?hn"
		}
		if hash != "" {
			to += "#" + hash
		}
		carried = append(carried, to)
	}
	slices.Sort(plain)
	slices.Sort(carried)
	if n := strings.Count(strings.Join(carried, " "), "?hn"); n != 2*len(az)+1 {
		t.Fatalf("wanted a screen and a Play for each of %d games, and /account, to carry the word, got %d links", len(az), n)
	}

	p := wall(t)
	p.size(t, 1280, 800)
	url := p.evaluate(`location.origin`)
	a := asksOf(p)
	p.call("Page.enable", nil, &struct{}{})
	p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": keepWhatIsHanded}, &struct{}{})
	links := func() []string {
		return p.texts(t, `[...document.querySelectorAll("a")].map((a) => a.getAttribute("href").replace(location.origin, "")).sort()`)
	}
	for _, query := range []string{"", "?", "?a=b", "?hn=", "?hn&b", "?HN", "?hn2", "?abcdefghijklmnopq", "?%68n"} {
		p.goTo(t, url+"/plan")
		p.goTo(t, url+"/"+query)
		if got := links(); !slices.Equal(got, plain) {
			t.Errorf("/%s: wanted every link as it was, %q, got %q", query, plain, got)
		}
	}
	p.goTo(t, url+"/?hn")
	if got := links(); !slices.Equal(got, carried) {
		t.Errorf("/?hn: wanted the links %q, got %q", carried, got)
	}
	if p.goTo(t, url+"/?abcdefghijklmnop"); !strings.HasSuffix(p.texts(t, `[document.querySelector(".wall .row").href]`)[0], "?abcdefghijklmnop#play") {
		t.Error("/?abcdefghijklmnop: wanted a word of 16 letters carried")
	}

	click := func(x, y float64) {
		p.point(x-1, y)
		p.point(x, y)
		for _, kind := range []string{"mousePressed", "mouseReleased"} {
			p.call("Input.dispatchMouseEvent", map[string]any{"type": kind, "x": x, "y": y, "button": "left", "clickCount": 1}, &struct{}{})
		}
	}
	enter := func() {
		p.call("Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": "Enter", "code": "Enter", "windowsVirtualKeyCode": 13, "text": "\r"}, &struct{}{})
	}
	for _, c := range []struct {
		by    string
		game  int
		opens func()
	}{
		{"the mouse, on a screen", 3, func() { click(p.middle(t, 3)) }},
		{"the keyboard, on a screen", 2, func() { p.face(t, 2); enter() }},
		{"the keyboard, with nothing focused", 0, enter},
		{"its Play", 0, func() {
			var at [2]float64
			if err := json.Unmarshal([]byte(p.evaluate(`JSON.stringify((b => (b.scrollIntoView({block: "center"}), (r => [r.x + r.width / 2, r.y + r.height / 2])(b.getBoundingClientRect())))(document.querySelector(".wall .cell.on .att .rev")))`)), &at); err != nil {
				t.Fatal(err)
			}
			click(at[0], at[1])
		}},
	} {
		t.Run("a game opened by "+c.by, func(t *testing.T) {
			p.goTo(t, url+"/plan")
			p.goTo(t, url+"/?hn")
			a.asks(t, p, 0)
			c.opens()
			at := "/" + az[c.game]
			if !p.until(`location.pathname === "` + at + `" && document.readyState === "complete"`) {
				t.Fatalf("wanted %s opened, got %s", at, p.evaluate(`location.href`))
			}
			if got := p.evaluate(`location.search`); got != "?hn" {
				t.Errorf("wanted %s?hn opened, got %s", at, p.evaluate(`location.href`))
			}
			if got, want := a.asks(t, p, 2), []string{"GET /v2/board" + at, counted(az[c.game], "start", "hn")}; !slices.Equal(got, want) {
				t.Errorf("wanted the game started there, and the arcade asked %q, got %q", want, got)
			}
		})
	}

	t.Run("the favourites are the games' names", func(t *testing.T) {
		p.goTo(t, url+"/?hn")
		p.face(t, 4)
		p.press("f", 70)
		if got, want := p.evaluate(`localStorage.getItem("favourites")`), `["`+az[4]+`"]`; got != want {
			t.Errorf("wanted %s kept, got %s", want, got)
		}
		p.again(t)
		if got, want := p.order(t), first(az, az[4]); !slices.Equal(got, want) {
			t.Errorf("at the next visit, wanted it first, %q, got %q", want, got)
		}
		if got := links(); !slices.Equal(got, carried) {
			t.Errorf("at the next visit, wanted the links %q, got %q", carried, got)
		}
	})

	t.Run("the wall is not whole", func(t *testing.T) {
		p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `document.addEventListener("readystatechange", () => document.querySelector(".faced")?.replaceChildren(), {once: true});`}, &struct{}{})
		p.goTo(t, url+"/?hn")
		if got := p.evaluate(`String(document.querySelectorAll(".att").length) + " " + !!document.querySelector(".floor.tile")`); got != "0 false" {
			t.Fatalf("wanted no words, and so no menu, got %s", got)
		}
		if got, want := p.texts(t, `[...document.querySelectorAll('.wall a, a[href*="/account"]')].map((a) => a.search)`), slices.Repeat([]string{"?hn"}, len(az)+1); !slices.Equal(got, want) {
			t.Errorf("wanted the word on every screen and on /account, %q, got %q", want, got)
		}
	})

	if log := p.stop(); strings.Contains(log, "Uncaught") {
		t.Errorf("wanted no error from the page's script, got %s", log)
	}
}

// again loads the front page again, and waits, as wall does, until floor.js has made the wall the
// menu.
func (p tab) again(t *testing.T) {
	t.Helper()
	p.evaluate(`window.stale = true, ""`)
	p.call("Page.navigate", map[string]any{"url": p.evaluate(`location.href`)}, &struct{}{})
	for end := time.Now().Add(time.Minute); p.evaluate(`String(window.stale === undefined && document.readyState === "complete" && document.fonts.status === "loaded" && !!document.querySelector(".floor.tile"))`) != "true"; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("wanted the front page loaded again, with the wall as its menu, within a minute")
		}
	}
}

// texts evaluates an expression that gives a list of strings.
func (p tab) texts(t *testing.T, expression string) []string {
	t.Helper()
	var got []string
	if err := json.Unmarshal([]byte(p.evaluate(`JSON.stringify(`+expression+`)`)), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// order is the games of the wall's screens, in the page's order.
func (p tab) order(t *testing.T) []string {
	t.Helper()
	return p.texts(t, `[...document.querySelectorAll(".wall .row")].map((r) => r.pathname.slice(1))`)
}

// face walks the wall with the arrows until screen k is faced, and fails unless it holds the focus.
func (p tab) face(t *testing.T, k int) {
	t.Helper()
	for i := 0; i < 64 && p.state(t) != (state{k, k}); i++ {
		if lit := p.state(t).Lit; lit < k {
			p.press("ArrowRight", 39)
		} else {
			p.press("ArrowLeft", 37)
			if lit == k {
				p.press("ArrowRight", 39)
			}
		}
	}
	if got := p.state(t); got != (state{k, k}) {
		t.Fatalf("wanted screen %d faced and focused, got %+v", k, got)
	}
}

// walked walks the whole wall with the right arrow from its first screen, failing where the lit
// screen does not hold the focus, and gives the game of each screen lit on the way and of the words
// shown on it.
func (p tab) walked(t *testing.T) (lit, words []string) {
	t.Helper()
	p.evaluate(`document.activeElement.blur(), scrollTo(0, 0), ""`)
	for k, n := 0, p.screens(t); k < n; k++ {
		if k > 0 {
			p.press("ArrowRight", 39)
		}
		if got := p.state(t); got.Lit != k || (k > 0 && got.Focus != k) {
			t.Fatalf("walking the wall, wanted screen %d lit and focused, got %+v", k, got)
		}
		at := p.texts(t, `(c => [c.querySelector(".row").pathname.slice(1), c.querySelector(".att:not([hidden]) .name").alt.replace("(6)", "")])(document.querySelector(".wall .cell.on"))`)
		lit, words = append(lit, at[0]), append(words, at[1])
	}
	return lit, words
}

// marks gives each screen's button, in the page's order: its accessible name, or what is wrong
// with it as a button, and whether a * follows the game's name.
func (p tab) marks(t *testing.T) []string {
	t.Helper()
	return p.texts(t, `[...document.querySelectorAll(".wall .cell")].map((c) => {
	  const b = c.querySelector("button.mark"), after = getComputedStyle(c.querySelector(".cap > span"), "::after").content;
	  if (!b) return "no button";
	  const s = getComputedStyle(b);
	  if (b.type !== "button" || b.textContent !== "*" || b.tabIndex !== 0 || b.disabled) return "not a button whose face is *, in reach of the keys";
	  if (!b.offsetWidth || b.offsetWidth !== b.offsetHeight || ["Top", "Bottom"].some((y) => ["Left", "Right"].some((x) => s["border" + y + x + "Radius"] !== "0px"))) return "not square, with square corners";
	  return b.getAttribute("aria-label") + (after.includes("*") ? ", with a * after its name" : "");
	})`)
}

// marked says what marks wants of each game of order, given the games marked.
func marked(order []string, fav ...string) []string {
	var want []string
	for _, n := range order {
		if slices.Contains(fav, n) {
			want = append(want, "Unmark "+n+" as a favourite, with a * after its name")
		} else {
			want = append(want, "Mark "+n+" as a favourite")
		}
	}
	return want
}

// first is order with the games of fav first, each part in its own order.
func first(order []string, fav ...string) []string {
	var a, b []string
	for _, n := range order {
		if slices.Contains(fav, n) {
			a = append(a, n)
		} else {
			b = append(b, n)
		}
	}
	return append(a, b...)
}

// A player's favourites on the wall, in a headless Chrome. Each screen has a square button whose
// face is *, named for what it does to its game, and F does the same for the screen faced; marked,
// a * follows the game's name. Marked games come first at the next visit, each part A to Z, and
// the keys, the face and the words follow that order; nothing moves while choosing. The browser
// keeps the names alone, under one key that goes with the last mark, and no request carries
// anything of them: each is a plain GET of a file of the site, with no query and no cookie. A value
// the script did not write counts for nothing, and storage that cannot be read or written leaves
// the wall working. It skips itself where there is no Chrome; CI runs it by name and fails it if it
// skipped.
func TestFavouritesOnTheWallInABrowser(t *testing.T) {
	var az []string
	for _, g := range games.ByName(games.Rows(list(t))) {
		az = append(az, g.Name)
	}
	if len(az) < 6 {
		t.Fatalf("wanted at least six games to mark and order, got %d", len(az))
	}
	p := wall(t)
	p.size(t, 1280, 800)
	p.call("Network.enable", map[string]any{}, &struct{}{})
	p.call("Page.enable", map[string]any{}, &struct{}{})
	kept := func() string { return p.evaluate(`String(localStorage.getItem("favourites"))`) }
	listed := func(names ...string) string {
		b, err := json.Marshal(names)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	t.Run("a mark by the button or by F holds at the next visit, and moves nothing until then", func(t *testing.T) {
		if got, want := p.marks(t), marked(az); !slices.Equal(got, want) {
			t.Fatalf("as the page comes, wanted each screen's button %q, got %q", want, got)
		}
		if got := kept(); got != "null" {
			t.Fatalf("as the page comes, wanted nothing kept, got %s", got)
		}
		// The second game's button, clicked where it is drawn. The first screen is faced, and its
		// words hang over the row below, so a button there is under them.
		var at [2]float64
		if err := json.Unmarshal([]byte(p.evaluate(`JSON.stringify((b => (b.scrollIntoView({block: "center"}), (r => [r.x + r.width / 2, r.y + r.height / 2])(b.getBoundingClientRect())))(document.querySelectorAll(".wall .mark")[1]))`)), &at); err != nil {
			t.Fatal(err)
		}
		p.point(at[0], at[1])
		for _, kind := range []string{"mousePressed", "mouseReleased"} {
			p.call("Input.dispatchMouseEvent", map[string]any{"type": kind, "x": at[0], "y": at[1], "button": "left", "clickCount": 1}, &struct{}{})
		}
		// The fifth, faced, by F.
		p.face(t, 4)
		p.press("f", 70)
		if got, want := p.marks(t), marked(az, az[1], az[4]); !slices.Equal(got, want) {
			t.Errorf("after a click on the second screen's button and F on the fifth, wanted the buttons %q, got %q", want, got)
		}
		if got := p.order(t); !slices.Equal(got, az) {
			t.Errorf("while choosing, wanted the wall still A to Z, got %q", got)
		}
		if got := p.state(t); got != (state{4, 4}) {
			t.Errorf("after F, wanted the fifth screen still faced and focused, got %+v", got)
		}
		if got, want := kept(), listed(az[1], az[4]); got != want {
			t.Errorf("wanted the two names kept, %s, got %s", want, got)
		}
		p.again(t)
		want := first(az, az[1], az[4])
		if got := p.order(t); !slices.Equal(got, want) {
			t.Errorf("at the next visit, wanted the two marked first, %q, got %q", want, got)
		}
		if got := p.marks(t); !slices.Equal(got, marked(want, az[1], az[4])) {
			t.Errorf("at the next visit, wanted the buttons %q, got %q", marked(want, az[1], az[4]), got)
		}
		lit, words := p.walked(t)
		if !slices.Equal(lit, want) || !slices.Equal(words, want) {
			t.Errorf("walking the wall with the keys, wanted %q lit and their words, got %q lit and the words of %q", want, lit, words)
		}
	})

	t.Run("unmarking every favourite empties what the browser keeps", func(t *testing.T) {
		// The first screen's button, reached from its screen by Tab and pressed with Space.
		p.face(t, 1)
		p.face(t, 0)
		p.press("Tab", 9)
		if got := p.evaluate(`String(document.activeElement === document.querySelector(".wall .cell .mark"))`); got != "true" {
			t.Fatal("wanted Tab to take the keys from the first screen to its button")
		}
		p.press(" ", 32)
		p.face(t, 1)
		p.press("f", 70)
		if got := p.marks(t); !slices.Equal(got, marked(first(az, az[1], az[4]))) {
			t.Errorf("after both were unmarked, wanted the buttons %q, got %q", marked(first(az, az[1], az[4])), got)
		}
		if got := p.evaluate(`String(localStorage.getItem("favourites") === null && localStorage.length === 0)`); got != "true" {
			t.Errorf("after both were unmarked, wanted nothing kept in the browser, got %s", kept())
		}
		p.again(t)
		if got := p.order(t); !slices.Equal(got, az) {
			t.Errorf("at the next visit, wanted the wall A to Z, got %q", got)
		}
	})

	t.Run("no request carries anything of the favourites", func(t *testing.T) {
		origin := p.evaluate(`location.origin`)
		pages := 0
		for _, raw := range p.sent() {
			var e struct {
				Method string
				Params struct {
					Request struct {
						URL, Method string
						HasPostData bool
					}
					Headers           map[string]string
					AssociatedCookies []json.RawMessage
				}
			}
			if err := json.Unmarshal([]byte(raw), &e); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(strings.ToLower(raw), "favourite") {
				t.Errorf("wanted no request to name the favourites' key, got %s", raw)
			}
			if e.Method == "Network.requestWillBeSentExtraInfo" {
				for name := range e.Params.Headers {
					if strings.EqualFold(name, "cookie") || len(e.Params.AssociatedCookies) > 0 {
						t.Errorf("wanted no request to carry a cookie, got %s", raw)
					}
				}
				continue
			}
			r := e.Params.Request
			u, err := url.Parse(r.URL)
			if err != nil {
				t.Fatal(err)
			}
			if r.Method != "GET" || r.HasPostData || u.Scheme+"://"+u.Host != origin || u.RawQuery != "" || u.ForceQuery {
				t.Errorf("wanted every request a plain GET of this site, with no query and no body, got %s %s", r.Method, r.URL)
			} else if _, err := os.Stat(filepath.Join(site, file(u.Path))); err != nil {
				t.Errorf("wanted every request to ask for a file of the site, got %s", r.URL)
			}
			if u.Path == "/" {
				pages++
			}
		}
		if pages < 2 {
			t.Errorf("wanted the requests of the two visits above seen, got %d of the front page", pages)
		}
		var jar struct{ Cookies []json.RawMessage }
		p.call("Network.getCookies", map[string]any{}, &jar)
		if len(jar.Cookies) > 0 || p.evaluate(`document.cookie`) != "" {
			t.Errorf("wanted no cookie, got %s", jar.Cookies)
		}
	})

	t.Run("a value the script did not write counts for nothing", func(t *testing.T) {
		for _, c := range []struct {
			what, value string
			fav         []string
		}{
			{"not a list", `{"` + az[3] + `": true}`, nil},
			{"a name alone", `"` + az[3] + `"`, nil},
			{"not JSON", az[3], nil},
			{"a list of other things", `[7, null, {"name": "` + az[3] + `"}, ["` + az[3] + `"]]`, nil},
			{"too long to be the wall's names", listed(az[3], strings.Repeat("x", 1<<16)), nil},
			{"names the wall lacks, and one twice", listed("nosuchgame", az[5], az[3], az[5], strings.ToUpper(az[1]), " "+az[1]), []string{az[3], az[5]}},
		} {
			b, err := json.Marshal(c.value)
			if err != nil {
				t.Fatal(err)
			}
			p.evaluate(`localStorage.setItem("favourites", ` + string(b) + `), ""`)
			p.again(t)
			want := first(az, c.fav...)
			if got := p.order(t); !slices.Equal(got, want) {
				t.Errorf("%s kept: wanted the wall %q, got %q", c.what, want, got)
			}
			if got := p.marks(t); !slices.Equal(got, marked(want, c.fav...)) {
				t.Errorf("%s kept: wanted the buttons %q, got %q", c.what, marked(want, c.fav...), got)
			}
			p.face(t, 1)
		}
		// The next mark writes over what the script did not write: the last value's first game is
		// unmarked.
		p.face(t, 0)
		p.press("f", 70)
		if got, want := kept(), listed(az[5]); got != want {
			t.Errorf("after F unmarked %s, wanted only %s kept, got %s", az[3], want, got)
		}
		p.evaluate(`localStorage.clear(), ""`)
	})

	t.Run("storage that cannot be read or written leaves the wall working", func(t *testing.T) {
		for _, c := range []struct{ what, script, want string }{
			{"cannot be read", `Object.defineProperty(window, "localStorage", {configurable: true, get() { throw new DOMException("denied", "SecurityError"); }});`, "no button"},
			{"cannot be written", `Storage.prototype.setItem = Storage.prototype.removeItem = function () { throw new DOMException("full", "QuotaExceededError"); };`, "Unmark " + az[0] + " as a favourite, with a * after its name"},
		} {
			var added struct{ Identifier string }
			p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": c.script}, &added)
			p.again(t)
			p.face(t, 1)
			p.face(t, 0)
			p.press("f", 70)
			if got := p.marks(t)[0]; got != c.want {
				t.Errorf("storage that %s: after F, wanted the first screen's button %q, got %q", c.what, c.want, got)
			}
			if got := p.order(t); !slices.Equal(got, az) {
				t.Errorf("storage that %s: wanted the wall A to Z, got %q", c.what, got)
			}
			p.face(t, 2)
			p.call("Page.removeScriptToEvaluateOnNewDocument", map[string]any{"identifier": added.Identifier}, &struct{}{})
		}
		if got := kept(); got != "null" {
			t.Errorf("wanted nothing kept by storage that cannot be written, got %s", got)
		}
	})

	if log := p.stop(); strings.Contains(log, "Uncaught") {
		t.Errorf("wanted no error from the page's script, got %s", log)
	}
}
