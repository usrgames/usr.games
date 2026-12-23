package sitecheck

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/usrgames/usr.games/internal/games"
)

// The player a game's page plays with: glonk.js, from one tag of glonk, which draws the game itself.
var playerFiles = []string{"glonk.js"}

// player returns the folder of the one version of glonk's player the site keeps, and its version.
func player(t *testing.T) (string, string) {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(site, "play", "glonk", "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("wanted one version of glonk's player in site/play/glonk (scripts/player.sh keeps it), got %d", len(found))
	}
	return found[0], filepath.Base(found[0])
}

func TestThePlayerIsGlonksAlone(t *testing.T) {
	dir, _ := player(t)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if !slices.Equal(got, playerFiles) {
		t.Errorf("wanted %v in %s, got %v", playerFiles, dir, got)
	}
}

// scripts/player.sh downloads the player from glonk's tag on GitHub. It is tried here on a
// folder laid out as GitHub's addresses for a tag's files are.
func TestThePlayerScript(t *testing.T) {
	tree := t.TempDir()
	write(t, filepath.Join(tree, "v0.17.0", "web", "glonk.js"), []byte("glonk.js"), 0o644)
	newRoot := func(t *testing.T) string {
		root := t.TempDir()
		write(t, filepath.Join(root, "scripts", "player.sh"), readFile(t, filepath.Join("..", "..", "scripts", "player.sh")), 0o755)
		write(t, filepath.Join(root, "games.lock.json"), []byte("{}\n"), 0o644)
		write(t, filepath.Join(root, "site", "play", "glonk", "v0.16.0", "glonk.js"), []byte("an older glonk.js"), 0o644)
		return root
	}
	run := func(t *testing.T, root string, args ...string) (int, string) {
		cmd := exec.Command("sh", append([]string{filepath.Join(root, "scripts", "player.sh")}, args...)...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir(), "PLAYER_SOURCE=file://" + tree}
		out, err := cmd.CombinedOutput()
		if exit, ok := err.(*exec.ExitError); ok {
			return exit.ExitCode(), string(out)
		} else if err != nil {
			t.Fatal(err)
		}
		return 0, string(out)
	}

	t.Run("it keeps the tag's player in place of the one before", func(t *testing.T) {
		root := newRoot(t)
		if status, out := run(t, root, "v0.17.0"); status != 0 {
			t.Fatalf("wanted it kept, got %d: %s", status, out)
		}
		dir := filepath.Join(root, "site", "play", "glonk", "v0.17.0")
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
			t.Errorf("wanted glonk.js alone in %s, got %v %v", dir, entries, err)
		}
		if got := string(readFile(t, filepath.Join(dir, "glonk.js"))); got != "glonk.js" {
			t.Errorf("wanted the tag's glonk.js, got %q", got)
		}
		if _, err := os.Stat(filepath.Join(root, "site", "play", "glonk", "v0.16.0")); !os.IsNotExist(err) {
			t.Errorf("wanted the older player gone, got %v", err)
		}
	})

	for _, c := range []struct{ what, version, says string }{
		{"a tag that is not there", "v0.9.9", "could not be downloaded"},
		{"a version that is not one", "main", "is not a version"},
	} {
		t.Run(c.what, func(t *testing.T) {
			root := newRoot(t)
			if status, out := run(t, root, c.version); status != 1 || !strings.Contains(out, c.says) {
				t.Errorf("wanted status 1 and to be told %q, got %d: %s", c.says, status, out)
			}
			if got := string(readFile(t, filepath.Join(root, "site", "play", "glonk", "v0.16.0", "glonk.js"))); got != "an older glonk.js" {
				t.Error("wanted the player left as it was")
			}
		})
	}
}

// served serves site/ as Cloudflare does: a page at its name without .html, and every answer with
// the headers of each rule of _headers its address matches, in the file's order, each rule taking
// off the headers it names with "! " before it sets its own. It returns the server's address, and
// the headers it last sent for an address.
func served(t *testing.T) (string, func(at string) http.Header) {
	t.Helper()
	type block struct {
		pattern string
		off     []string
		set     [][2]string
	}
	var blocks []block
	for _, line := range strings.Split(read(t, "site", "_headers"), "\n") {
		text := strings.TrimSpace(line)
		name, value, ok := strings.Cut(text, ": ")
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case !strings.HasPrefix(line, " "):
			blocks = append(blocks, block{pattern: line})
		case len(blocks) == 0:
			t.Fatalf("_headers: wanted an address before %q", line)
		case strings.HasPrefix(text, "! "):
			blocks[len(blocks)-1].off = append(blocks[len(blocks)-1].off, strings.TrimPrefix(text, "! "))
		case ok:
			blocks[len(blocks)-1].set = append(blocks[len(blocks)-1].set, [2]string{name, value})
		default:
			t.Fatalf("_headers: wanted \"Name: value\", got %q", line)
		}
	}
	var mu sync.Mutex
	sent := map[string]http.Header{}
	files := http.FileServer(http.Dir(site))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, b := range blocks {
			prefix, splat := strings.CutSuffix(b.pattern, "*")
			if !(splat && strings.HasPrefix(r.URL.Path, prefix) || r.URL.Path == b.pattern) {
				continue
			}
			for _, name := range b.off {
				w.Header().Del(name)
			}
			for _, h := range b.set {
				w.Header().Add(h[0], h[1])
			}
		}
		mu.Lock()
		sent[r.URL.Path] = w.Header().Clone()
		mu.Unlock()
		if r.URL.Path != "/" && path.Ext(r.URL.Path) == "" {
			r.URL.Path += ".html"
		}
		files.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server.URL, func(at string) http.Header {
		mu.Lock()
		defer mu.Unlock()
		return sent[at]
	}
}

