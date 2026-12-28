package sitecheck

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/usrgames/usr.games/internal/games"
)

// relay is the studio's relay. The tests below never reach it: Chrome resolves no name but this
// machine's, and a stand-in answers every request to it.
const relay = "https://relay.usr.games"

// A pass as the arcade makes one, in the shape tty1 holds it to, and made up.
var aPass = "p1." + strings.Repeat("A", 54) + "." + strings.Repeat("b", 43)

// goTo loads url in the tab and returns once it has loaded.
func (p tab) goTo(t *testing.T, url string) {
	t.Helper()
	p.evaluate(`window.stale = true, ""`)
	p.call("Page.navigate", map[string]any{"url": url}, &struct{}{})
	for end := time.Now().Add(time.Minute); p.evaluate(`String(window.stale === undefined && document.readyState === "complete")`) != "true"; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("wanted %s loaded within a minute", url)
		}
	}
}

// until evaluates a test, as an expression that is true or false, until it is true or 30 seconds
// have passed, and says which.
func (p tab) until(test string) bool {
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if p.evaluate(`String(!!(`+test+`))`) == "true" {
			return true
		}
	}
	return false
}

// kept returns what the page's origin keeps in the browser: its local storage, its session
// storage and its cookies, as JSON.
func (p tab) kept() string {
	return p.evaluate(`JSON.stringify({local: {...localStorage}, session: {...sessionStorage}, cookie: document.cookie})`)
}

// cors is what the relay's door adds to every answer to the page of origin, as the arcade's
// accounts handler does: the origin exactly, with its credentials.
func cors(origin string, more map[string]string) map[string]string {
	h := map[string]string{"Access-Control-Allow-Origin": origin, "Access-Control-Allow-Credentials": "true", "Vary": "Origin"}
	for k, v := range more {
		h[k] = v
	}
	return h
}

// everyones takes the calls that anyone's page of a game makes, the day's board and a start counted,
// out of what the relay was asked, preflights with them, and says whether each was there once.
func everyones(name string, seen []asked) (rest []asked, all bool) {
	board, start := 0, 0
	for _, a := range seen {
		switch {
		case a.Method == "OPTIONS":
		case a.Method == "GET" && a.URL == relay+"/v2/board/"+name:
			board++
		case a.Method == "POST" && a.URL == relay+"/v2/count" && a.Body == fmt.Sprintf(`{"game":%q,"event":"start"}`, name):
			start++
		default:
			rest = append(rest, a)
		}
	}
	return rest, board == 1 && start == 1
}

// A preflight answered as the door answers one: the methods and the one header the page may send.
func preflight(origin string) answered {
	return answered{Status: 204, Headers: cors(origin, map[string]string{"Access-Control-Allow-Methods": "GET, POST, DELETE", "Access-Control-Allow-Headers": "Content-Type", "Access-Control-Max-Age": "600"})}
}

// handed is what the page handed the game: its arguments and its environment. Chrome runs a script
// before the page's own that keeps them as each game is started, in place of starting it, so no
// game runs and none calls anything.
type handed struct {
	Argv []string
	Env  map[string]string
}

const keepWhatIsHanded = `(() => {
  let go;
  Object.defineProperty(globalThis, "Go", {
    configurable: true,
    get: () => go,
    set(v) {
      const run = v.prototype.run;
      if (!go) v.prototype.run = function () {
        (globalThis.handed ??= []).push(JSON.stringify({ argv: this.argv, env: this.env }));
        return new Promise(() => {});
      };
      go = v;
    },
  });
})();`

