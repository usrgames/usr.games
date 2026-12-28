package sitecheck

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// arcade is the relay's stand-in for a game's page: what it was asked, preflights apart, and what it
// answers, the day's board with board and a pass with play. A count is answered as the arcade
// answers one.
type arcade struct {
	seen        []asked
	origin      string
	board, play answered
}

// asksOf puts a stand-in in place of the relay, whose board is empty and which gives no pass.
func asksOf(p tab) *arcade {
	a := &arcade{origin: p.evaluate(`location.origin`)}
	a.board, a.play = a.json(200, `{"day": "2026-12-28", "board": []}`), a.json(401, `{"error": "not signed in", "kind": "session"}`)
	p.stand(func(q asked) answered {
		if q.Method == "OPTIONS" {
			return preflight(a.origin)
		}
		a.seen = append(a.seen, q)
		switch at := q.Method + " " + strings.TrimPrefix(q.URL, relay); {
		case strings.HasPrefix(at, "GET /v2/board/"):
			return a.board
		case at == "POST /v2/count":
			return answered{Status: 204, Headers: cors(a.origin, nil)}
		case at == "POST /v2/play":
			return a.play
		}
		return a.json(403, `{"error": "sign-in is for the terminal", "kind": "browser"}`)
	})
	return a
}

func (a *arcade) json(status int, body string) answered {
	return answered{Status: status, Headers: cors(a.origin, map[string]string{"Content-Type": "application/json"}), Body: body}
}

// asks returns what the arcade was asked since the last time, once it was asked n times or 30
// seconds have passed, each as its method, its path and its body.
func (a *arcade) asks(t *testing.T, p tab, n int) []string {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); len(a.seen) < n && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		p.evaluate(`""`)
	}
	p.evaluate(`new Promise((r) => setTimeout(r, 200, ""))`) // and no more than n
	var out []string
	for _, q := range a.seen {
		if q.Headers["Authorization"] != "" {
			t.Errorf("wanted no call of the page's own to carry Authorization, got %+v", q)
		}
		out = append(out, strings.TrimSpace(q.Method+" "+strings.TrimPrefix(q.URL, relay)+" "+q.Body))
	}
	a.seen = nil
	return out
}

// counted is a count as the page sends one, with the word src of the link the visitor came by.
func counted(game, event, src string) string {
	if src != "" {
		src = fmt.Sprintf(`,"src":%q`, src)
	}
	return fmt.Sprintf(`POST /v2/count {"game":%q,"event":%q%s}`, game, event, src)
}