// chrome returns a Chrome or Chromium of this machine, "" where it has none.
func chrome() string {
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// A page open in a headless Chrome: call sends the page one command of Chrome's DevTools protocol
// and reads its result, stop ends Chrome and returns all it logged, sent returns every request
// Chrome said it sent, once the page's Network domain is enabled, as the events' JSON, and stand
// puts a stand-in in place of the relay (below).
type tab struct {
	call  func(method string, params map[string]any, result any)
	stop  func() string
	sent  func() []string
	stand func(stub func(asked) answered)
}

// asked is a request a page made of the relay, as Chrome held it for a stand-in.
type asked struct {
	Method, URL, Body string
	Headers           map[string]string
}

// answered is a stand-in's answer: a status, 0 for none, as if the relay could not be reached, and
// the headers and the body.
type answered struct {
	Status  int
	Headers map[string]string
	Body    string
}

// open opens url in a headless Chrome 1000 pixels wide, and returns once its page has loaded. It
// skips the test where there is no Chrome.
func open(t *testing.T, url string) tab {
	t.Helper()
	bin := chrome()
	if bin == "" {
		t.Skip("no Chrome here to play a page in")
	}
	// Chrome is asked over the pipe --remote-debugging-pipe opens: it reads at 3 and writes at 4.
	in, ask, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	answers, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	// No GPU on CI's machines: SwiftShader draws WebGL2 there in software. Headless Chrome on Linux
	// reports no pointer, so it is told it has a mouse, as the desktop play.js offers Play on. No
	// name resolves but this machine's, so a page can reach no other, the studio's relay least of
	// all: a test that wants it puts a stand-in in its place.
	cmd := exec.CommandContext(ctx, bin, "--headless", "--user-data-dir="+t.TempDir(), "--no-first-run",
		"--disable-background-networking", "--disable-component-update", "--enable-unsafe-swiftshader",
		"--blink-settings=primaryPointerType=4,availablePointerTypes=4", "--window-size=1000,900",
		"--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1",
		"--enable-logging=stderr", "--remote-debugging-pipe")
	var log bytes.Buffer
	cmd.Stderr, cmd.ExtraFiles = &log, []*os.File{in, out}
	// Chrome and the helpers it starts are a process group of their own, killed together, and Wait
	// stops waiting for the log 5 seconds after, should anything still hold it open.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	in.Close()
	out.Close()
	// Chrome is killed, so Wait's error says nothing; once it returns, its log is whole.
	stop := sync.OnceValue(func() string {
		ask.Close()
		cancel()
		_ = cmd.Wait()
		answers.Close()
		return log.String()
	})
	t.Cleanup(func() { stop() })

	// write sends one command, to the page's session or to Chrome's.
	write := func(id int, session, method string, params map[string]any) error {
		msg, err := json.Marshal(struct {
			ID      int            `json:"id"`
			Session string         `json:"sessionId,omitempty"`
			Method  string         `json:"method"`
			Params  map[string]any `json:"params,omitempty"`
		}{id, session, method, params})
		if err == nil {
			_, err = ask.Write(append(msg, 0))
		}
		return err
	}
	// A request held for the relay's stand-in is answered as soon as it is read, with a command whose
	// own answer is passed over: its id is out of the range of the commands awaited.
	var stub func(asked) answered
	held := 1 << 30
	reply := func(session string, params json.RawMessage) error {
		var p struct {
			RequestID string `json:"requestId"`
			Request   struct {
				Method, URL, PostData string
				Headers               map[string]string
			}
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return err
		}
		a := stub(asked{p.Request.Method, p.Request.URL, p.Request.PostData, p.Request.Headers})
		held++
		if a.Status == 0 {
			return write(held, session, "Fetch.failRequest", map[string]any{"requestId": p.RequestID, "errorReason": "ConnectionRefused"})
		}
		var headers []map[string]string
		for name, value := range a.Headers {
			headers = append(headers, map[string]string{"name": name, "value": value})
		}
		return write(held, session, "Fetch.fulfillRequest", map[string]any{"requestId": p.RequestID, "responseCode": a.Status, "responseHeaders": headers, "body": base64.StdEncoding.EncodeToString([]byte(a.Body))})
	}

	// send sends one command, to the page's session or to Chrome's, and reads its result, passing
	// over the events between but those of a request sent, which it keeps, and answering those of a
	// request held for the relay's stand-in.
	read, id := bufio.NewReader(answers), 0
	var sent []string
	send := func(session, method string, params map[string]any, result any) {
		t.Helper()
		id++
		err := write(id, session, method, params)
		for err == nil {
			var b []byte
			if b, err = read.ReadBytes(0); err != nil {
				break
			}
			var m struct {
				ID        int
				Method    string
				SessionID string
				Params    json.RawMessage
				Result    json.RawMessage
				Error     *struct{ Message string }
			}
			if err = json.Unmarshal(b[:len(b)-1], &m); err == nil && strings.HasPrefix(m.Method, "Network.requestWillBeSent") {
				sent = append(sent, string(b[:len(b)-1]))
			}
			if err == nil && m.Method == "Fetch.requestPaused" && stub != nil {
				err = reply(m.SessionID, m.Params)
			}
			if err != nil || m.ID != id {
				continue
			}
			if m.Error != nil {
				err = errors.New(m.Error.Message)
			} else if err = json.Unmarshal(m.Result, result); err == nil {
				return
			}
		}
		t.Fatalf("Chrome, %s: %v\n%s", method, err, stop())
	}
	var target struct{ TargetID string }
	send("", "Target.createTarget", map[string]any{"url": url}, &target)
	var attached struct{ SessionID string }
	send("", "Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, &attached)
	p := tab{
		call: func(method string, params map[string]any, result any) {
			t.Helper()
			send(attached.SessionID, method, params, result)
		},
		stop: stop,
		sent: func() []string { return slices.Clone(sent) },
	}
	// stand holds every request to the relay before it is sent, and answers it with what the
	// stand-in says, never the network. Any other address does not resolve.
	p.stand = func(s func(asked) answered) {
		stub = s
		p.call("Fetch.enable", map[string]any{"patterns": []map[string]any{{"urlPattern": "https://relay.usr.games/*", "requestStage": "Request"}}}, &struct{}{})
	}
	// Chrome answers before url's page has replaced the blank one the tab opens on, and a script
	// awaited in that one is cut off when it goes ("Execution context was destroyed"). So the page is
	// waited for, by asking only what it answers at once, never a promise.
	for end := time.Now().Add(time.Minute); p.evaluate(fmt.Sprintf(`String(location.origin === new URL(%q).origin && document.readyState === "complete")`, url)) != "true"; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s: wanted it loaded within a minute", url)
		}
	}
	return p
}