// A game whose page posts its runs, played by someone signed in on /account, asks the relay for a
// pass with POST /v2/play, and starts the game with TTY1_PLAY, the pass as the relay answered it,
// and TTY1_RELAY, the relay, both or neither, with them what the player uses, TTY1_USES, and its
// argument as wasm_exec.js gives it. Anything but a pass in tty1's shape, from the relay, plays as a
// guest, and so does a page with no one signed in, or of a game that does not post, which asks for
// none. The handle the relay answers is the one kept from then on. The pass is kept nowhere: not in
// the browser's storage, a cookie, the address or the log. In a headless Chrome,
// one for each case, with a stand-in in place of the relay; it skips itself where there is no
// Chrome, and CI runs it by name and fails it if it skipped.
func TestAPassInAPage(t *testing.T) {
	var posting string
	for _, g := range games.ByName(games.Rows(list(t))) {
		if g.Posts && plays(read(t, "site", g.Name+".html")) {
			posting = g.Name
			break
		}
	}
	if posting == "" {
		t.Fatal("wanted a row whose page posts its runs and plays")
	}
	url, _ := served(t)
	json200 := func(body string) func(string) answered {
		return func(origin string) answered {
			return answered{Status: 200, Headers: cors(origin, map[string]string{"Content-Type": "application/json"}), Body: body}
		}
	}
	aPlay := json200(`{"token": "` + aPass + `", "handle": "tester", "uses": {"cue": "maple", "felt": "green", "mark": "none", "title": "none"}}`)

	// play opens name's page at #play in a Chrome of its own, with handle kept as /account keeps it,
	// and the relay's stand-in answering as answer says. It returns what the game was handed, what
	// the bar says, what the relay was asked, and what the browser keeps; and checks the address and
	// the log hold no pass.
	play := func(t *testing.T, name, handle string, answer func(origin string) answered) (h handed, bar string, seen []asked, kept string) {
		t.Helper()
		p := open(t, url+"/plan")
		origin := p.evaluate(`location.origin`)
		p.call("Page.enable", map[string]any{}, &struct{}{})
		p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": keepWhatIsHanded}, &struct{ Identifier string }{})
		p.stand(func(a asked) answered {
			seen = append(seen, a)
			switch {
			case a.Method == "OPTIONS":
				return preflight(origin)
			case a.URL != relay+"/v2/play":
				return answered{Status: 204, Headers: cors(origin, nil)}
			}
			return answer(origin)
		})
		if handle != "" {
			p.evaluate(fmt.Sprintf(`localStorage.setItem("handle", %q), ""`, handle))
		}
		p.goTo(t, url+"/"+name+"#play")
		if !p.until(`globalThis.handed?.length`) {
			t.Fatalf("/%s#play: wanted the game started within 30 seconds, got %s", name, p.evaluate(`JSON.stringify({page: document.querySelector(".page").className, offer: document.querySelector(".offer")?.textContent, bar: document.querySelector(".bar")?.textContent})`))
		}
		if err := json.Unmarshal([]byte(p.evaluate(`globalThis.handed[0]`)), &h); err != nil {
			t.Fatal(err)
		}
		if n := p.evaluate(`String(globalThis.handed.length)`); n != "1" {
			t.Errorf("/%s#play: wanted one game started, got %s", name, n)
		}
		if !slices.Equal(h.Argv, []string{"js"}) {
			t.Errorf("/%s#play: wanted the game started with the argument wasm_exec.js gives it alone, [js], got %q", name, h.Argv)
		}
		bar = p.evaluate(`[...document.querySelectorAll(".bar span")].map((s) => s.textContent).join(" | ")`)
		kept = p.kept()
		// The start is counted once the game runs.
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			p.evaluate(`""`)
			if _, all := everyones(name, seen); all {
				break
			}
		}
		rest, all := everyones(name, seen)
		if !all {
			t.Errorf("/%s#play: wanted the day's board asked for once and the start counted once, got %+v", name, seen)
		}
		seen = rest
		if at := p.evaluate(`location.href`); at != url+"/"+name+"#play" {
			t.Errorf("/%s#play: wanted the address as it was, got %s", name, at)
		}
		log := p.stop()
		if strings.Contains(log, strings.Repeat("A", 54)) {
			t.Errorf("/%s#play: wanted the pass kept out of the log", name)
		}
		if strings.Contains(log, "Uncaught") {
			t.Errorf("/%s#play: wanted no error from the page's script, got %s", name, log)
		}
		return h, bar, seen, kept
	}
	asksOnce := func(t *testing.T, seen []asked) {
		t.Helper()
		if len(seen) != 1 || seen[0].Method != "POST" || seen[0].URL != relay+"/v2/play" || seen[0].Body != "" || seen[0].Headers["Authorization"] != "" {
			t.Errorf("wanted the relay asked for a pass once, POST /v2/play with nothing sent but its cookie, got %+v", seen)
		}
	}
	guest := func(t *testing.T, h handed, bar, said string) {
		t.Helper()
		if len(h.Env) != 0 {
			t.Errorf("wanted the game started as a guest, with no environment, got %v", h.Env)
		}
		if want := "Tab leaves the game." + said; bar != want {
			t.Errorf("wanted the bar to say %q, got %q", want, bar)
		}
	}
	const handleAlone, none = `{"local":{"handle":"tester"},"session":{},"cookie":""}`, `{"local":{},"session":{},"cookie":""}`
	const unreached = " | Playing as a guest: the arcade could not be reached."

	t.Run("signed in, a game that posts is handed the pass, the relay and what they use", func(t *testing.T) {
		h, bar, seen, kept := play(t, posting, "tester", aPlay)
		asksOnce(t, seen)
		if want := map[string]string{"TTY1_PLAY": aPass, "TTY1_RELAY": relay, "TTY1_USES": "cue=maple,felt=green,mark=none,title=none"}; !maps.Equal(h.Env, want) {
			t.Errorf("wanted the game handed %v and nothing else, got %v", want, h.Env)
		}
		if want := "Tab leaves the game. | Playing as tester."; bar != want {
			t.Errorf("wanted the bar to say %q, got %q", want, bar)
		}
		if kept != handleAlone {
			t.Errorf("wanted the browser to keep the handle alone, got %s", kept)
		}
	})

	// What the player uses is held to the shapes tty1 holds it to, and what is not in them is left out.
	for _, c := range []struct{ what, uses, want string }{
		{"by kind", `, "uses": {"felt": "blue", "cue": "maple", "title": "night-owl"}`, "cue=maple,felt=blue,title=night-owl"},
		{"none", `, "uses": {}`, ""},
		{"not sent", ``, ""},
		{"null", `, "uses": null`, ""},
		{"a list", `, "uses": ["maple"]`, ""},
		{"a word", `, "uses": "maple"`, ""},
		{"some of them no pair", `, "uses": {"cue": "maple,felt=blue", "Felt": "blue", "felt": "", "ball": null, "chalk": ["maple"], "rack": 7, "mark": "Spade", "table": "sand", "abcdefghijklmnopq": "sand", "title": "abcdefghijklmnopqrstuvwxy"}`, "table=sand"},
	} {
		t.Run("what they use, "+c.what, func(t *testing.T) {
			h, _, seen, _ := play(t, posting, "tester", json200(`{"token": "`+aPass+`", "handle": "tester"`+c.uses+`}`))
			asksOnce(t, seen)
			want := map[string]string{"TTY1_PLAY": aPass, "TTY1_RELAY": relay}
			if c.want != "" {
				want["TTY1_USES"] = c.want
			}
			if !maps.Equal(h.Env, want) {
				t.Errorf("wanted the game handed %v, got %v", want, h.Env)
			}
		})
	}

	t.Run("a handle changed since is the one kept", func(t *testing.T) {
		_, bar, _, kept := play(t, posting, "tester", json200(`{"token": "`+aPass+`", "handle": "renamed"}`))
		if want := "Tab leaves the game. | Playing as renamed."; bar != want {
			t.Errorf("wanted the bar to say %q, got %q", want, bar)
		}
		if want := `{"local":{"handle":"renamed"},"session":{},"cookie":""}`; kept != want {
			t.Errorf("wanted the browser to keep the new handle alone, got %s", kept)
		}
	})

	for _, c := range []struct{ what, token string }{
		{"too short", `"p1.` + strings.Repeat("A", 53) + "." + strings.Repeat("b", 43) + `"`},
		{"with a letter outside base64url", `"p1.` + strings.Repeat("A", 53) + "+." + strings.Repeat("b", 43) + `"`},
		{"with a line after it", `"` + aPass + `\n"`},
		{"of another version", `"p2.` + strings.Repeat("A", 54) + "." + strings.Repeat("b", 43) + `"`},
		{"that is no string", `["` + aPass + `"]`},
	} {
		t.Run("a pass "+c.what+" plays as a guest", func(t *testing.T) {
			h, bar, seen, _ := play(t, posting, "tester", json200(`{"token": `+c.token+`, "handle": "tester"}`))
			asksOnce(t, seen)
			guest(t, h, bar, unreached)
		})
	}

	t.Run("a handle not in a handle's shape plays as a guest", func(t *testing.T) {
		h, bar, seen, _ := play(t, posting, "tester", json200(`{"token": "`+aPass+`", "handle": "Tester<b>"}`))
		asksOnce(t, seen)
		guest(t, h, bar, unreached)
	})

	t.Run("a session that ended plays as a guest and forgets the handle", func(t *testing.T) {
		h, bar, seen, kept := play(t, posting, "tester", func(origin string) answered {
			return answered{Status: 401, Headers: cors(origin, map[string]string{"Content-Type": "application/json"}), Body: `{"error": "not signed in", "kind": "session"}`}
		})
		asksOnce(t, seen)
		guest(t, h, bar, " | Your sign-in has ended. Sign in again to keep your scores.")
		if kept != none {
			t.Errorf("wanted the handle forgotten, got %s", kept)
		}
	})

	t.Run("a relay that cannot be reached plays as a guest", func(t *testing.T) {
		h, bar, seen, kept := play(t, posting, "tester", func(string) answered { return answered{} })
		asksOnce(t, seen)
		guest(t, h, bar, unreached)
		if kept != handleAlone {
			t.Errorf("wanted the handle kept, got %s", kept)
		}
	})

	t.Run("a redirect is not followed", func(t *testing.T) {
		h, bar, seen, _ := play(t, posting, "tester", func(origin string) answered {
			return answered{Status: 307, Headers: cors(origin, map[string]string{"Location": relay + "/v2/play/elsewhere"})}
		})
		asksOnce(t, seen)
		guest(t, h, bar, unreached)
	})

	for _, c := range []struct{ what, name, handle string }{
		{"signed out, a game that posts", posting, ""},
		{"with a handle someone else kept, not in a handle's shape, a game that posts", posting, "Tester"},
	} {
		t.Run(c.what+" asks for no pass", func(t *testing.T) {
			h, bar, seen, _ := play(t, c.name, c.handle, aPlay)
			if len(seen) != 0 {
				t.Errorf("wanted the relay asked for the board and told of the start alone, got %+v too", seen)
			}
			guest(t, h, bar, "")
		})
	}

	// Beside Play, the page of a game that posts says who it will play as, by the handle /account
	// keeps, and points a guest to /account; any other page says nothing more. Neither asks the relay
	// for more than the day's board.
	const asGuest = "Play Playing as a guest. Sign in to keep your scores."
	for _, c := range []struct{ what, name, handle, want, links string }{
		{"signed out, a game that posts", posting, "", asGuest, `["/account"]`},
		{"with a handle not in a handle's shape, a game that posts", posting, "Tester", asGuest, `["/account"]`},
		{"signed in, a game that posts", posting, "tester", "Play Playing as tester.", `[]`},
	} {
		t.Run(c.what+" says beside Play who it plays as", func(t *testing.T) {
			p := open(t, url+"/plan")
			var seen []asked
			p.stand(func(a asked) answered {
				seen = append(seen, a)
				return answered{}
			})
			if c.handle != "" {
				p.evaluate(fmt.Sprintf(`localStorage.setItem("handle", %q), ""`, c.handle))
			}
			p.goTo(t, url+"/"+c.name)
			if got := p.evaluate(`document.querySelector(".offer").textContent`); got != c.want {
				t.Errorf("/%s: wanted beside Play %q, got %q", c.name, c.want, got)
			}
			if got := p.evaluate(`JSON.stringify([...document.querySelectorAll(".offer a")].map((a) => a.getAttribute("href")))`); got != c.links {
				t.Errorf("/%s: wanted the links beside Play %s, got %s", c.name, c.links, got)
			}
			if log := p.stop(); strings.Contains(log, "Uncaught") {
				t.Errorf("/%s: wanted no error from the page's script, got %s", c.name, log)
			}
			if len(seen) != 1 || seen[0].URL != relay+"/v2/board/"+c.name {
				t.Errorf("/%s: wanted the relay asked for the day's board alone, got %+v", c.name, seen)
			}
		})
	}
}