// Every page of a game asks for the day's board as it opens, with no cookie, and shows its ten best
// under the game with the day they are of, as text. A board nobody is on, no answer, or one that is
// no board of the arcade's shows nothing and leaves the page as it was. In a headless Chrome, with a
// stand-in in place of the relay; it skips itself where there is no Chrome, and CI runs it by name and
// fails it if it skipped.
func TestTheDaysBoardInAPage(t *testing.T) {
	url, _ := served(t)
	at := wide(t)
	p := open(t, url+"/plan")
	a := asksOf(p)
	p.call("Page.enable", nil, &struct{}{})
	p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `{ const f = fetch; globalThis.fetched = []; globalThis.fetch = (to, how) => { fetched.push([how?.credentials, how?.redirect].join()); return f(to, how); }; }`}, &struct{}{})
	// shown is the board as the page shows it: its heading, and a line a row.
	const shown = `[document.querySelector(".under h2"), ...document.querySelectorAll(".under li")].map((e) => e && [...e.childNodes].map((n) => n.textContent).join("|")).join("\n")`
	visit := func(t *testing.T, board answered) string {
		t.Helper()
		a.board = board
		p.goTo(t, url+at)
		if got := a.asks(t, p, 1); !slices.Equal(got, []string{"GET /v2/board" + at}) {
			t.Errorf("wanted the page to ask for its game's board, once, and nothing else, got %q", got)
		}
		return p.evaluate(shown)
	}
	row := func(rank any, handle string, score any, mark string) string {
		b, err := json.Marshal(map[string]any{"rank": rank, "handle": handle, "score": score, "mark": mark})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	of := func(rows ...string) answered {
		return a.json(200, `{"day": "2026-12-28", "board": [`+strings.Join(rows, ",")+`]}`)
	}

	t.Run("a board, under the game", func(t *testing.T) {
		got := visit(t, of(row(1, "tester", 1234, "♠"), `{"rank": 2, "handle": "abc", "score": 9}`))
		if want := "The day's best |2026-12-28 (UTC)\n1|tester ♠|1234\n2|abc|9"; got != want {
			t.Errorf("wanted the board\n%s\ngot\n%s", want, got)
		}
		if got := p.evaluate(`fetched.join(" ")`); got != "omit,error" {
			t.Errorf("wanted the board asked for with no cookie, and no redirect followed, got %q", got)
		}
		if got := p.kept(); got != `{"local":{},"session":{},"cookie":""}` {
			t.Errorf("wanted nothing kept in the browser, got %s", got)
		}
		// Straight under the screen in its column, beside the page's words; on a phone, after them.
		const places = `JSON.stringify((([screen, under, side]) => [under.x === screen.x, Math.round(under.y - screen.bottom) <= 44, side.x >= screen.right, side.y === screen.y, under.y >= side.bottom, document.documentElement.scrollWidth <= innerWidth])([".att", ".under", ".side"].map((s) => document.querySelector(s).getBoundingClientRect())))`
		if got := p.evaluate(places); got != "[true,true,true,true,false,true]" {
			t.Errorf("wanted the board straight under the screen, beside the page's words, got %s", got)
		}
		p.size(t, 390, 844)
		if got := p.evaluate(places); got != "[true,false,false,false,true,true]" {
			t.Errorf("on a phone: wanted the board after the page's words, and nothing wider than it, got %s", got)
		}
		p.size(t, 1000, 900)
	})
	t.Run("ten at most", func(t *testing.T) {
		var rows []string
		for i := range 12 {
			rows = append(rows, row(i+1, fmt.Sprintf("tester%d", i+1), 100-i, ""))
		}
		if got := strings.Count(visit(t, of(rows...)), "\n"); got != 10 {
			t.Errorf("wanted ten rows of twelve, got %d", got)
		}
	})
	for _, mark := range []string{"<b>", "♠♣", "AB", " ", "⚡"} {
		t.Run("a mark tty1 does not print, "+mark+", is none", func(t *testing.T) {
			if got := visit(t, of(row(1, "tester", 9, mark))); !strings.HasSuffix(got, "\n1|tester|9") {
				t.Errorf("wanted the row with no mark, got %q", got)
			}
		})
	}
	good := row(1, "tester", 9, "")
	for _, c := range []struct {
		what  string
		board answered
	}{
		{"nobody on it", of()},
		{"no answer", answered{}},
		{"too many asked", a.json(429, `{"error": "too many", "kind": "busy"}`)},
		{"an arcade from before it", a.json(403, `{"error": "sign-in is for the terminal", "kind": "browser"}`)},
		{"a board with an error's status", a.json(500, `{"day": "2026-12-28", "board": [`+good+`]}`)},
		{"a redirect", answered{Status: 307, Headers: cors(a.origin, map[string]string{"Location": relay + "/v2/elsewhere"})}},
		{"a page in place of JSON", answered{Status: 200, Headers: cors(a.origin, map[string]string{"Content-Type": "text/html"}), Body: "<h1>Gateway Time-out</h1>"}},
		{"null", a.json(200, `null`)},
		{"a list", a.json(200, `[`+good+`]`)},
		{"no board", a.json(200, `{"day": "2026-12-28"}`)},
		{"a board that is no list", a.json(200, `{"day": "2026-12-28", "board": {"length": 1, "0": `+good+`}}`)},
		{"no day", a.json(200, `{"board": [`+good+`]}`)},
		{"a day that is none", a.json(200, `{"day": "<i>today</i>", "board": [`+good+`]}`)},
		{"a row that is null", of(good, "null")},
		{"a handle with markup", of(good, row(2, `<img src=x onerror=alert(1)>`, 8, ""))},
		{"a row with no handle", of(good, `{"rank": 2, "score": 8}`)},
		{"a handle that is null", of(good, `{"rank": 2, "handle": null, "score": 8}`)},
		{"a handle in capitals", of(good, row(2, "Tester", 8, ""))},
		{"a score in words", of(good, row(2, "abc", "8", ""))},
		{"a score of nothing", of(good, row(2, "abc", 0, ""))},
		{"a score past counting", of(good, row(2, "abc", 1e300, ""))},
		{"a rank with a part", of(good, row(1.5, "abc", 8, ""))},
	} {
		t.Run(c.what+" shows nothing", func(t *testing.T) {
			if got := visit(t, c.board); got != "" || p.evaluate(`String(document.querySelector(".under"))`) != "null" {
				t.Errorf("wanted the page as it is with no board, got %q", got)
			}
		})
	}
	if log := p.stop(); strings.Contains(log, "Uncaught") || strings.Contains(log, "Content Security Policy") {
		t.Errorf("wanted no error from the page's script and nothing refused by the policy, got %s", log)
	}
}