// evaluate runs a script's expression in the page and returns its value, a string, once it is
// one: a promise is waited for.
func (p tab) evaluate(expression string) string {
	var got struct{ Result struct{ Value string } }
	p.call("Runtime.evaluate", map[string]any{"expression": expression, "returnByValue": true, "awaitPromise": true}, &got)
	return got.Result.Value
}

// open hands back a page only once it has loaded. Here the page answers late and then loads slowly,
// and is asked at once, with a promise: a blank page would answer for it, or be cut off as it
// arrives, and a page still loading would say so.
func TestOpenWaitsUntilThePageHasLoaded(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(500 * time.Millisecond)
		fmt.Fprint(w, "<!doctype html><title>loaded</title><p>half")
		w.(http.Flusher).Flush()
		time.Sleep(500 * time.Millisecond)
		fmt.Fprint(w, " and the rest</p>")
	}))
	t.Cleanup(server.Close)
	p := open(t, server.URL+"/")
	if got := p.evaluate(`new Promise(r => setTimeout(r)).then(() => document.readyState + " " + document.title)`); got != "complete loaded" {
		t.Errorf("wanted the page loaded, %q, got %q", "complete loaded", got)
	}
}

// wide returns the address of the page the tests below open: the first row, A to Z, that plays in
// its page at 160 columns by 53 rows, the size whose box and column they measure.
func wide(t *testing.T) string {
	t.Helper()
	return playsAt(t, 160, 53)
}

// playsAt returns the address of the first row, A to Z, that plays in its page at cols by rows. It is
// read from games.json, so a row that leaves takes no test with it.
func playsAt(t *testing.T, cols, rows int) string {
	t.Helper()
	for _, g := range games.ByName(games.Rows(list(t))) {
		if g.PlaySize() == [2]int{cols, rows} && plays(read(t, "site", g.Name+".html")) {
			return "/" + g.Name
		}
	}
	t.Fatalf("wanted a row of games.json that plays in its page at %d columns by %d rows", cols, rows)
	return ""
}

// A page that plays runs its game under the policy _headers gives it, which refuses any style
// written into the page: glonk's player draws on its own canvas and writes none. One play page,
// opened at #play in a headless Chrome 1000 pixels wide, has to be served with its policy, be
// playing, its game's box exactly the canvas of 160 columns of 5 pixels by 53 rows of 10, and
// Chrome must log no refusal of the policy. It skips itself where there is no Chrome; CI runs it
// by name and fails it if it skipped.
func TestAPageThatPlaysBreaksNoPolicy(t *testing.T) {
	url, sent := served(t)
	at := wide(t)
	p := open(t, url+at+"#play")

	// The page as it stands, read until its game is drawing or a minute has passed. play.js marks
	// the page playing before glonk.js starts the game, which then adds its canvas.
	var dom string
	for end := time.Now().Add(time.Minute); time.Now().Before(end) && !strings.Contains(dom, "<canvas"); time.Sleep(100 * time.Millisecond) {
		dom = p.evaluate("document.documentElement.outerHTML")
	}
	time.Sleep(time.Second) // a refusal while it draws is logged too
	box := p.evaluate(`(b => b.width + " by " + b.height)(document.querySelector(".game")?.getBoundingClientRect() ?? {})`)
	// What play.js asks before it offers Play, and what it says instead.
	gate := p.evaluate(`JSON.stringify({webgl2: !!document.createElement("canvas").getContext("webgl2"), finePointer: matchMedia("(any-pointer: fine)").matches, column: document.querySelector(".page").getBoundingClientRect().width, offer: document.querySelector(".offer")?.textContent})`)
	log := p.stop()

	// Without its policy the page would break none, so it has to have been served with it.
	if got, want := sent(at).Values("Content-Security-Policy"), rule(t, at)["Content-Security-Policy"]; len(got) != 1 || got[0] != want {
		t.Errorf("%s: wanted it served with its policy alone, %q, got %q", at, want, got)
	}
	_, main, _ := strings.Cut(dom, "<main")
	main = main[:min(len(main), 600)]
	if !strings.Contains(dom, `class="page playing"`) || !strings.Contains(dom, "<canvas") {
		t.Errorf("%s#play: wanted the game playing on its canvas, got %s and <main%s", at, gate, main)
	} else if box != "800 by 530" {
		t.Errorf("%s#play: wanted the game's box 800 by 530 pixels, its canvas alone, got %s", at, box)
	}
	for _, line := range strings.Split(log, "\n") {
		if strings.Contains(line, "Content Security Policy") {
			t.Errorf("%s#play: wanted nothing refused by the policy, got %s", at, line)
		}
	}
}