// The account page signs a player in at the relay, in its approved words, and keeps the handle
// alone in the browser: a new email picks a handle, a known one signs in, a reload is still signed
// in, Sign out signs out, and Delete account deletes only after the handle is typed and a new code
// signs that account in again. A browser that did not keep the cookie is told so. With no one
// signed in it asks the relay nothing until the form is sent, and it follows no redirect. In a
// headless Chrome, with a stand-in in place of the relay; it skips itself where there is no Chrome,
// and CI runs it by name and fails it if it skipped.
func TestTheAccountPageInABrowser(t *testing.T) {
	url, _ := served(t)
	p := open(t, url+"/plan")
	origin := p.evaluate(`location.origin`)
	const email = "player@example.invalid"
	ticket := strings.Repeat("t", 43)

	// The stand-in: a relay with one account, which keeps whether the browser is signed in.
	var seen []asked
	account, in, cookies := "", false, true
	refuse := func(status int, kind, words string) answered {
		return answered{Status: status, Headers: cors(origin, map[string]string{"Content-Type": "application/json"}), Body: fmt.Sprintf(`{"error": %q, "kind": %q}`, words, kind)}
	}
	ok := func(status int, body string) answered {
		return answered{Status: status, Headers: cors(origin, map[string]string{"Content-Type": "application/json"}), Body: body}
	}
	var odd func(asked) (answered, bool)
	p.stand(func(a asked) answered {
		if a.Method == "OPTIONS" {
			return preflight(origin)
		}
		seen = append(seen, a)
		if odd != nil {
			if r, ok := odd(a); ok {
				return r
			}
		}
		var body struct{ Email, Code, Ticket, Handle string }
		if a.Body != "" {
			if err := json.Unmarshal([]byte(a.Body), &body); err != nil || a.Headers["Content-Type"] != "application/json" {
				return refuse(400, "request", "the request is not the JSON sign-in reads")
			}
		}
		switch a.Method + " " + strings.TrimPrefix(a.URL, relay) {
		case "POST /v2/login":
			return answered{Status: 202, Headers: cors(origin, nil)}
		case "POST /v2/login/code":
			switch {
			case body.Email != email || body.Code != "123456":
				return refuse(400, "wrong-code", "that is not the code")
			case account == "":
				return ok(200, `{"ticket": "`+ticket+`"}`)
			}
			in = cookies
			return ok(200, `{"handle": "`+account+`"}`)
		case "POST /v2/account":
			if body.Ticket != ticket {
				return refuse(400, "no-ticket", "that sign-in ended; ask for a new code")
			}
			account, in = body.Handle, cookies
			return ok(201, `{"handle": "`+account+`"}`)
		case "GET /v2/whoami":
			if !in {
				return refuse(401, "session", "not signed in")
			}
			return ok(200, `{"handle": "`+account+`"}`)
		case "POST /v2/logout":
			in = false
			return answered{Status: 204, Headers: cors(origin, nil)}
		case "DELETE /v2/account":
			if !in {
				return refuse(401, "session", "not signed in")
			}
			account, in = "", false
			return answered{Status: 204, Headers: cors(origin, nil)}
		}
		return refuse(403, "browser", "sign-in is for the terminal")
	})

	said := func() string { return p.evaluate(`document.getElementById("said").textContent`) }
	// shows is what the page shows to do: the form's label, its field's type and its button, or
	// the buttons of someone signed in.
	shows := func() string {
		return p.evaluate(`(f => f.hidden ? [...document.querySelectorAll("#signed button")].map((b) => b.textContent).join(" / ") + (document.getElementById("signed").hidden ? " hidden" : "") : f.querySelector("label").textContent + " [" + f.querySelector("input").type + "] " + f.querySelector("button").textContent)(document.getElementById("ask"))`)
	}
	// send types value in the form and sends it, and waits for what is said to change.
	send := func(t *testing.T, value string) {
		t.Helper()
		before := said()
		p.evaluate(fmt.Sprintf(`document.getElementById("field").value = %q, document.getElementById("ask").requestSubmit(), ""`, value))
		if !p.until(fmt.Sprintf(`document.getElementById("said").textContent !== %q && !document.querySelector("#ask button").disabled`, before)) {
			t.Fatalf("sending %q: wanted the page to say something new within 30 seconds, still %q", value, before)
		}
	}
	press := func(t *testing.T, id string) {
		t.Helper()
		before := said()
		p.evaluate(fmt.Sprintf(`document.getElementById(%q).click(), ""`, id))
		if !p.until(fmt.Sprintf(`document.getElementById("said").textContent !== %q && !document.getElementById(%q).disabled`, before, id)) {
			t.Fatalf("pressing %s: wanted the page to say something new within 30 seconds, still %q", id, before)
		}
	}
	at := func(t *testing.T, step, wantSaid, wantShows string) {
		t.Helper()
		if got := said(); got != wantSaid {
			t.Errorf("%s: wanted the page to say %q, got %q", step, wantSaid, got)
		}
		if got := shows(); got != wantShows {
			t.Errorf("%s: wanted it to show %q, got %q", step, wantShows, got)
		}
	}
	wanted := func(t *testing.T, step string, want ...string) {
		t.Helper()
		var got []string
		for _, a := range seen {
			got = append(got, a.Method+" "+strings.TrimPrefix(a.URL, relay)+" "+a.Body)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: wanted the relay asked\n%q\ngot\n%q", step, want, got)
		}
		for _, a := range seen {
			if a.Headers["Authorization"] != "" {
				t.Errorf("%s: wanted no request to carry Authorization, got %+v", step, a)
			}
		}
		seen = nil
	}
	keeps := func(t *testing.T, step, want string) {
		t.Helper()
		if got := p.kept(); got != want {
			t.Errorf("%s: wanted the browser to keep %s, got %s", step, want, got)
		}
	}
	const nothing, signedIn = `{"local":{},"session":{},"cookie":""}`, `{"local":{"handle":"tester"},"session":{},"cookie":""}`
	sendEmail := fmt.Sprintf(`POST /v2/login {"email":%q}`, email)
	sendCode := fmt.Sprintf(`POST /v2/login/code {"email":%q,"code":"123456"}`, email)

	t.Run("with no one signed in, it asks the relay nothing", func(t *testing.T) {
		p.goTo(t, url+"/account")
		at(t, "a first visit", "", "Email [email] Send a code")
		time.Sleep(time.Second)
		p.evaluate(`""`)
		wanted(t, "a first visit")
		keeps(t, "a first visit", nothing)
	})

	t.Run("a new email picks a handle and is signed in", func(t *testing.T) {
		send(t, email)
		at(t, "the email sent", "A code is on its way to player@example.invalid. It is good for 10 minutes.", "Code [text] Sign in")
		send(t, "123457")
		at(t, "a wrong code", "That is not the code.", "Code [text] Sign in")
		send(t, "123456")
		at(t, "the code of a new email", "Pick a handle, the name other players see, and everyone sees on the day's boards: 3 to 16 lowercase letters and digits.", "Handle [text] Create account")
		send(t, "tester")
		at(t, "a handle picked", "Signed in as tester.", "Sign out / Delete account")
		wanted(t, "signing up", sendEmail,
			fmt.Sprintf(`POST /v2/login/code {"email":%q,"code":"123457"}`, email), sendCode,
			`POST /v2/account {"ticket":"`+ticket+`","handle":"tester"}`, "GET /v2/whoami ")
		keeps(t, "signed in", signedIn)
	})

	// The word of the link that brought a visitor to a game's page is in this page's address, and goes
	// with a new account. Anything but one word is not sent.
	t.Run("a new account says the word of the link", func(t *testing.T) {
		for query, src := range map[string]string{"?shared": `,"src":"shared"`, "?from=shared": "", "?Shared": "", "?abcdefghijklmnopq": ""} {
			p.evaluate(`localStorage.clear(), ""`)
			account, in, seen = "", false, nil
			p.goTo(t, url+"/account"+query)
			send(t, email)
			send(t, "123456")
			send(t, "tester")
			wanted(t, "signing up at /account"+query, sendEmail, sendCode, `POST /v2/account {"ticket":"`+ticket+`","handle":"tester"`+src+`}`, "GET /v2/whoami ")
			keeps(t, "signed up at /account"+query, signedIn)
		}
	})

	t.Run("a handle changed since is the one shown and kept", func(t *testing.T) {
		account = "renamed"
		p.goTo(t, url+"/account")
		if !p.until(`document.getElementById("said").textContent === "Signed in as renamed."`) {
			t.Errorf("wanted the page to say the new handle within 30 seconds, got %q", said())
		}
		wanted(t, "a handle changed", "GET /v2/whoami ")
		keeps(t, "a handle changed", `{"local":{"handle":"renamed"},"session":{},"cookie":""}`)
		account = "tester"
		p.evaluate(`localStorage.setItem("handle", "tester"), ""`)
	})

	t.Run("a reload is still signed in", func(t *testing.T) {
		p.goTo(t, url+"/account")
		at(t, "a reload", "Signed in as tester.", "Sign out / Delete account")
		for end := time.Now().Add(10 * time.Second); len(seen) == 0 && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			p.evaluate(`""`)
		}
		wanted(t, "a reload", "GET /v2/whoami ")
		at(t, "a reload, asked", "Signed in as tester.", "Sign out / Delete account")
	})

	t.Run("sign out, and sign in again", func(t *testing.T) {
		press(t, "out")
		at(t, "signed out", "Signed out.", "Email [email] Send a code")
		keeps(t, "signed out", nothing)
		send(t, email)
		send(t, "123456")
		at(t, "signed in again", "Signed in as tester.", "Sign out / Delete account")
		wanted(t, "signing out and in", "POST /v2/logout ", sendEmail, sendCode, "GET /v2/whoami ")
		keeps(t, "signed in again", signedIn)
	})

	t.Run("delete only once the handle is typed and a new code signs it in", func(t *testing.T) {
		const warning = "This deletes the account tester at once, with its scores, tickets and prizes. To make sure it is you, we mail you a new code first."
		press(t, "delete")
		at(t, "delete pressed", warning, "Type tester to go on: [text] Delete account")
		send(t, "testers")
		at(t, "another handle typed", "Signed in as tester.", "Sign out / Delete account")
		press(t, "delete")
		p.evaluate(`document.getElementById("field").value = "tester", document.getElementById("ask").requestSubmit(), ""`)
		if !p.until(`document.querySelector("#ask label").textContent === "Email"`) {
			t.Fatal("wanted the email asked for once the handle was typed")
		}
		at(t, "the handle typed", warning, "Email [email] Send a code")
		send(t, email)
		at(t, "the email sent to delete", "A code is on its way to player@example.invalid. It is good for 10 minutes.", "Code [text] Delete account")
		wanted(t, "nothing deleted yet", sendEmail)
		send(t, "123456")
		at(t, "deleted", "The account tester is deleted.", "Email [email] Send a code")
		wanted(t, "deleting", sendCode, "DELETE /v2/account ")
		keeps(t, "deleted", nothing)
	})

	t.Run("a browser that did not keep the sign-in is told so", func(t *testing.T) {
		account, cookies = "tester", false
		send(t, email)
		send(t, "123456")
		at(t, "a sign-in not kept", "Your browser did not keep the sign-in. If it blocks cookies, allow them for usr.games and try again.", "Email [email] Send a code")
		wanted(t, "a sign-in not kept", sendEmail, sendCode, "GET /v2/whoami ")
		keeps(t, "a sign-in not kept", nothing)
		cookies = true
	})

	// No answer, a redirect, which is not followed, and a reply that is none of the arcade's: each
	// is sign-in not answering, at every call, and changes nothing else the page shows.
	const silent = "The arcade's sign-in is not answering; try again later."
	none := func(path string) func(asked) (answered, bool) {
		return func(a asked) (answered, bool) {
			return answered{}, a.Method+" "+strings.TrimPrefix(a.URL, relay) == path
		}
	}
	again := func(t *testing.T) {
		t.Helper()
		p.evaluate(`document.getElementById("said").textContent = "before", ""`)
	}
	for _, c := range []struct {
		what  string
		reply func(asked) (answered, bool)
	}{
		{"no answer", none("POST /v2/login")},
		{"a redirect, not followed", func(a asked) (answered, bool) {
			return answered{Status: 307, Headers: cors(origin, map[string]string{"Location": relay + "/v2/elsewhere"})}, true
		}},
		{"a reply that is not JSON", func(a asked) (answered, bool) {
			return answered{Status: 504, Headers: cors(origin, map[string]string{"Content-Type": "text/html"}), Body: "<html><body>504 Gateway Time-out</body></html>"}, true
		}},
	} {
		t.Run("sending the email, "+c.what+" is sign-in not answering", func(t *testing.T) {
			odd = c.reply
			again(t)
			send(t, email)
			at(t, c.what, silent, "Email [email] Send a code")
			wanted(t, c.what, sendEmail)
			odd = nil
		})
	}

	t.Run("a code answered with none of the arcade's JSON is sign-in not answering", func(t *testing.T) {
		send(t, email)
		odd = func(a asked) (answered, bool) {
			return ok(200, `{"ok": true}`), strings.HasSuffix(a.URL, "/v2/login/code")
		}
		send(t, "123456")
		at(t, "a code answered oddly", silent, "Code [text] Sign in")
		wanted(t, "a code answered oddly", sendEmail, sendCode)
		odd = nil
	})

	t.Run("signed in with no answer from whoami, it says so and keeps the handle", func(t *testing.T) {
		odd = none("GET /v2/whoami")
		again(t)
		send(t, "123456")
		at(t, "whoami not answering", silent, "Sign out / Delete account")
		wanted(t, "whoami not answering", sendCode, "GET /v2/whoami ")
		keeps(t, "whoami not answering", signedIn)
	})

	t.Run("a visit with no answer from whoami says so", func(t *testing.T) {
		p.goTo(t, url+"/account")
		if !p.until(fmt.Sprintf(`document.getElementById("said").textContent === %q`, silent)) {
			t.Fatalf("a visit: wanted the page to say %q within 30 seconds, got %q", silent, said())
		}
		at(t, "a visit, whoami not answering", silent, "Sign out / Delete account")
		wanted(t, "a visit, whoami not answering", "GET /v2/whoami ")
		keeps(t, "a visit, whoami not answering", signedIn)
	})

	t.Run("signing out with no answer says so and stays signed in", func(t *testing.T) {
		odd = none("POST /v2/logout")
		again(t)
		press(t, "out")
		at(t, "sign out not answering", silent, "Sign out / Delete account")
		wanted(t, "sign out not answering", "POST /v2/logout ")
		keeps(t, "sign out not answering", signedIn)
		odd = nil
	})

	t.Run("deleting with no answer says so and stays signed in", func(t *testing.T) {
		press(t, "delete")
		p.evaluate(`document.getElementById("field").value = "tester", document.getElementById("ask").requestSubmit(), ""`)
		if !p.until(`document.querySelector("#ask label").textContent === "Email"`) {
			t.Fatal("wanted the email asked for once the handle was typed")
		}
		send(t, email)
		odd = none("DELETE /v2/account")
		send(t, "123456")
		at(t, "delete not answering", silent, "Sign out / Delete account")
		wanted(t, "delete not answering", sendEmail, sendCode, "DELETE /v2/account ")
		keeps(t, "delete not answering", signedIn)
		odd = nil
	})

	// Each field takes no more than the arcade reads, typed or set by a script, so that no body the
	// page sends is refused as a request the arcade cannot read: an email of 254 characters, a
	// code of 6, a handle of 16; the handle typed to delete is held to the account's own.
	t.Run("each field takes no more than the arcade reads", func(t *testing.T) {
		typed := func(t *testing.T, what string, most int, text string) {
			t.Helper()
			p.evaluate(`document.getElementById("field").value = "", document.getElementById("field").focus(), ""`)
			p.call("Input.insertText", map[string]any{"text": text}, &struct{}{})
			got := p.evaluate(`document.getElementById("field").maxLength + " " + document.getElementById("field").value.length`)
			want := fmt.Sprintf("%d %d", most, min(most, len(text)))
			if most < 0 {
				want = fmt.Sprintf("-1 %d", len(text))
			}
			if got != want {
				t.Errorf("%s: wanted the field's most and what it took of %d typed to be %s, got %s", what, len(text), want, got)
			}
		}
		p.evaluate(`localStorage.clear(), ""`)
		account = ""
		p.goTo(t, url+"/account")
		typed(t, "the email", 254, strings.Repeat("a", 300))
		send(t, strings.Repeat("a", 290)+"@example.invalid") // an email's shape, so the form sends it
		long := strings.Repeat("a", 254)
		wanted(t, "an email set too long", `POST /v2/login {"email":"`+long+`"}`)
		typed(t, "the code", 6, "12345678")
		send(t, "1234567")
		wanted(t, "a code set too long", `POST /v2/login/code {"email":"`+long+`","code":"123456"}`)

		p.goTo(t, url+"/account")
		send(t, email)
		send(t, "123456")
		typed(t, "the handle", 16, strings.Repeat("b", 20))
		send(t, "tester"+strings.Repeat("x", 14))
		at(t, "a handle set too long", "Signed in as testerxxxxxxxxxx.", "Sign out / Delete account")
		wanted(t, "a handle set too long", sendEmail, sendCode, `POST /v2/account {"ticket":"`+ticket+`","handle":"testerxxxxxxxxxx"}`, "GET /v2/whoami ")
		press(t, "delete")
		typed(t, "the handle typed to delete", -1, strings.Repeat("c", 20))
	})

	// A delete is armed only from the handle typed to confirm it on to the code. Delete pressed while
	// a sign-out, or a session found ended, is on its way, or a code that ended mid-delete, goes
	// back to the email with nothing armed, so the next sign-in signs in and deletes nothing.
	// Each starts from its own state: an account tester, the browser keeping its handle, and the
	// session good or ended.
	visit := func(t *testing.T, good bool) {
		t.Helper()
		account, in, cookies, odd, seen = "tester", good, true, nil, nil
		p.evaluate(`localStorage.setItem("handle", "tester"), ""`)
		p.goTo(t, url+"/account")
	}
	t.Run("Delete pressed while signing out leaves nothing armed", func(t *testing.T) {
		visit(t, true)
		for end := time.Now().Add(10 * time.Second); len(seen) == 0 && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			p.evaluate(`""`)
		}
		wanted(t, "a visit", "GET /v2/whoami ")
		p.evaluate(`document.getElementById("out").click(), document.getElementById("delete").click(), ""`)
		if !p.until(`document.getElementById("said").textContent === "Signed out."`) {
			t.Fatalf("wanted the page to say it signed out, got %q", said())
		}
		send(t, email)
		at(t, "the email sent after signing out", "A code is on its way to player@example.invalid. It is good for 10 minutes.", "Code [text] Sign in")
		send(t, "123456")
		at(t, "signed in again", "Signed in as tester.", "Sign out / Delete account")
		wanted(t, "nothing deleted", "POST /v2/logout ", sendEmail, sendCode, "GET /v2/whoami ")
	})

	t.Run("Delete pressed before a session is found ended leaves nothing armed", func(t *testing.T) {
		var added struct{ Identifier string }
		p.call("Page.enable", map[string]any{}, &struct{}{})
		p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `addEventListener("DOMContentLoaded", () => {
  document.getElementById("delete").click();
  window.pressed = document.getElementById("said").textContent;
});`}, &added)
		visit(t, false) // the session ended; the browser still has the handle
		p.call("Page.removeScriptToEvaluateOnNewDocument", map[string]any{"identifier": added.Identifier}, &struct{}{})
		if !p.until(`!document.getElementById("ask").hidden && document.querySelector("#ask label").textContent === "Email"`) {
			t.Fatalf("wanted the email asked for once the session was found ended, got %q", shows())
		}
		if got := p.evaluate(`window.pressed`); !strings.HasPrefix(got, "This deletes the account tester at once") {
			t.Fatalf("wanted Delete pressed before the session was found ended, the page said %q", got)
		}
		at(t, "a session found ended", "", "Email [email] Send a code")
		keeps(t, "a session found ended", nothing)
		send(t, email)
		at(t, "the email sent", "A code is on its way to player@example.invalid. It is good for 10 minutes.", "Code [text] Sign in")
		send(t, "123456")
		at(t, "signed in again", "Signed in as tester.", "Sign out / Delete account")
		wanted(t, "nothing deleted", "GET /v2/whoami ", sendEmail, sendCode, "GET /v2/whoami ")
	})

	t.Run("a code that ended mid-delete leaves nothing armed", func(t *testing.T) {
		visit(t, true)
		for end := time.Now().Add(10 * time.Second); len(seen) == 0 && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			p.evaluate(`""`)
		}
		wanted(t, "a visit", "GET /v2/whoami ")
		press(t, "delete")
		p.evaluate(`document.getElementById("field").value = "tester", document.getElementById("ask").requestSubmit(), ""`)
		if !p.until(`document.querySelector("#ask label").textContent === "Email"`) {
			t.Fatal("wanted the email asked for once the handle was typed")
		}
		send(t, email)
		at(t, "the email sent to delete", "A code is on its way to player@example.invalid. It is good for 10 minutes.", "Code [text] Delete account")
		odd = func(a asked) (answered, bool) {
			return refuse(400, "no-code", "no code is waiting for that email, or it ended; ask for a new one"), strings.HasSuffix(a.URL, "/v2/login/code")
		}
		send(t, "123456")
		odd = nil
		at(t, "the code ended", "No code is waiting for that email, or it ended; ask for a new one.", "Email [email] Send a code")
		send(t, email)
		at(t, "the email sent again", "A code is on its way to player@example.invalid. It is good for 10 minutes.", "Code [text] Sign in")
		send(t, "123456")
		at(t, "signed in again", "Signed in as tester.", "Sign out / Delete account")
		wanted(t, "nothing deleted", sendEmail, sendCode, sendEmail, sendCode, "GET /v2/whoami ")
	})

	t.Run("a browser without AbortSignal.timeout is told sign-in is not answering", func(t *testing.T) {
		var added struct{ Identifier string }
		p.call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `delete AbortSignal.timeout;`}, &added)
		p.evaluate(`localStorage.clear(), ""`)
		p.goTo(t, url+"/account")
		p.call("Page.removeScriptToEvaluateOnNewDocument", map[string]any{"identifier": added.Identifier}, &struct{}{})
		if got := p.evaluate(`typeof AbortSignal.timeout`); got != "undefined" {
			t.Fatalf("wanted a browser without AbortSignal.timeout, got %s", got)
		}
		send(t, email)
		at(t, "no AbortSignal.timeout", silent, "Email [email] Send a code")
		wanted(t, "no AbortSignal.timeout")
	})

	if log := p.stop(); strings.Contains(log, "Uncaught") {
		t.Errorf("wanted no error from the page's script, got %s", log)
	}
}