// A page counts what /privacy says and nothing more: a start, once the game is on its canvas, a
// finished run of the day, and a press of a button that copies, each with the word of the link the
// visitor came by. A playing game tells the page of its result and of an invite, and each is shown
// under it, as text, with its button, only in the shape agreed with the games. A run finished asks for
// the board again. In a headless Chrome, with a stand-in for the relay and for the clipboard, and the
// game's events sent for it, as a game sends them; it skips itself where there is no Chrome, and CI
// runs it by name and fails it if it skipped.
func TestWhatAGameGivesToCopy(t *testing.T) {
	url, _ := served(t)
	at := wide(t)
	name := at[1:]
	p := open(t, url+"/plan")
	a := asksOf(p)
	p.call("Page.enable", nil, &struct{}{})
	p.call("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true}, &struct{}{})
	p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": strings.Replace(keepWhatIsHanded, "return new Promise(() => {});", "return run.apply(this, arguments);", 1) + `
		globalThis.copied = [];
		Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async (text) => void copied.push(text) } });`}, &struct{}{})
	tell := func(event string, detail any) {
		b, err := json.Marshal(detail)
		if err != nil {
			t.Fatal(err)
		}
		p.evaluate(fmt.Sprintf(`dispatchEvent(new CustomEvent("usrgames:%s", { detail: %s })), ""`, event, b))
	}
	// under is what stands under the game and can be seen: the text of each of its parts, with the
	// tags in them, which are the page's own.
	under := func() string {
		return p.evaluate(`[...document.querySelectorAll(".under > div, .under > section")].filter((e) => e.checkVisibility()).map((e) => [...e.querySelectorAll("*")].map((e) => e.tagName).join() + ": " + e.innerText.replace(/\n+/g, " / ")).join("\n")`)
	}
	asked := func(what string, want ...string) {
		t.Helper()
		if got := a.asks(t, p, len(want)); !slices.Equal(got, want) {
			t.Errorf("%s: wanted the arcade asked\n%q\ngot\n%q", what, want, got)
		}
	}
	shows := func(what, want string) {
		t.Helper()
		if got := under(); got != want {
			t.Errorf("%s: wanted under the game\n%s\ngot\n%s", what, want, got)
		}
	}
	const parts, copied = "P,P,BUTTON,SPAN: ", " Copied."
	theBoard := "GET /v2/board" + at
	result := "usr.games " + name + " 2026-12-28  9 lit ■□ 🟩\nhttps://usr.games/" + name + "?shared"
	shownResult := parts + strings.ReplaceAll(result, "\n", " / ") + " / Copy"
	link := "https://usr.games/" + name + "?invite#join=WXYZ"

	p.goTo(t, url+at+"?shared")
	tell("result", result)
	tell("invite", "WXYZ")
	asked("a page opened", theBoard)
	shows("before a game plays", "")
	play, _, focused, _ := p.hands(t)
	play()
	asked("Play", counted(name, "start", "shared"))

	line := "usr.games " + name + " "
	address := "\nhttps://usr.games/" + name + "?shared"
	long := func(n int) string {
		return line + strings.Repeat("■", n-len(line)-len(address)) + address
	}
	for what, detail := range map[string]any{
		"nothing": nil, "a number": 7, "a list": []string{result}, "an empty text": "",
		"another game's line": strings.Replace(result, "usr.games "+name, "usr.games other", 1),
		"no game's line":      "you won" + address,
		"a line before it":    "look: " + result,
		"one line":            strings.TrimSpace(line + "9 lit"),
		"another address":     line + "9 lit\nhttps://usr.games.example/" + name + "?shared",
		"another game's page": line + "9 lit\nhttps://usr.games/other?shared",
		"another word":        line + "9 lit\nhttps://usr.games/" + name + "?shares",
		"more in the address": result + "&more",
		"a third line":        result + "\nand more",
		"a last newline":      result + "\n",
		"200 characters":      long(200),
		"201 characters":      long(201),
		"a carriage return":   line + "9 lit\r" + address,
		"a tab":               line + "9\tlit" + address,
		"a turned line":       line + "\u202e9 lit" + address,
		"a line separator":    line + "9\u2028lit" + address,
	} {
		tell("result", detail)
		shows("a result that is "+what, "")
	}
	asked("results in no shape")

	a.board = a.json(200, `{"day": "2026-12-29", "board": [{"rank": 1, "handle": "tester", "score": 9}]}`)
	tell("result", long(199))
	shows("a result of 199 characters", parts+strings.ReplaceAll(long(199), "\n", " / ")+" / Copy")
	marked := line + `<img src=x onerror="copied.push('no')"> & <b>9</b>` + address
	tell("result", marked)
	shows("a result with markup in it", parts+strings.ReplaceAll(marked, "\n", " / ")+" / Copy")
	tell("result", result)
	shows("a result", shownResult)
	const aBoard = "H2,SPAN,OL,LI,SPAN,SPAN,SPAN: The day's best 2026-12-29 (UTC) / 1 / tester / 9"
	asked("three runs finished", counted(name, "end", "shared"), counted(name, "end", "shared"), counted(name, "end", "shared"), theBoard, theBoard, theBoard)
	shows("a while after a run finished", shownResult+"\n"+aBoard)

	p.clicks(t, "Copy")
	if !p.until(`copied.length`) {
		t.Error("Copy: wanted something copied within 30 seconds")
	}
	if got := p.evaluate(`copied.splice(0).join("; ")`); got != result {
		t.Errorf("Copy: wanted the result copied, %q, got %q", result, got)
	}
	focused("Copy", canvas)
	shows("Copy", shownResult+copied+"\n"+aBoard)
	asked("Copy", counted(name, "copy", "shared"))

	for _, code := range []any{nil, 7, "WXY", "WXYZA", "WXYI", "WXYO", "WXY1", "<b>A", []string{"WXY", "Z"}, "WXYZ\n"} {
		tell("invite", code)
		shows(fmt.Sprintf("an invite of %q", code), shownResult+copied+"\n"+aBoard)
	}
	tell("invite", "WXYZ")
	shows("an invite", shownResult+copied+"\n"+parts+link+" / Copy invite\n"+aBoard)
	p.clicks(t, "Copy invite")
	if !p.until(`copied.length`) {
		t.Error("Copy invite: wanted something copied within 30 seconds")
	}
	if got := p.evaluate(`copied.splice(0).join("; ")`); got != link {
		t.Errorf("Copy invite: wanted the invite's address copied, %q, got %q", link, got)
	}
	asked("Copy invite", counted(name, "copy", "shared"))
	tell("invite", "")
	shows("a room joined", shownResult+copied+"\n"+aBoard)

	// A browser that refuses to copy, as Chrome does with the permission taken away, and one that has
	// no clipboard for the page: the words are selected, for the visitor to copy.
	p.call("Browser.setPermission", map[string]any{"permission": map[string]any{"name": "clipboard-write"}, "setting": "denied", "origin": url}, &struct{}{})
	const refused = " Your browser did not copy it. It is selected, so you can copy it yourself."
	for what, clipboard := range map[string]string{"with no permission": `delete navigator.clipboard`, "with no clipboard": `Object.defineProperty(navigator, "clipboard", { configurable: true, value: undefined })`} {
		tell("result", result)
		p.evaluate(`getSelection().empty(), ` + clipboard + `, ""`)
		p.clicks(t, "Copy")
		if !p.until(`document.querySelector(".under [role=status]").textContent`) {
			t.Errorf("Copy %s: wanted something said within 30 seconds", what)
		}
		shows("Copy "+what, shownResult+refused+"\n"+aBoard)
		if got := p.evaluate(`getSelection().toString().trim()`); got != result {
			t.Errorf("Copy %s: wanted the result selected, got %q", what, got)
		}
		asked("Copy "+what, counted(name, "end", "shared"), counted(name, "copy", "shared"), theBoard)
	}

	// Past midnight the board is the new day's, with nobody on it yet.
	a.board = a.json(200, `{"day": "2026-12-30", "board": []}`)
	tell("result", result)
	asked("a run finished past midnight", counted(name, "end", "shared"), theBoard)
	shows("a new day", shownResult)
	a.board = answered{}
	tell("invite", "WXYZ")
	p.clicks(t, "Full window")
	shows("a filled window", "")
	p.clicks(t, "Back to page")
	shows("back in the page", shownResult+"\n"+parts+link+" / Copy invite")
	p.clicks(t, "Stop")
	if !p.until(`!document.querySelector(".playing")`) {
		t.Fatal("wanted the game stopped within 30 seconds")
	}
	shows("stopped", shownResult)
	tell("result", marked)
	tell("invite", "WXYZ")
	shows("told by a game that was stopped", shownResult)
	asked("a game stopped")
	if got := p.evaluate(`handed.join()`); got != `{"argv":["js"],"env":{}}` {
		t.Errorf("wanted a guest's game handed nothing, got %s", got)
	}
	if got := p.kept(); got != `{"local":{},"session":{},"cookie":""}` {
		t.Errorf("wanted nothing kept in the browser, got %s", got)
	}

	// An arcade that never answers holds nothing up: the game starts, and a result is shown and copied.
	a.board = answered{Status: never}
	p.goTo(t, url+at)
	play()
	tell("result", result)
	shows("with no answer to the board", shownResult)

	// A game that does not start, as one that could not be downloaded, is not counted as one that did.
	a.asks(t, p, 3)
	p.goTo(t, url+at)
	p.evaluate(`Object.defineProperty(globalThis, "glonkPlay", { get: () => async () => { throw new Error("no game came") }, set() {} }), document.querySelector(".offer button").click(), ""`)
	if !p.until(`document.querySelector(".offer").textContent.includes("The game stopped: no game came.")`) {
		t.Error("wanted the page to say the game stopped within 30 seconds")
	}
	asked("a game that did not start", theBoard)

	for _, line := range strings.Split(p.stop(), "\n") {
		if strings.Contains(line, "Uncaught") || strings.Contains(line, "Content Security Policy") {
			t.Errorf("wanted no error and nothing refused by the policy, got %s", line)
		}
	}
}

// The word of the link a visitor came by is the page's query, when that is one word of a to z, 16
// letters at most. It goes with what is counted, and on the page's links to /account. Anything else is
// no word. In a headless Chrome; it skips itself where there is none, and CI runs it by name and fails
// it if it skipped.
func TestTheWordALinkCarries(t *testing.T) {
	url, _ := served(t)
	at := wide(t)
	p := open(t, url+"/plan")
	a := asksOf(p)
	p.call("Page.enable", nil, &struct{}{})
	p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": keepWhatIsHanded}, &struct{}{})
	for query, src := range map[string]string{
		"": "", "?": "", "?shared": "shared", "?hn": "hn", "?abcdefghijklmnop": "abcdefghijklmnop",
		"?abcdefghijklmnopq": "", "?from=shared": "", "?shared=1": "", "?shared&more": "", "?Shared": "", "?shared2": "", "?%73hared": "", "?<b>": "",
	} {
		p.goTo(t, url+at+query+"#play")
		if got, want := a.asks(t, p, 2), []string{"GET /v2/board" + at, counted(at[1:], "start", src)}; !slices.Equal(got, want) {
			t.Errorf("%s%s: wanted the arcade asked %q, got %q", at, query, want, got)
		}
		want := "/account"
		if src != "" {
			want += "?" + src
		}
		p.goTo(t, url+at+query)
		a.asks(t, p, 1)
		if got := p.evaluate(`[...document.querySelectorAll("a")].map((a) => a.getAttribute("href")).filter((h) => h.startsWith("/account")).join(" ")`); got != want+" "+want {
			t.Errorf("%s%s: wanted the links to /account, Sign in's and the foot's, to be %s, got %s", at, query, want, got)
		}
	}
	if log := p.stop(); strings.Contains(log, "Uncaught") {
		t.Errorf("wanted no error from the page's script, got %s", log)
	}
}

// An invite's address, #join=CODE, starts the game as #play does and hands it the room's code as
// TTY1_JOIN, beside what a signed-in player's game is handed. What is no code is handed to nobody. In
// a headless Chrome, which starts no game; it skips itself where there is none, and CI runs it by name
// and fails it if it skipped.
func TestAnInviteInAPage(t *testing.T) {
	url, _ := served(t)
	at := wide(t)
	p := open(t, url+"/plan")
	a := asksOf(p)
	a.play = a.json(200, `{"token": "`+aPass+`", "handle": "tester", "uses": {"felt": "blue", "cue": "maple"}}`)
	p.call("Page.enable", nil, &struct{}{})
	p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": keepWhatIsHanded}, &struct{}{})
	started := func(t *testing.T, to string, want map[string]string) {
		t.Helper()
		var h handed
		if !p.until(`globalThis.handed?.length`) {
			t.Fatalf("%s: wanted the game started within 30 seconds", to)
		} else if err := json.Unmarshal([]byte(p.evaluate(`handed.join()`)), &h); err != nil {
			t.Fatalf("%s: wanted one game started: %v", to, err)
		} else if !maps.Equal(h.Env, want) {
			t.Errorf("%s: wanted the game handed %v, got %v", to, want, h.Env)
		}
	}
	for hash, code := range map[string]string{
		"#join=ABCD": "ABCD", "#join=wxyz": "WXYZ", "#join=AbCd": "ABCD",
		"#join": "", "#join=": "", "#join=ABC": "", "#join=ABCDE": "", "#join=ABCI": "", "#join=ABCO": "", "#join=abci": "", "#join=ABC1": "",
		"#join=%41BCD": "", "#join=ABCD#play": "", "#join=ABCD&play": "", "#join=<script>alert(1)</script>": "", "#join=ABſD": "",
	} {
		t.Run(hash, func(t *testing.T) {
			want := map[string]string{}
			if code != "" {
				want["TTY1_JOIN"] = code
			}
			p.goTo(t, url+"/plan") // since an address that differs in its # alone loads nothing
			p.goTo(t, url+at+"?invite"+hash)
			started(t, hash, want)
		})
	}
	for _, hash := range []string{"#joined=ABCD", "#JOIN=ABCD", "#play#join=ABCD", "#play=ABCD"} {
		t.Run(hash+" starts nothing", func(t *testing.T) {
			p.goTo(t, url+"/plan")
			p.goTo(t, url+at+hash)
			if got := p.evaluate(`new Promise((r) => setTimeout(() => r(String(globalThis.handed) + " " + document.querySelector(".offer button").textContent), 300))`); got != "undefined Play" {
				t.Errorf("wanted Play offered and no game started, got %s", got)
			}
		})
	}
	t.Run("pasted over the page's own address", func(t *testing.T) {
		p.goTo(t, url+at+"?invite")
		p.evaluate(`location.hash = "#main", ""`)
		p.evaluate(`location.hash = "#join=WXYZ", ""`)
		started(t, "a new #join", map[string]string{"TTY1_JOIN": "WXYZ"})
	})
	t.Run("and again as the game loads", func(t *testing.T) {
		p.goTo(t, url+at+"?invite")
		p.evaluate(`location.hash = "#join=WXYZ", new Promise((r) => setTimeout(() => { location.hash = "#join=ABCD"; r(""); }))`)
		started(t, "two of #join", map[string]string{"TTY1_JOIN": "WXYZ"})
	})
	t.Run("signed in", func(t *testing.T) {
		p.goTo(t, url+"/plan")
		p.evaluate(`localStorage.setItem("handle", "tester"), ""`)
		p.goTo(t, url+at+"?invite#join=ABCD")
		started(t, "signed in", map[string]string{"TTY1_JOIN": "ABCD", "TTY1_PLAY": aPass, "TTY1_RELAY": relay, "TTY1_USES": "cue=maple,felt=blue"})
	})
	if log := p.stop(); strings.Contains(log, "Uncaught") {
		t.Errorf("wanted no error from the page's script, got %s", log)
	}
}

// Once the game an invite started has ended, its code is spent: the address loses it, and Play starts
// the game with none. In a headless Chrome; it skips itself where there is none, and CI runs it by
// name and fails it if it skipped.
func TestAnInviteIsJoinedOnce(t *testing.T) {
	url, _ := served(t)
	at := wide(t)
	p := open(t, url+"/plan")
	asksOf(p)
	p.call("Page.enable", nil, &struct{}{})
	p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": strings.Replace(keepWhatIsHanded, "return new Promise(() => {});", "return run.apply(this, arguments);", 1)}, &struct{}{})
	p.goTo(t, url+at+"?invite#join=ABCD")
	if !p.until(`document.querySelector(".bar") && globalThis.glonk`) {
		t.Fatal("wanted the game started within 30 seconds")
	}
	p.clicks(t, "Stop")
	if !p.until(`!document.querySelector(".playing")`) {
		t.Fatal("wanted the game stopped within 30 seconds")
	}
	if got := p.evaluate(`location.href`); got != url+at {
		t.Errorf("stopped: wanted the address to be the page's own, %s, got %s", url+at, got)
	}
	play, _, _, _ := p.hands(t)
	play()
	if got := p.evaluate(`handed.map((h) => JSON.stringify(JSON.parse(h).env)).join(" ")`); got != `{"TTY1_JOIN":"ABCD"} {}` {
		t.Errorf("wanted the first game handed the code and the second nothing, got %s", got)
	}
}