// A game comes in above its page's text, where a browser that keeps the text in its place would
// scroll it off the top. So one play page is reached at #play from the front page, at three heights of
// window: one of a laptop, whose window then starts at the game; one that shows the page's foot below
// its text as well; and one too tall to scroll that far. The game has to be in the window whole each
// time. Then its Play is pressed with the page scrolled past the game's top, and neither Play nor Stop
// may move the page. Last, it is reached at #play with the page at its top as the game comes in, as
// where the browser has yet to scroll, and the game has to be in the window whole.
func TestAGameStartsInTheWindow(t *testing.T) {
	url, _ := served(t)
	at := wide(t)
	p := open(t, url+at)
	window := func(height int) {
		p.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1400, "height": height, "deviceScaleFactor": 1, "mobile": false}, &struct{}{})
	}
	// Frames that have been drawn since, by when the browser has moved what it would.
	const still = `new Promise(r => setTimeout(r, 300)).then(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))))`
	inside := func(how string, height int) {
		t.Helper()
		if !p.until(`document.querySelector(".game canvas")`) {
			t.Fatalf("%s: wanted the game started within 30 seconds, got %s", how, p.evaluate(`location.href + " " + document.querySelector(".offer")?.textContent`))
		}
		if got := p.evaluate(still + `.then(() => { const r = document.querySelector(".game").getBoundingClientRect(), top = Math.round(r.top), foot = Math.round(r.bottom); return top >= 0 && foot <= innerHeight ? "" : top + " to " + foot; })`); got != "" {
			t.Errorf("%s in a window %d pixels high: wanted the game in it, whole, got it from %s", how, height, got)
		}
	}
	window(807)
	// The height at which the window ends with the page when it starts at the game's place.
	var whole int
	if err := json.Unmarshal([]byte(p.evaluate(`String(Math.round(document.documentElement.scrollHeight - scrollY - document.getElementById("play").getBoundingClientRect().top))`)), &whole); err != nil {
		t.Fatal(err)
	}
	if whole <= 807 {
		t.Fatalf("%s: wanted a page that scrolls to its game in a window 807 pixels high, got %d pixels from there down", at, whole)
	}
	for _, height := range []int{807, whole, whole + 100} {
		window(height)
		p.goTo(t, url+"/")
		p.goTo(t, url+at+"#play")
		inside(at+"#play", height)
	}

	window(807)
	p.goTo(t, url+at)
	p.evaluate(`scrollTo(0, document.getElementById("play").getBoundingClientRect().top + 20), window.was = scrollY, ""`)
	for _, press := range []struct{ button, then string }{{"Play", `document.querySelector(".game canvas")`}, {"Stop", `!document.querySelector(".game")`}} {
		p.evaluate(fmt.Sprintf(`[...document.querySelectorAll(".start")].find(b => b.textContent === %q).click(), ""`, press.button))
		if !p.until(press.then) {
			t.Fatalf("%s: wanted %s to have done its work within 30 seconds", at, press.button)
		}
		if got := p.evaluate(still + `.then(() => scrollY === was ? "" : was + " to " + scrollY)`); got != "" {
			t.Errorf("%s: wanted %s to leave the page where it was, got it scrolled from %s", at, press.button, got)
		}
	}

	p.goTo(t, url+"/")
	p.call("Page.enable", nil, &struct{}{})
	p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `addEventListener("DOMContentLoaded", () => new MutationObserver((_, o) => { if (document.querySelector(".game")) { o.disconnect(); scrollTo(0, 0); } }).observe(document.querySelector(".page"), { childList: true }));`}, &struct{}{})
	p.goTo(t, url+at+"#play")
	inside(at+"#play, the page at its top", 807)
}

// Play is offered only where the game fits the page's column: 160 columns at the narrowest cell, 5
// pixels, are 800. The window is wider than the column by the page's margins, and by its scrollbar
// where one is not drawn over the page. So the page of a game that plays at 160 columns is opened
// at widths whose column
// falls either side of 800, with no scrollbar and with one 15 pixels wide, as Chrome draws on Linux
// and Windows, and at each Play has to be offered exactly where its column holds 800 pixels.
func TestPlayIsOfferedWhereTheGameFits(t *testing.T) {
	url, _ := served(t)
	at := wide(t)
	p := open(t, url+at)
	for _, bar := range []int{0, 15} {
		if bar > 0 {
			// A scrollbar of the width asked, drawn beside the page on every system: a stylesheet
			// of DevTools' own, which the page's policy does not govern.
			var frames struct {
				FrameTree struct{ Frame struct{ ID string } }
			}
			var sheet struct {
				ID string `json:"styleSheetId"`
			}
			p.call("Emulation.setScrollbarsHidden", map[string]any{"hidden": false}, &struct{}{})
			p.call("Page.getFrameTree", nil, &frames)
			p.call("DOM.enable", nil, &struct{}{})
			p.call("CSS.enable", nil, &struct{}{})
			p.call("CSS.createStyleSheet", map[string]any{"frameId": frames.FrameTree.Frame.ID}, &sheet)
			p.call("CSS.setStyleSheetText", map[string]any{"styleSheetId": sheet.ID, "text": fmt.Sprintf("::-webkit-scrollbar { width: %dpx }", bar)}, &struct{}{})
		} else {
			p.call("Emulation.setScrollbarsHidden", map[string]any{"hidden": true}, &struct{}{})
		}
		for _, width := range []int{860, 869, 870, 879, 880, 886, 887, 900} {
			p.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": 900, "deviceScaleFactor": 1, "mobile": false}, &struct{}{})
			// play.js asks again when the window is resized, which the frame after next has seen.
			var got struct {
				Bar     int
				Column  float64
				Offered bool
			}
			if err := json.Unmarshal([]byte(p.evaluate(`new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))).then(() => JSON.stringify({bar: innerWidth - document.documentElement.clientWidth, column: document.querySelector(".page").getBoundingClientRect().width, offered: !!document.querySelector(".offer button")}))`)), &got); err != nil {
				t.Fatal(err)
			}
			if got.Bar != bar {
				t.Fatalf("%s at %d pixels: wanted a scrollbar %d pixels wide, got %d", at, width, bar, got.Bar)
			}
			if got.Offered != (got.Column >= 800) {
				t.Errorf("%s at %d pixels with a scrollbar of %d: its column is %g pixels, so wanted Play offered %t, got %t", at, width, bar, got.Column, !got.Offered, got.Offered)
			}
		}
	}
}

// clicks clicks the button of the bar under a playing game that says words, as a mouse does.
func (p tab) clicks(t *testing.T, words string) {
	t.Helper()
	var at []float64
	if err := json.Unmarshal([]byte(p.evaluate(fmt.Sprintf(`(async (b) => {
		b?.scrollIntoView({block: "nearest"});
		await new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
		return JSON.stringify((r => r ? [r.x + r.width / 2, r.y + r.height / 2] : [])(b?.getBoundingClientRect()));
	})([...document.querySelectorAll(".bar button")].find(b => b.textContent === %q))`, words))), &at); err != nil || len(at) != 2 {
		t.Fatalf("wanted a button %q under the game, got %v %v", words, at, err)
	}
	for _, kind := range []string{"mousePressed", "mouseReleased"} {
		p.call("Input.dispatchMouseEvent", map[string]any{"type": kind, "x": at[0], "y": at[1], "button": "left", "clickCount": 1}, &struct{}{})
	}
}

// listening counts the listeners on the page's window and on its document, but for the three with
// which a game's sound waits on the document for the browser to let it start. They go once it has,
// which on a busy machine, or one with no sound, may be after the game.
func (p tab) listening() (n [2]int) {
	for i, on := range []string{"window", "document"} {
		var object struct{ Result struct{ ObjectID string } }
		p.call("Runtime.evaluate", map[string]any{"expression": on}, &object)
		var got struct {
			Listeners []struct {
				Type       string
				UseCapture bool
			}
		}
		p.call("DOMDebugger.getEventListeners", map[string]any{"objectId": object.Result.ObjectID}, &got)
		for _, l := range got.Listeners {
			if on == "window" || l.UseCapture || !slices.Contains([]string{"touchend", "keyup", "mouseup"}, l.Type) {
				n[i]++
			}
		}
	}
	return n
}

// The canvas of the game that plays, the button that stops it, and what makes a key's press a repeat.
const canvas, stop = `document.querySelector(".game canvas")`, `[...document.querySelectorAll(".bar button")].find(b => b.textContent === "Stop")`

var repeat = map[string]any{"autoRepeat": true}

// hands returns what a test plays a game in its page with.
func (p tab) hands(t *testing.T) (play func(), heard func(what string, want ...string), focused func(what, on string), key func(kind, name string, code int, more map[string]any)) {
	t.Helper()
	// play presses Play. The game's keys are written down in place of being played, so that it stays
	// where it starts.
	play = func() {
		t.Helper()
		p.evaluate(`document.querySelector(".offer button").click(), ""`)
		if !p.until(`globalThis.glonk?.key && document.querySelector(".bar") && document.activeElement === document.querySelector(".game canvas")`) {
			t.Fatalf("wanted a game playing, with the keyboard, within 30 seconds, got %s", p.evaluate(`document.querySelector(".offer")?.textContent + " " + document.querySelector(".bar")?.textContent`))
		}
		p.evaluate(`globalThis.heard = [], glonk.key = (key, code, mods, kind) => heard.push(key + " " + ["", "down", "repeat", "up"][kind]), ""`)
	}
	heard = func(what string, want ...string) {
		t.Helper()
		if got := p.evaluate(`heard.splice(0).join(", ")`); got != strings.Join(want, ", ") {
			t.Errorf("%s: wanted the game to hear %q, got %q", what, want, got)
		}
	}
	focused = func(what, on string) {
		t.Helper()
		if !p.until(fmt.Sprintf(`document.activeElement === %s`, on)) {
			t.Errorf("%s: wanted the focus on %s, got %s", what, on, p.evaluate(`document.activeElement.outerHTML.slice(0, 80)`))
		}
	}
	key = func(kind, name string, code int, more map[string]any) {
		params := map[string]any{"type": kind, "key": name, "code": name, "windowsVirtualKeyCode": code}
		maps.Copy(params, more)
		p.call("Input.dispatchKeyEvent", params, &struct{}{})
	}
	return play, heard, focused, key
}

// Full screen gives a running game the whole screen and takes it back: the grid stays as it was, the
// letters grow past the column's 24 pixels to what the screen holds, and come back to exactly the
// size they had, and the game keeps the keyboard. An Escape that goes down in full screen is never
// the game's, nor what a browser sends of it once it has left: a repeat, the release. Nor is what is
// left of the Return that pressed the button. Tab, or the focus leaving any other way, leaves full
// screen and lands on Stop; a window left for another does not. A request the browser refuses leaves
// the game playing. A game that ends in full screen leaves it, one that ends while the browser opens
// it waits for that, though never for long, and nothing of a game stays: not its box, its bar or a
// listener. In a headless Chrome, which leaves full screen on no key of its own, since that is its
// window's part, so the test leaves it where the browser would. It skips itself where there is no
// Chrome; CI runs it by name and fails it if it skipped.
func TestFullScreenInAPage(t *testing.T) {
	url, _ := served(t)
	at := wide(t)
	p := open(t, url+at)
	focus := func(kept bool) {
		p.call("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": kept}, &struct{}{})
	}
	focus(true)
	p.size(t, 1200, 900)
	// Every Escape, Return and Tab the page is handed, before anything of the page's has it.
	p.evaluate(`globalThis.handed = [], ["keydown", "keyup"].forEach(k => addEventListener(k, e => /^(Escape|Enter|Tab)$/.test(e.key) && handed.push(e), true)), ""`)
	before := p.listening()
	play, heard, focused, key := p.hands(t)

	// is waits for the game to be in full screen or out of it, its canvas width by height pixels.
	is := func(what string, full bool, width, height int) {
		t.Helper()
		if !p.until(fmt.Sprintf(`(document.fullscreenElement === document.querySelector(".game")) === %t && (c => c.width === %d && c.height === %d)(document.querySelector(".game canvas"))`, full, width, height)) {
			t.Errorf("%s: wanted full screen %t and the canvas %d by %d, got %s", what, full, width, height, p.evaluate(`!!document.fullscreenElement + ", " + (c => c.width + " by " + c.height)(document.querySelector(".game canvas"))`))
		}
	}
	// spared waits for nothing: it says whether the page stopped what the browser does of each key it
	// was handed since the last time.
	spared := func(what string, want ...bool) {
		t.Helper()
		if got := p.evaluate(`JSON.stringify(handed.splice(0).map(e => e.defaultPrevented))`); got != strings.ReplaceAll(fmt.Sprint(want), " ", ",") {
			t.Errorf("%s: wanted what the browser does of each key stopped %v, got %s", what, want, got)
		}
	}
	// away puts another page in front, as a window left for another, does what is asked, and comes back.
	away := func(do func()) {
		t.Helper()
		var other struct{ TargetID string }
		focus(false)
		p.call("Target.createTarget", map[string]any{"url": "about:blank"}, &other)
		if !p.until(`!document.hasFocus()`) {
			t.Fatal("wanted another page in front to take the focus from the window")
		}
		do()
		p.call("Page.bringToFront", nil, &struct{}{})
		p.call("Target.closeTarget", map[string]any{"targetId": other.TargetID}, &struct{}{})
		focus(true)
	}

	// The column narrows as the game loads, which no resize is told of once it plays.
	p.evaluate(`new MutationObserver((_, o) => { o.disconnect(); document.querySelector(".page").style.maxWidth = "800px"; }).observe(document.querySelector(".page"), {childList: true}), ""`)
	play()
	is("a window narrowed while the game loads", false, 800, 530)
	p.evaluate(`document.querySelector(".page").style.maxWidth = "", ""`)
	p.size(t, 1000, 900)
	is("playing", false, 800, 530)
	if got := p.evaluate(`[...document.querySelectorAll(".bar button")].map(b => b.textContent + (b.className === "rev start" ? "" : " in another look")).join(", ")`); got != "Stop, Full window, Full screen" {
		t.Errorf("wanted Stop, Full window and then Full screen under the game, alike, got %q", got)
	}
	p.press("Escape", 27)
	heard("Escape in the page", "Escape down", "Escape up")

	// Pressed by a script, with no visitor's hand in it, the browser refuses. A Tab would be one.
	p.evaluate(`[...document.querySelectorAll(".bar button")].at(-1).click(), new Promise(r => setTimeout(r, 200, ""))`)
	is("refused", false, 800, 530)
	focused("refused", canvas)
	p.press("Tab", 9)
	focused("Tab in the page", stop)

	// The page's column sets the size as the window changes, never under its smallest.
	p.size(t, 1200, 900)
	is("a wider window", false, 960, 636)
	p.size(t, 860, 900)
	is("a window too narrow", false, 800, 530)
	p.size(t, 1000, 900)

	p.evaluate(`scrollTo(0, 250), ""`)
	p.clicks(t, "Full screen")
	p.size(t, 2600, 1800) // so tall that the page under the game has nowhere to scroll
	is("a screen the game fills from side to side", true, 2560, 1696)
	focused("in full screen", canvas)
	p.size(t, 2600, 1600)
	is("a screen the game fills from top to bottom", true, 2400, 1590)
	if got := p.evaluate(`JSON.stringify(((c, b, glass) => [c.x + c.width / 2, c.y + c.height / 2, b.backgroundColor, glass.backgroundImage === getComputedStyle(document.body, "::after").backgroundImage, glass.pointerEvents])(document.querySelector(".game canvas").getBoundingClientRect(), getComputedStyle(document.querySelector(".game")), getComputedStyle(document.querySelector(".game"), "::after")))`); got != `[1300,800,"rgb(3, 10, 5)",true,"none"]` {
		t.Errorf("in full screen: wanted the game in the middle, on the glass, under the page's highlight and scan lines, got %s", got)
	}
	if got := p.evaluate(`glonk.cols + " by " + glonk.rows`); got != "160 by 53" {
		t.Errorf("in full screen: wanted the grid 160 by 53, as it was, got %s", got)
	}
	p.press("ArrowUp", 38)
	heard("an arrow in full screen", "ArrowUp down", "ArrowUp up")

	away(func() { is("in full screen, the window left for another", true, 2400, 1590) })
	is("in full screen, back from another window", true, 2400, 1590)
	focused("in full screen, back from another window", canvas)

	// The press of Escape, which a browser may keep to itself or hand to the page, then full screen
	// left, as each does, and then what is left of the key.
	escaped := func(what string) {
		t.Helper()
		p.evaluate(`document.exitFullscreen().then(() => "")`)
		p.size(t, 1000, 900)
		is(what, false, 800, 530)
		key("rawKeyDown", "Escape", 27, repeat)
		key("keyUp", "Escape", 27, nil)
		heard(what)
		focused(what, canvas)
		if got := p.evaluate(`String(scrollY)`); got != "250" {
			t.Errorf("%s: wanted the page where it was, 250 px down, got %s", what, got)
		}
	}
	for _, handed := range []bool{false, true} {
		p.evaluate(`handed.splice(0), ""`)
		what := fmt.Sprintf("out of full screen by an Escape the page is handed %t", handed)
		if handed {
			// Asked for with the focus left on the game, as in Safari, whose buttons take none.
			p.call("Runtime.evaluate", map[string]any{"expression": `document.querySelector(".game").requestFullscreen()`, "userGesture": true}, &struct{}{})
			is("before going "+what, true, 960, 636)
			key("rawKeyDown", "Escape", 27, nil)
			spared("in full screen, an Escape the page is handed", true)
		}
		escaped(what)
		spared(what, true, true)
		p.press("Escape", 27)
		heard("the Escape after going "+what, "Escape down", "Escape up")
	}

	// An Escape the game heard go down, whose release went to another window: it says nothing of the
	// next one, which leaves full screen.
	key("rawKeyDown", "Escape", 27, nil)
	away(func() {})
	p.clicks(t, "Full screen")
	is("an Escape never released, then full screen", true, 960, 636)
	heard("an Escape never released", "Escape down")
	escaped("out of full screen by an Escape after one never released")

	// Return pressed on the button and held.
	p.evaluate(`[...document.querySelectorAll(".bar button")].at(-1).focus(), handed.splice(0), ""`)
	key("keyDown", "Enter", 13, map[string]any{"text": "\r"})
	is("Return on the button", true, 960, 636)
	focused("Return on the button", canvas)
	key("rawKeyDown", "Enter", 13, repeat)
	key("keyUp", "Enter", 13, nil)
	heard("what is left of the Return on the button")
	spared("Return on the button", false, true, true)
	p.press("Enter", 13)
	heard("the next Return", "Enter down", "Enter up")

	// Tab with a key that makes it the browser's or the system's. Pressed by a script, since Option and
	// Tab move the focus in Chrome on a Mac, and nowhere else.
	for _, with := range []string{"ctrlKey", "altKey", "metaKey"} {
		if got := p.evaluate(fmt.Sprintf(`String(document.activeElement.dispatchEvent(new KeyboardEvent("keydown", {key: "Tab", %s: true, bubbles: true, cancelable: true})))`, with)); got != "true" {
			t.Errorf("Tab with %s in full screen: wanted it left to the browser", with)
		}
		p.evaluate(`new Promise(r => setTimeout(r, 100, ""))`)
		is("Tab with "+with+" in full screen", true, 960, 636)
	}
	p.evaluate(`document.exitFullscreen().then(() => "")`)
	p.size(t, 1000, 900)

	// The focus moved on, as by a quick Tab, while the browser was opening the screen. Chrome takes it
	// from all but the box, which leaves full screen; a stand-in for a browser that does not.
	p.evaluate(stop + `.focus(), Object.defineProperty(document, "fullscreenElement", {configurable: true, value: document.querySelector(".game")}), document.dispatchEvent(new Event("fullscreenchange")), delete document.fullscreenElement, ""`)
	focused("in full screen with the focus on Stop", canvas)
	p.evaluate(`document.dispatchEvent(new Event("fullscreenchange")), ""`)

	for _, c := range []struct {
		what  string
		leave func()
	}{
		{"Tab", func() { p.press("Tab", 9) }},
		{"Shift and Tab", func() { key("rawKeyDown", "Tab", 9, map[string]any{"modifiers": 8}) }},
		{"the focus leaving the game", func() { p.evaluate(`document.activeElement.blur(), ""`) }},
	} {
		p.clicks(t, "Full screen")
		is("before "+c.what, true, 960, 636)
		c.leave()
		is(c.what, false, 800, 530)
		focused(c.what, stop)
		heard(c.what)
	}

	// gone asks, once the game itself has ended, whether its box goes in the next frames.
	const frames = `new Promise(r => requestAnimationFrame(() => requestAnimationFrame(() => r(""))))`
	gone := func(what string, want bool) {
		t.Helper()
		if !p.until(`!globalThis.glonk`) {
			t.Fatalf("%s: wanted the game ended within 30 seconds", what)
		}
		if got := p.evaluate(frames + `.then(() => String(!document.querySelector(".playing, .game, .bar")))`); got != fmt.Sprint(want) {
			t.Errorf("%s: wanted the page as before Play %t, got %s", what, want, got)
		}
	}
	p.clicks(t, "Full screen")
	is("before Stop", true, 960, 636)
	p.evaluate(stop + `.click(), ""`)
	gone("stopped in full screen", true)
	if !p.until(`!document.fullscreenElement`) {
		t.Error("stopped in full screen: wanted it left")
	}
	p.size(t, 1010, 900) // as the window shrinks back
	p.evaluate(frames)
	focused("stopped in full screen", `document.querySelector(".offer button")`)
	if after := p.listening(); after != before {
		t.Errorf("stopped in full screen: wanted as many listeners on the window and the document as before Play, %v, got %v", before, after)
	}

	// A game ends at once where full screen was never asked for. Where the browser is still opening it,
	// by a stand-in that opens it when told, the game's box waits, and full screen is entered and left;
	// and where the browser never answers, the game ends all the same.
	p.size(t, 1000, 900)
	play()
	p.evaluate(stop + `.click(), ""`)
	gone("stopped in the page", true)

	play()
	p.evaluate(`(b => b.requestFullscreen = () => new Promise((ok, no) => globalThis.opens = () => Element.prototype.requestFullscreen.call(b).then(() => { globalThis.opened = document.fullscreenElement === b; ok(); }, no)))(document.querySelector(".game")), ""`)
	p.clicks(t, "Full screen")
	p.evaluate(stop + `.click(), ""`)
	gone("stopped as full screen opens", false)
	p.evaluate(`opens(), ""`)
	if !p.until(`globalThis.opened && !document.fullscreenElement && !document.querySelector(".playing, .game, .bar")`) {
		t.Errorf("stopped as full screen opens: wanted it entered, left, and the page as before Play, got %s", p.evaluate(`globalThis.opened + ", " + !!document.fullscreenElement + ", " + document.querySelector(".page").className`))
	}

	play()
	p.evaluate(`document.querySelector(".game").requestFullscreen = () => new Promise(() => {}), ""`)
	p.clicks(t, "Full screen")
	p.evaluate(stop + `.click(), ""`)
	if !p.until(`!document.querySelector(".playing, .game, .bar")`) {
		t.Error("stopped as full screen opens, which never settles: wanted the page as before Play")
	}

	// Where the browser has no full screen for a page, or is WebKit on an iPad, which keeps letters
	// and digits from a page in full screen, there is no Full screen button. A narrower game's letters stop growing
	// at 24 pixels in the column.
	at = playsAt(t, 80, 24)
	p.call("Page.enable", nil, &struct{}{})
	p.size(t, 1400, 900)
	for _, on := range []struct{ what, enabled, platform, touches, buttons string }{
		{"with no full screen", "false", "MacIntel", "0", "Stop, Full window"},
		{"on an iPad, which calls itself a Mac", "true", "MacIntel", "5", "Stop, Full window"},
		{"on an iPad asked for a phone's page", "true", "iPad", "5", "Stop, Full window"},
		{"on a Mac", "true", "MacIntel", "0", "Stop, Full window, Full screen"},
		{"on Windows with a touch screen", "true", "Win32", "10", "Stop, Full window, Full screen"},
	} {
		var added struct{ Identifier string }
		p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": fmt.Sprintf(`Object.defineProperty(document, "fullscreenEnabled", {value: %s}); Object.defineProperties(navigator, {platform: {value: %q}, maxTouchPoints: {value: %s}});`, on.enabled, on.platform, on.touches)}, &added)
		p.goTo(t, url+at)
		play()
		is(on.what, false, 960, 576)
		if got := p.evaluate(`[...document.querySelectorAll(".bar button")].map(b => b.textContent).join(", ")`); got != on.buttons {
			t.Errorf("%s: wanted %q under the game, got %q", on.what, on.buttons, got)
		}
		p.call("Page.removeScriptToEvaluateOnNewDocument", map[string]any{"identifier": added.Identifier}, &struct{}{})
	}

	for _, line := range strings.Split(p.stop(), "\n") {
		if strings.Contains(line, "Uncaught") || strings.Contains(line, "Content Security Policy") {
			t.Errorf("wanted no error and nothing refused by the policy, got %s", line)
		}
	}
}

// Full window gives a running game all of the browser's window but its line of buttons, and Back to
// page gives the page back. The grid stays, and the letters grow past 24 pixels and follow the
// window. While the window is filled nothing else of the page is there: not drawn, not reached by
// the keyboard or a screen reader, and nothing scrolls. Escape and Tab do what they do in the page,
// the game has the keyboard after either button and hears nothing of the key that pressed it, and
// full screen entered from there comes back to it. A game stopped there gives the page back, at the
// place it was scrolled to. In a headless Chrome; it skips itself where there is none, and CI runs it
// by name and fails it if it skipped.
func TestAGameFillsTheWindow(t *testing.T) {
	url, _ := served(t)
	at := wide(t)
	p := open(t, url+at)
	p.call("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true}, &struct{}{})
	before := p.listening()
	play, heard, focused, key := p.hands(t)

	// is waits for a canvas of width by height pixels in the middle of what the game has, with the
	// whole window under the game's part of the page, the buttons at its foot and nothing to scroll.
	is := func(what string, width, height int) {
		t.Helper()
		if !p.until(fmt.Sprintf(`(c => c.width === %d && c.height === %d)(%s)`, width, height, canvas)) {
			t.Errorf("%s: wanted the canvas %d by %d, got %s", what, width, height, p.evaluate(canvas+`.width + " by " + `+canvas+`.height`))
		}
		if got := p.evaluate(`(([page, box, c, bar], root) => JSON.stringify([
			page.x, page.y, page.right - innerWidth, page.bottom - innerHeight, innerHeight - bar.bottom < 8 && bar.height < 25 && box.bottom < bar.y,
			Math.abs(c.x + c.right - box.x - box.right) <= 1 && Math.abs(c.y + c.bottom - box.y - box.bottom) <= 1 && c.x >= box.x && c.y >= box.y,
			root.scrollWidth - innerWidth, root.scrollHeight - innerHeight, scrollY,
			getComputedStyle(document.querySelector(".page")).backgroundColor, glonk.cols + " by " + glonk.rows]))
			([".page", ".game", ".game canvas", ".bar"].map(s => document.querySelector(s).getBoundingClientRect()), document.documentElement)`); got != `[0,0,0,0,true,true,0,0,0,"rgb(3, 10, 5)","160 by 53"]` {
			t.Errorf("%s: wanted the whole window filled with the game, in the middle, and its buttons at the foot, got %s", what, got)
		}
	}
	// back waits for the page as it was, its column's canvas and the place it was scrolled to.
	back := func(what string) {
		t.Helper()
		if !p.until(`(c => !c || c.width === 800 && c.height === 530)(` + canvas + `) && scrollY === 250 && document.querySelector(".mast").checkVisibility()`) {
			t.Errorf("%s: wanted the page back, 250 px down, got it %s px down and a canvas %s wide", what, p.evaluate(`String(scrollY)`), p.evaluate(`String(`+canvas+`?.width)`))
		}
	}

	p.size(t, 1000, 900)
	play()
	p.evaluate(`scrollTo(0, 250), ""`)
	back("playing in the page")
	p.clicks(t, "Full window")
	is("filled", 960, 636)
	focused("filled", canvas)
	p.size(t, 2600, 1800)
	is("a window the game fills from side to side", 2560, 1696)
	p.size(t, 2600, 1600)
	is("a window the game fills from top to bottom", 2240, 1484)
	p.size(t, 700, 900)
	is("a window narrower than the game plays in", 640, 424)
	p.size(t, 965, 900)
	is("a window the next size fits, but not the ring round it", 800, 530)
	p.size(t, 1000, 900)
	is("filled again", 960, 636)

	// All that takes the focus, and all that a screen reader is told of, in the page's order.
	if got := p.evaluate(`[...document.querySelectorAll("*")].filter(e => (e.focus(), document.activeElement === e && e !== document.body)).map(e => e.tagName === "BUTTON" ? e.textContent : e.tagName).join(", ")`); got != "CANVAS, Stop, Back to page, Full screen" {
		t.Errorf("filled: wanted the focus to have the game and its buttons to go to, got %s", got)
	}
	var tree struct {
		Nodes []struct {
			Ignored    bool
			Role, Name struct{ Value string }
		}
	}
	p.call("Accessibility.getFullAXTree", nil, &tree)
	var told []string
	for _, n := range tree.Nodes {
		if !n.Ignored && slices.Contains([]string{"button", "link", "heading", "navigation", "banner", "contentinfo", "StaticText"}, n.Role.Value) {
			told = append(told, n.Name.Value)
		}
	}
	slices.Sort(told)
	if got := strings.Join(slices.Compact(told), ", "); got != "Back to page, Full screen, Stop, Tab leaves the game." {
		t.Errorf("filled: wanted a screen reader told of the game's buttons alone, got %s", got)
	}

	p.evaluate(canvas + `.focus(), ""`)
	p.press("Escape", 27)
	heard("Escape", "Escape down", "Escape up")
	p.press("Tab", 9)
	focused("Tab", stop)
	is("after Escape and Tab", 960, 636)

	p.clicks(t, "Full screen")
	if !p.until(`document.fullscreenElement === document.querySelector(".game")`) {
		t.Error("full screen from a filled window: wanted it entered")
	}
	p.size(t, 2600, 1800)
	if !p.until(canvas + `.width === 2560`) {
		t.Error("full screen from a filled window: wanted the game to fill the screen")
	}
	p.evaluate(`document.exitFullscreen().then(() => "")`)
	p.size(t, 1000, 900)
	is("back from full screen", 960, 636)
	focused("back from full screen", canvas)

	// Return and Space, held, on each of the two words.
	pressed := func(words string) {
		t.Helper()
		p.evaluate(fmt.Sprintf(`[...document.querySelectorAll(".bar button")].find(b => b.textContent === %q).focus(), ""`, words))
		name, code, text := "Enter", 13, "\r"
		if words == "Back to page" {
			name, code, text = " ", 32, " "
		}
		key("keyDown", name, code, map[string]any{"text": text})
		key("rawKeyDown", name, code, repeat)
		key("keyUp", name, code, nil)
		focused(words, canvas)
		heard(words)
	}
	pressed("Back to page")
	back("back by Space")
	pressed("Full window")
	is("filled by Return", 960, 636)
	p.press("Enter", 13)
	heard("the next Return", "Enter down", "Enter up")

	p.evaluate(stop + `.click(), ""`)
	if !p.until(`!document.querySelector(".playing, .game, .bar")`) {
		t.Fatal("stopped in a filled window: wanted the page as before Play")
	}
	back("stopped in a filled window")
	focused("stopped in a filled window", `document.querySelector(".offer button")`)
	if after := p.listening(); after != before {
		t.Errorf("stopped in a filled window: wanted as many listeners on the window and the document as before Play, %v, got %v", before, after)
	}
	play()
	p.evaluate(`scrollTo(0, 250), ""`)
	back("played again")

	// Where there is no full screen, as on an iPad, the window is filled all the same.
	p.call("Page.enable", nil, &struct{}{})
	p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `Object.defineProperty(document, "fullscreenEnabled", {value: false})`}, &struct{}{})
	p.goTo(t, url+at)
	play()
	pressed("Full window")
	is("filled with no full screen", 960, 636)

	for _, line := range strings.Split(p.stop(), "\n") {
		if strings.Contains(line, "Uncaught") || strings.Contains(line, "Content Security Policy") {
			t.Errorf("wanted no error and nothing refused by the policy, got %s", line)
		}
	}
}
