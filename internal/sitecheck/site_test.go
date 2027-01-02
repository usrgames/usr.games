// Package sitecheck holds the tests of the finished site in ../../site: what is served, as it
// is served. It has no code of its own. The tests of how the pages and the drawings are made
// are beside what makes them, in internal/sitepages and internal/brand.
package sitecheck

import (
	"bytes"
	"cmp"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/usrgames/usr.games/internal/brand"
	"github.com/usrgames/usr.games/internal/games"
	"github.com/usrgames/usr.games/internal/plan"
)

var site = filepath.Join("..", "..", "site")

// pages are the HTML files of the site, by their paths in site/.
var pages = func() []string {
	var found []string
	err := filepath.WalkDir(site, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && d.Name() == "media":
			return filepath.SkipDir
		case !d.IsDir() && filepath.Ext(path) == ".html":
			rel, err := filepath.Rel(site, path)
			if err != nil {
				return err
			}
			found = append(found, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		panic(err)
	}
	return found
}()

// read returns the text of a file of the repository, given its path from the root.
func read(t *testing.T, path ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{"..", ".."}, path...)...))
	if err != nil {
		t.Fatalf("unable to read %s: %v", filepath.Join(path...), err)
	}
	return string(b)
}

func list(t *testing.T) []games.Game {
	t.Helper()
	gs, err := games.Load(filepath.Join("..", "..", "games.json"))
	if err != nil {
		t.Fatal(err)
	}
	return gs
}

// metas returns the content of every <meta name="name"> tag of a page.
func metas(page, name string) []string {
	re := regexp.MustCompile(`<meta\s+name="` + regexp.QuoteMeta(name) + `"\s+content="([^"]*)"\s*>`)
	var out []string
	for _, m := range re.FindAllStringSubmatch(page, -1) {
		out = append(out, m[1])
	}
	return out
}

// The tests below go over every page that is found. This one fails if a page was not.
func TestTheSiteHasItsPages(t *testing.T) {
	want := []string{"index.html", "404.html", "terminals.html", "plan.html", "privacy.html", "terms.html", "account.html"}
	for _, g := range games.Rows(list(t)) {
		want = append(want, g.Name+".html")
	}
	for _, m := range games.Tools {
		want = append(want, m+".html")
	}
	for _, name := range want {
		if !slices.Contains(pages, name) {
			t.Errorf("wanted %s among the pages of the site, got %v", name, pages)
		}
	}
}

// `go install usr.games/tty1@latest` asks https://usr.games/tty1?go-get=1 where the code is,
// and reads the answer whatever its status. For a sub-path, or a name that is not a page, the
// answer is the not-found page. So every page carries one go-import tag for every module the
// site answers for, and the command picks the one whose prefix fits. A module's own page also
// says where its source can be read. tty1 is the only one: the games' and the arcade's source is
// private (#33).
func TestEveryPageCarriesTheTagsTheGoCommandReads(t *testing.T) {
	modules := games.GoModules
	var want []string
	for _, m := range modules {
		want = append(want, fmt.Sprintf("usr.games/%s git https://github.com/usrgames/%s", m, m))
	}
	for _, name := range pages {
		page := read(t, "site", name)
		if got := metas(page, "go-import"); !slices.Equal(got, want) {
			t.Errorf("%s: wanted the go-import tags %q, got %q", name, want, got)
		}

		var source []string
		if m := strings.TrimSuffix(name, ".html"); slices.Contains(modules, m) {
			repo := "https://github.com/usrgames/" + m
			source = []string{fmt.Sprintf("usr.games/%s %s %s/tree/main{/dir} %s/blob/main{/dir}/{file}#L{line}", m, repo, repo, repo)}
		}
		if got := metas(page, "go-source"); !slices.Equal(got, source) {
			t.Errorf("%s: wanted the go-source tags %q, got %q", name, source, got)
		}
	}
}

// A page offers `go install` only of a module the site answers the go command for. For a game
// or the arcade the command would fail, since their source is private (#33).
func TestAPageOffersGoInstallOnlyOfWhatTheSiteAnswersFor(t *testing.T) {
	install := regexp.MustCompile(`go install (\S+?)(@|<|\s)`)
	for _, name := range pages {
		for _, m := range install.FindAllStringSubmatch(read(t, "site", name), -1) {
			module, ok := strings.CutPrefix(m[1], "usr.games/")
			if !ok || !slices.Contains(games.GoModules, module) {
				t.Errorf("%s: offers go install %s, which the site does not answer the go command for", name, m[1])
			}
		}
	}
}

// The go command reads the head with a restricted parser and the reference asks for the tags
// early, before any CSS or script.
func TestTheTagsComeBeforeAnythingTheParserMightStopAt(t *testing.T) {
	for _, name := range pages {
		page := read(t, "site", name)
		limit := len(page)
		for _, marker := range []string{"<link", "<style", "<script", "<body"} {
			if i := strings.Index(page, marker); i >= 0 {
				limit = min(limit, i)
			}
		}
		if i := strings.LastIndex(page, `name="go-import"`); i < 0 || i > limit {
			t.Errorf("%s: wanted every go-import tag before the first link, style, script or body (at %d), found one at %d", name, limit, i)
		}
	}
}

// A module's page is a flat file, site/tty1.html. As a folder with an index.html, Cloudflare
// would answer usr.games/tty1?go-get=1 with a redirect to add the slash.
func TestAModulesPageIsAFlatFile(t *testing.T) {
	for _, m := range games.GoModules {
		if _, err := os.Stat(filepath.Join(site, m, "index.html")); err == nil {
			t.Errorf("wanted site/%s.html and no site/%s/index.html", m, m)
		}
	}
}

// wrangler.jsonc tells Cloudflare which folder to serve and what to send for a path with no
// file. Without the 404 page a request for usr.games/tty1/internal/cli?go-get=1 would get an empty
// 404 with no tags. Cloudflare builds every pull request branch with `wrangler preview`, which
// stops with an error unless the file has a previews block, even an empty one. The file must
// stay plain JSON, with no comments, for this test to read it.
func TestCloudflareServesTheSiteFolderWithItsNotFoundPage(t *testing.T) {
	var cfg struct {
		Name   string `json:"name"`
		Assets struct {
			Directory string `json:"directory"`
			NotFound  string `json:"not_found_handling"`
		} `json:"assets"`
		Previews    map[string]any `json:"previews"`
		WorkersDev  *bool          `json:"workers_dev"`
		PreviewURLs *bool          `json:"preview_urls"`
		Routes      []struct {
			Pattern      string `json:"pattern"`
			CustomDomain bool   `json:"custom_domain"`
		} `json:"routes"`
	}
	if err := json.Unmarshal([]byte(read(t, "wrangler.jsonc")), &cfg); err != nil {
		t.Fatalf("wanted wrangler.jsonc to be plain JSON, got %v", err)
	}
	if cfg.Name == "" {
		t.Errorf("wanted the Worker to have a name")
	}
	if got := filepath.Clean(cfg.Assets.Directory); got != "site" {
		t.Errorf("wanted the served directory to be site, got %q", cfg.Assets.Directory)
	}
	if cfg.Previews == nil {
		t.Errorf(`wanted a "previews" block (it may be empty), without which Cloudflare's builds of pull request branches fail`)
	}
	// The site is served at usr.games, its custom domain, which each deploy keeps attached, and
	// nowhere else: on its own address Cloudflare would serve it under the account's name, so
	// that stays off. Previews are a separate switch.
	if len(cfg.Routes) != 1 || cfg.Routes[0].Pattern != "usr.games" || !cfg.Routes[0].CustomDomain {
		t.Errorf(`wanted the one route {"pattern": "usr.games", "custom_domain": true}, got %+v`, cfg.Routes)
	}
	if cfg.WorkersDev == nil || *cfg.WorkersDev {
		t.Errorf(`wanted "workers_dev": false, so the site has no address under the account's name`)
	}
	if cfg.PreviewURLs == nil || !*cfg.PreviewURLs {
		t.Errorf(`wanted "preview_urls": true, so each pull request still gets a preview`)
	}
	if cfg.Assets.NotFound != "404-page" {
		t.Errorf(`wanted not_found_handling "404-page", so unknown paths get 404.html, got %q`, cfg.Assets.NotFound)
	}
}

// contact is the one address the site gives, and fenced is how a page must write it.
const (
	contact = "hello@usr.games"
	fenced  = "<!--email_off-->" + contact + "<!--/email_off-->"
)

func TestPagesAreSelfContainedAndPlain(t *testing.T) {
	email := regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.-]+`)
	for _, name := range pages {
		page := read(t, "site", name)
		for _, want := range []string{`<html lang="`, `<meta name="viewport"`, `<meta charset="utf-8">`, `<main id="main"`, `<h1`} {
			if !strings.Contains(page, want) {
				t.Errorf("%s: wanted %s", name, want)
			}
		}
		if m := regexp.MustCompile(`<title>([^<]+)</title>`).FindStringSubmatch(page); m == nil || strings.TrimSpace(m[1]) == "" {
			t.Errorf("%s: wanted a title", name)
		}
		if got := metas(page, "description"); len(got) != 1 || got[0] == "" {
			t.Errorf("%s: wanted one description, got %q", name, got)
		}
		// html/template writes this in place of a value it will not print.
		if strings.Contains(page, "ZgotmplZ") {
			t.Errorf("%s: a value was refused by the template and is missing from the page", name)
		}
		// Cloudflare rewrites an email address it finds in a page into a script that prints it.
		// The notices' contact is fenced by the two comments that tell it not to.
		if m := email.FindString(strings.ReplaceAll(page, fenced, "")); m != "" {
			t.Errorf("%s: wanted no email address but the fenced contact, found %q", name, m)
		}
	}
}

// A page runs at most one script of the site's, and one more, os.js, where it holds the line that
// installs tty1 for the visitor's own system. Nothing is written inside a page, so that what runs
// is a file anyone can read: floor.js on the front page, which asks no one for anything; play.js on
// a page that plays its game, which loads the game and glonk's player from this site alone, when
// asked, asks the relay for the day's board and tells it of a play, and for a game whose page posts
// its runs asks it for a pass; and account.js on /account, which signs a player in at the relay.
// Those two ask the relay alone, write text and never markup, leave the session's cookie to the
// browser, log nothing, and keep the handle, and nothing else, in the browser's storage. None of
// them writes a style into the page, which the policy's style-src 'self' would refuse.
func TestTheScriptsAreTheListingAndPlay(t *testing.T) {
	for _, name := range pages {
		page := read(t, "site", name)
		var tag string
		switch {
		case name == "index.html":
			tag = `<script src="/floor.js" defer></script>`
		case name == "account.html":
			tag = `<script src="/account.js" defer></script>`
		case plays(page):
			tag = `<script src="/play.js" defer></script>`
		}
		want := map[bool]int{true: 1, false: 0}[tag != ""]
		// Not deferred, and before the stylesheet: the page is marked before any of it is drawn.
		if strings.Contains(page, `class="unix"`) {
			want++
			if system, style := strings.Index(page, `<script src="/os.js"></script>`), strings.Index(page, `<link rel="stylesheet"`); system < 0 || system > style {
				t.Errorf("%s: holds a line for each system, so wanted os.js before its stylesheet", name)
			}
		}
		if got := strings.Count(strings.ToLower(page), "<script"); got != want || (tag != "" && strings.Count(page, tag) != 1) {
			t.Errorf("%s: wanted %d scripts, %s among them, found %d", name, want, tag, got)
		}
		if regexp.MustCompile(`(?i)\son[a-z]+="`).MatchString(page) {
			t.Errorf("%s: wanted no script written into a tag", name)
		}
	}
	_, version := player(t)
	stored := regexp.MustCompile(`localStorage\b`)
	theHandle := regexp.MustCompile(`localStorage\.(?:getItem|setItem|removeItem)\("handle"`)
	for _, file := range []string{"os.js", "floor.js", "play.js", "account.js", filepath.Join("play", "glonk", version, "glonk.js")} {
		script := read(t, "site", file)
		asks := []string{"XMLHttpRequest", "import(", "sendBeacon", "WebSocket", "eval(", "Function("}
		switch file {
		case "os.js":
			asks = append(asks, "fetch(", "://", "localStorage", "sessionStorage", "indexedDB", "cookie")
		case "floor.js":
			asks = append(asks, "fetch(", "://")
		case "play.js", "account.js":
			// The relay, and nothing else: each call is to an address of its sign-in. play.js also
			// writes a game's own address, in a result and an invite to copy, and calls nothing there.
			named := []string{`const relay = "https://relay.usr.games";`}
			if file == "play.js" {
				named = append(named, `const home = "https://usr.games/" + name;`)
			}
			for _, n := range named {
				if strings.Count(script, "://") != len(named) || !strings.Contains(script, n) {
					t.Errorf(`%s: wanted it to name %d other addresses, one as %s`, file, len(named), n)
				}
			}
			if calls := strings.Count(script, "fetch("); calls == 0 || calls != strings.Count(script, `fetch(relay + "/v2/`) {
				t.Errorf(`%s: wanted it to call the relay's sign-in alone, fetch(relay + "/v2/..."), got %d calls`, file, calls)
			}
			for _, w := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "document.cookie", "sessionStorage", "indexedDB", "console.", "favourites"} {
				if strings.Contains(script, w) {
					t.Errorf("%s: wanted it to write text, never markup, log nothing, and keep nothing but the handle, found %q", file, w)
				}
			}
			if n, h := len(stored.FindAllString(script, -1)), len(theHandle.FindAllString(script, -1)); n == 0 || n != h {
				t.Errorf(`%s: wanted it to keep the handle alone in the browser's storage, as localStorage's "handle", found %d uses of localStorage and %d of the handle`, file, n, h)
			}
		default:
			asks = append(asks, "://") // glonk.js fetches the game it is given, from this site
		}
		for _, a := range asks {
			if strings.Contains(script, a) {
				t.Errorf("%s: wanted it to ask no other site for anything, found %q", file, a)
			}
		}
		for _, s := range []string{`setAttribute("style"`, "cssText", `createElement("style")`, "innerHTML"} {
			if strings.Contains(script, s) {
				t.Errorf("%s: wanted no style written into the page, which the policy refuses, found %q", file, s)
			}
		}
	}
}

// A guest's page asks the relay for the day's board and tells it of a play, each with no cookie, and
// nothing else: play.js asks for a pass, with the cookie, only on the page of a game that posts its
// runs, and only where /account left the hint, and account.js asks nothing on its own without the
// hint. TestAPassInAPage and TestTheDaysBoardInAPage play it in a browser.
func TestAGuestsPageSendsNoCookie(t *testing.T) {
	play := read(t, "site", "play.js")
	if !strings.Contains(play, `if (posts === undefined || !hint()) return { env: {}, said: "" };`) {
		t.Error("play.js: wanted it to ask the relay for a pass only for a game whose page posts, and only with the hint")
	}
	for _, c := range []struct{ to, carries string }{{"play", "include"}, {"count", "omit"}, {"board/", "omit"}} {
		_, call, _ := strings.Cut(play, `fetch(relay + "/v2/`+c.to+`"`)
		call, _, _ = strings.Cut(call, "signal:")
		if strings.Count(call, "credentials:") != 1 || !strings.Contains(call, `credentials: "`+c.carries+`"`) {
			t.Errorf(`play.js: wanted its one call to /v2/%s to say credentials: "%s"`, c.to, c.carries)
		}
	}
	if n := strings.Count(play, "fetch("); n != 3 {
		t.Errorf("play.js: wanted three calls, a pass, a count and a board, got %d", n)
	}
	if !strings.Contains(read(t, "site", "account.js"), `if (!was) return ask("email", false);`) {
		t.Error("account.js: wanted it to ask the relay nothing on its own without the hint")
	}
}

// A game whose page posts its runs asks the relay for a pass there, and hands it to the game. A row
// without posts stays a guest in its page.
func TestOnlyAGameWhosePageMayPostAsksForAPass(t *testing.T) {
	for _, g := range games.Rows(list(t)) {
		page := read(t, "site", g.Name+".html")
		if has := strings.Contains(page, " data-posts "); has != (g.Posts && plays(page)) {
			t.Errorf("%s.html: wanted data-posts on its screen only for a game that posts and plays in its page, got %t", g.Name, has)
		}
	}
}

// The account page says the words approved for it, and no others: its own, the line a browser
// without scripts shows, and those account.js says at each step, which TestTheAccountPageInABrowser
// reads as they show.
func TestTheAccountPageSaysTheApprovedWords(t *testing.T) {
	page := read(t, "site", "account.html")
	_, main, _ := strings.Cut(page, `<main id="main" class="doc">`)
	main, _, _ = strings.Cut(main, "</main>")
	text := strings.Join(strings.Fields(html.UnescapeString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(main, " "))), " ")
	want := "Your account. Sign in to keep your scores on the day's boards. There is no password: we mail you a code. " +
		"Signing in here needs scripts. In a terminal, tty1 login signs you in. " +
		"Email Send a code Sign out Delete account " +
		"Accounts are for people 13 and over. The house rules apply, and the privacy page says what we keep."
	if text != want {
		t.Errorf("account.html: wanted its words\n%s\ngot\n%s", want, text)
	}
	if got := metas(page, "description"); len(got) != 1 || html.UnescapeString(got[0]) != "Sign in to keep your scores on the day's boards. There is no password: we mail you a code." {
		t.Errorf("account.html: wanted its description its about line, got %q", got)
	}
}

// Every page's foot links /account, after the plan.
func TestEveryPageLinksTheAccountPage(t *testing.T) {
	for _, name := range pages {
		if !strings.Contains(read(t, "site", name), `<a href="/plan">plan</a><a href="/account">account</a>`) {
			t.Errorf("%s: wanted its foot to link /account after the plan", name)
		}
	}
}

// A page that plays its game names the game's build, its wasm_exec.js and glonk's player, and
// each has to be a file of the site, at the address that carries its version. Each game is a
// program of its own, started with the one argument wasm_exec.js gives it, since a game given any
// other exits: so play.js hands it no argument, and a page plays no game of a program that holds
// several, which would need its name.
func TestAPageThatPlaysNamesFilesOfTheSite(t *testing.T) {
	found := 0
	data := regexp.MustCompile(` data-(game|exec|player|open)="([^"]*)"`)
	entries := map[string]games.Game{}
	for _, g := range list(t) {
		entries[g.Name] = g
	}
	if strings.Contains(read(t, "site", "play.js"), "argv") {
		t.Error("play.js: wanted it to leave the game's argument as wasm_exec.js gives it, and to name no argv")
	}
	for _, name := range pages {
		page := read(t, "site", name)
		if !plays(page) {
			continue
		}
		found++
		got := map[string]string{}
		for _, m := range data.FindAllStringSubmatch(page, -1) {
			got[m[1]] = m[2]
		}
		g, ok := entries[strings.TrimSuffix(name, ".html")]
		if !ok || len(games.RowsOf(list(t), g.Name)) != 0 {
			t.Errorf("%s: plays, and is the page of no game of games.json", name)
			continue
		}
		if g.Program != g.Name || got["open"] != "" || !strings.HasPrefix(got["game"], "/play/"+g.Name+"/") || !strings.HasSuffix(got["game"], "/"+g.Name+".wasm.gz") {
			t.Errorf("%s: wanted %s's own build, opened at nothing, got %s's build %q opened at %q", name, g.Name, g.Program, got["game"], got["open"])
		}
		if !regexp.MustCompile(` data-cols="[0-9]+" data-rows="[0-9]+"`).MatchString(page) {
			t.Errorf("%s: wanted the size the game plays at, data-cols and data-rows", name)
		}
		_, version := player(t)
		if got["player"] != "/play/glonk/"+version+"/" {
			t.Errorf("%s: wanted the player /play/glonk/%s/, got %q", name, version, got["player"])
		}
		for _, path := range []string{got["game"], got["exec"], got["player"] + "glonk.js"} {
			if !strings.HasPrefix(path, "/play/") {
				t.Errorf("%s: wanted %q under /play/", name, path)
				continue
			}
			if _, err := os.Stat(filepath.Join(site, filepath.FromSlash(path))); err != nil {
				t.Errorf("%s: wanted %q to be a file of the site, got %v", name, path, err)
			}
		}
	}
	if found == 0 {
		t.Error("wanted at least one page that plays its game")
	}
}

// Every page names the three icons, which internal/brand draws: one for browsers that take an
// SVG, one for those that do not, and one for a phone's home screen.
func TestEveryPageLinksTheIcons(t *testing.T) {
	for _, name := range pages {
		page := read(t, "site", name)
		for _, link := range []string{
			`<link rel="icon" href="/favicon.ico" sizes="32x32">`,
			`<link rel="icon" href="/favicon.svg" type="image/svg+xml">`,
			`<link rel="apple-touch-icon" href="/apple-touch-icon.png">`,
		} {
			if !strings.Contains(page, link) {
				t.Errorf("%s: wanted %s", name, link)
			}
		}
	}
}

// What a chat or a social site shows beside a link to usr.games or to a game comes from these
// tags: the page's own title and description, and a picture, the front page's card or the game's
// still, whose size is stated so that a chat can lay it out before it has it. The page and the
// picture are named by their full addresses, which the test for local links does not follow, so
// it is checked here that the picture is a file of the site, of that size.
func TestALinkToTheFrontPageOrAGameShowsACard(t *testing.T) {
	type card struct{ at, picture, alt string }
	cards := []card{{"", "card.png", "The sign #!/usr/games in green cells on a dark screen, and under it: an arcade in your terminal. free play."}}
	for _, g := range games.Rows(list(t)) {
		cards = append(cards, card{g.Name, "media/" + g.Name + "/" + g.Name + ".png", g.Recording})
	}
	for _, c := range cards {
		name := cmp.Or(c.at, "index") + ".html"
		page := read(t, "site", name)
		title := regexp.MustCompile(`<title>([^<]*)</title>`).FindStringSubmatch(page)
		text := metas(page, "description")
		if title == nil || len(text) != 1 {
			t.Errorf("%s: wanted one title and one description", name)
			continue
		}
		size, err := png.DecodeConfig(strings.NewReader(read(t, "site", c.picture)))
		if err != nil {
			t.Errorf("%s: wanted the picture of its card, %s, to be a PNG, got %v", name, c.picture, err)
			continue
		}
		for _, tag := range [][2]string{
			{`property="og:type"`, "website"},
			{`property="og:url"`, "https://usr.games/" + c.at},
			{`property="og:title"`, html.UnescapeString(title[1])},
			{`property="og:description"`, html.UnescapeString(text[0])},
			{`property="og:image"`, "https://usr.games/" + c.picture},
			{`property="og:image:width"`, strconv.Itoa(size.Width)},
			{`property="og:image:height"`, strconv.Itoa(size.Height)},
			{`property="og:image:alt"`, c.alt},
			{`name="twitter:card"`, "summary_large_image"},
		} {
			got := regexp.MustCompile(`<meta `+tag[0]+` content="([^"]*)">`).FindAllStringSubmatch(page, -1)
			if len(got) != 1 || html.UnescapeString(got[0][1]) != tag[1] {
				t.Errorf("%s: wanted one <meta %s> saying %q, got %q", name, tag[0], tag[1], got)
			}
		}
	}
}

// headers returns the header lines of one block of site/_headers, by the address pattern that
// opens the block.
func headers(t *testing.T, pattern string) map[string]string {
	t.Helper()
	out := rule(t, pattern)
	if len(out) == 0 {
		t.Fatalf("_headers: wanted headers for %s", pattern)
	}
	return out
}

// rule returns the headers _headers gives a pattern, none if it has no rule for it. A header the
// rule takes off, written "! Name", is the key "! Name".
func rule(t *testing.T, pattern string) map[string]string {
	t.Helper()
	out, in := map[string]string{}, false
	for _, line := range strings.Split(read(t, "site", "_headers"), "\n") {
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case !strings.HasPrefix(line, " "):
			in = line == pattern
		case in && strings.HasPrefix(strings.TrimSpace(line), "! "):
			out[strings.TrimSpace(line)] = ""
		case in:
			name, value, ok := strings.Cut(strings.TrimSpace(line), ": ")
			if !ok {
				t.Fatalf("_headers: wanted \"Name: value\", got %q", line)
			}
			out[name] = value
		}
	}
	return out
}

// plays says whether a page plays its game: play.js starts it from the screen's data.
func plays(page string) bool { return strings.Contains(page, ` data-game="`) }

// account is the policy of /account: the site's, and the relay, by https, to sign in at.
func account(site string) string {
	return strings.Replace(site, "connect-src 'self'", "connect-src 'self' https://relay.usr.games", 1)
}

// overTheNet returns the policy of the page of a game: the game's policy, and the studio's relay,
// which every such page asks for the day's board. rustwake's page holds its co-op room
// open as a socket, which a policy names by wss apart from https. A socket leaves Cloudflare's cookie
// in a guest's browser, and /privacy names rustwake alone for it, three times: a second game here is
// named there too.
func overTheNet(game, name string) string {
	relay := "https://relay.usr.games"
	if name == "rustwake" {
		relay += " wss://relay.usr.games"
	}
	return strings.Replace(game, "connect-src 'self'", "connect-src 'self' "+relay, 1)
}

// The browser is told what a page may load, and refuses the rest. So the policy has to allow
// every kind of thing the pages do load, the pages may hold nothing a policy without
// 'unsafe-inline' refuses, and the policy may not be loosened to make a page work.
func TestThePolicyAllowsWhatThePagesLoad(t *testing.T) {
	all := headers(t, "/*")
	policy := map[string][]string{}
	for _, d := range strings.Split(all["Content-Security-Policy"], ";") {
		if f := strings.Fields(d); len(f) > 0 {
			policy[f[0]] = f[1:]
		}
	}
	if got := policy["default-src"]; !slices.Equal(got, []string{"'none'"}) {
		t.Errorf("_headers: wanted default-src 'none', so that what is not named is refused, got %q", got)
	}
	for name, sources := range policy {
		for _, s := range sources {
			if strings.HasPrefix(s, "'unsafe-") || s == "*" || s == "https:" || s == "data:" {
				t.Errorf("_headers: wanted %s to name its sources, got %s", name, s)
			}
		}
	}
	// The visit counter: Cloudflare's script, added at the edge, which reports to this site.
	if !slices.Contains(policy["script-src"], "https://static.cloudflareinsights.com/beacon.min.js/") || !slices.Contains(policy["connect-src"], "'self'") {
		t.Errorf("_headers: wanted Cloudflare's analytics script allowed, and its report to this site")
	}
	if all["X-Content-Type-Options"] != "nosniff" || all["Referrer-Policy"] == "" {
		t.Errorf("_headers: wanted X-Content-Type-Options: nosniff and a Referrer-Policy on every address, got %v", all)
	}
	// Only a preview is kept out of search engines; a rule for every address would hide the site.
	if _, hidden := all["X-Robots-Tag"]; hidden || headers(t, "https://:preview.:account.workers.dev/*")["X-Robots-Tag"] != "noindex" {
		t.Errorf("_headers: wanted X-Robots-Tag: noindex on workers.dev addresses and on no other")
	}

	// A page that plays takes the policy off and sets it again with one word more, so that the
	// browser compiles the game's WebAssembly, and the relay (overTheNet). /account, which signs a
	// player in at the relay, sets it again with the relay alone. No other page has a rule of its own.
	game := strings.Replace(all["Content-Security-Policy"], "script-src 'self' ", "script-src 'self' 'wasm-unsafe-eval' ", 1)
	for _, name := range pages {
		path := "/" + strings.TrimSuffix(name, ".html")
		got := rule(t, path)
		switch {
		case plays(read(t, "site", name)):
			want := overTheNet(game, strings.TrimSuffix(name, ".html"))
			if _, off := got["! Content-Security-Policy"]; !off || got["Content-Security-Policy"] != want || len(got) != 2 {
				t.Errorf("_headers: %s plays its game, so wanted it to take the policy off and set it again with 'wasm-unsafe-eval' and the relay and nothing else, got %v", path, got)
			}
		case path == "/account":
			if _, off := got["! Content-Security-Policy"]; !off || got["Content-Security-Policy"] != account(all["Content-Security-Policy"]) || len(got) != 2 {
				t.Errorf("_headers: /account signs a player in at the relay, so wanted it to take the policy off and set it again with the relay by https and nothing else, got %v", got)
			}
		case len(got) != 0 && path != "/install.sh":
			t.Errorf("_headers: %s does not play a game, so wanted no rule of its own, got %v", path, got)
		}
	}
	if got := headers(t, "/play/*")["Cache-Control"]; got != "public, max-age=31536000, immutable" {
		t.Errorf("_headers: wanted /play/*, whose addresses carry a version, kept for good, got %q", got)
	}

	loads := map[string]*regexp.Regexp{
		"script-src": regexp.MustCompile(`<script\b[^>]*\bsrc="`),
		"style-src":  regexp.MustCompile(`<link\b[^>]*\brel="stylesheet"`),
		"img-src":    regexp.MustCompile(`<img\b|<link\b[^>]*\brel="(?:icon|apple-touch-icon)"`),
		"font-src":   regexp.MustCompile(`<link\b[^>]*\bas="font"`),
	}
	refused := map[string]*regexp.Regexp{
		"a script written in the page": regexp.MustCompile(`<script(?:\s[^>]*)?>\s*[^<\s]`),
		"a style block":                regexp.MustCompile(`<style\b`),
		"a style attribute":            regexp.MustCompile(`<[^>]*\sstyle="`),
		"an event handler":             regexp.MustCompile(`<[^>]*\son[a-z]+="`),
		"a frame":                      regexp.MustCompile(`<i?frame\b|<object\b|<embed\b`),
	}
	for _, name := range pages {
		page := read(t, "site", name)
		// /account holds the site's one form, for its script to send: with no action, and no field
		// named, a form sends nothing by itself, and form-action 'none' stops it anyway.
		forms := regexp.MustCompile(`<form\b[^>]*>`).FindAllString(page, -1)
		switch {
		case name != "account.html" && len(forms) != 0:
			t.Errorf("%s: wanted no form, found %s", name, forms[0])
		case name == "account.html" && (len(forms) != 1 || strings.Contains(forms[0], "action=") || strings.Contains(forms[0], "method=") || regexp.MustCompile(`<(?:input|button|select|textarea)\b[^>]*\sname=`).MatchString(page)):
			t.Errorf("%s: wanted one form, with no action, no method and no field named, found %q", name, forms)
		}
		for directive, re := range loads {
			if re.MatchString(page) && !slices.Contains(policy[directive], "'self'") {
				t.Errorf("%s: the page loads what %s 'self' allows, and the policy has %q", name, directive, policy[directive])
			}
		}
		for what, re := range refused {
			if m := re.FindString(page); m != "" {
				t.Errorf("%s: wanted nothing the policy refuses, found %s: %s", name, what, m)
			}
		}
	}
}

// The notices say who runs the site and where to write, and security.txt says where to report
// a hole. A file whose date has passed tells a researcher nobody is listening, so this fails a
// month before it does: move Expires on, by less than a year, and it passes again.
func TestTheNoticesAndSecurityTxtGiveTheContact(t *testing.T) {
	for _, name := range []string{"privacy.html", "terms.html"} {
		page := read(t, "site", name)
		if strings.Count(page, fenced) != 1 || !strings.Contains(page, "operated by KOHANTIC LLC") {
			t.Errorf("%s: wanted the operator named and the contact once, as %s", name, fenced)
		}
	}
	fields := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(read(t, "site", ".well-known", "security.txt")), "\n") {
		key, value, ok := strings.Cut(line, ": ")
		if !ok || fields[key] != "" {
			t.Fatalf("security.txt: wanted one \"Field: value\" a line, each field once, got %q", line)
		}
		fields[key] = value
	}
	if got := fields["Contact"]; got != "mailto:"+contact {
		t.Errorf("security.txt: wanted Contact: mailto:%s, got %q", contact, got)
	}
	if got := fields["Canonical"]; got != "https://usr.games/.well-known/security.txt" {
		t.Errorf("security.txt: wanted Canonical to be its own address, got %q", got)
	}
	expires, err := time.Parse(time.RFC3339, fields["Expires"])
	if err != nil {
		t.Fatalf("security.txt: wanted Expires as a time like 2027-10-21T00:00:00Z, got %q", fields["Expires"])
	}
	switch left := time.Until(expires); {
	case left < 30*24*time.Hour:
		t.Errorf("security.txt: it expires on %s: move Expires on, by less than a year", expires.Format(time.DateOnly))
	case left > 366*24*time.Hour:
		t.Errorf("security.txt: wanted an expiry less than a year away, got %s", expires.Format(time.DateOnly))
	}
}

// The pages ask no other site for anything: the typeface, the stylesheet, the script and the
// pictures are files of the site. What a page loads is what its link tags, its pictures and its
// stylesheet name; a link to follow is not loaded. One thing is added that no file here names:
// on usr.games Cloudflare puts its Web Analytics script into each page at the edge, to count
// visits. That was decided on 2026-11-21, as on glonk.dev, and the privacy notice says so.
// Previews and this test do not see it.
func TestNothingIsLoadedFromAnotherSite(t *testing.T) {
	local := func(target string) bool {
		return strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "//")
	}
	loads := regexp.MustCompile(`<link\b[^>]*\bhref="([^"]*)"|\bsrc(?:set)?="([^"]*)"`)
	for _, name := range pages {
		for _, m := range loads.FindAllStringSubmatch(read(t, "site", name), -1) {
			if target := m[1] + m[2]; !local(target) {
				t.Errorf("%s: wanted %q to be loaded from this site", name, target)
			}
		}
	}

	css := read(t, "site", "style.css")
	if strings.Contains(css, "@import") {
		t.Error("style.css: wanted no @import")
	}
	urls := regexp.MustCompile(`url\(\s*["']?([^"')]+)["']?\s*\)`).FindAllStringSubmatch(css, -1)
	if len(urls) == 0 {
		t.Error("style.css: wanted it to name the typeface of BRAND.md")
	}
	for _, m := range urls {
		if !local(m[1]) {
			t.Errorf("style.css: wanted %q to be loaded from this site", m[1])
			continue
		}
		if _, err := os.Stat(filepath.Join(site, m[1])); err != nil {
			t.Errorf("style.css: wanted %q to be a file of the site, got %v", m[1], err)
		}
		// A typeface under the Open Font License travels with its licence.
		if strings.HasPrefix(m[1], "/media/fonts/") {
			if _, err := os.Stat(filepath.Join(site, "media", "fonts", "OFL.txt")); err != nil {
				t.Errorf("wanted the typeface's licence beside it, got %v", err)
			}
		}
	}
}

// file returns the file of the site that Cloudflare serves for a local address: the front page
// for /, and for a name with no extension the page of that name.
func file(target string) string {
	target = strings.TrimPrefix(target, "/")
	switch {
	case target == "":
		return "index.html"
	case strings.HasSuffix(target, "/"):
		return target + "index.html"
	case filepath.Ext(target) == "":
		return target + ".html"
	}
	return target
}

// A link to this site must name a file that is in it, and a link to a part of a page an id that
// the page has.
func TestLocalLinksNameFilesOfTheSite(t *testing.T) {
	link := regexp.MustCompile(`(?:href|src|srcset)="([^"]*)"`)
	for _, name := range pages {
		page := read(t, "site", name)
		found := 0
		for _, m := range link.FindAllStringSubmatch(page, -1) {
			if regexp.MustCompile(`^[a-z][a-z0-9+.-]*:`).MatchString(m[1]) {
				continue // another site
			}
			target, part, _ := strings.Cut(m[1], "#")
			target, _, _ = strings.Cut(target, "?")
			in := page
			if target != "" {
				found++
				data, err := os.ReadFile(filepath.Join(site, filepath.FromSlash(file(target))))
				if err != nil {
					t.Errorf("%s: wanted %q to be a file of the site, got %v", name, m[1], err)
					continue
				}
				in = string(data)
			}
			if part != "" && !strings.Contains(in, `id="`+part+`"`) {
				t.Errorf("%s: wanted %q to name an id of the page it leads to", name, m[1])
			}
		}
		if found == 0 {
			t.Errorf("%s: wanted at least the stylesheet among local links", name)
		}

		// Of two parts with one id, a link reaches the first only.
		seen := map[string]bool{}
		for _, m := range regexp.MustCompile(` id="([^"]*)"`).FindAllStringSubmatch(page, -1) {
			if seen[m[1]] {
				t.Errorf("%s: wanted the id %q once", name, m[1])
			}
			seen[m[1]] = true
		}
	}
}

// Nothing shows a mistake in a feed: a reader that cannot parse it just goes quiet. So the feed
// is held to the notes in plan/: one entry each, newest first, each leading to its note on the
// page.
func TestTheFeedHoldsEveryNoteAndIsWellFormed(t *testing.T) {
	var feed struct {
		XMLName xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
		Title   string   `xml:"title"`
		ID      string   `xml:"id"`
		Updated string   `xml:"updated"`
		Author  string   `xml:"author>name"`
		Links   []struct {
			Rel  string `xml:"rel,attr"`
			Href string `xml:"href,attr"`
		} `xml:"link"`
		Entries []struct {
			Title   string `xml:"title"`
			ID      string `xml:"id"`
			Updated string `xml:"updated"`
			Link    struct {
				Href string `xml:"href,attr"`
			} `xml:"link"`
			Content string `xml:"content"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal([]byte(read(t, "site", "plan.xml")), &feed); err != nil {
		t.Fatalf("plan.xml: wanted an Atom feed, got %v", err)
	}
	notes, err := plan.Load(filepath.Join("..", "..", "plan"))
	if err != nil {
		t.Fatal(err)
	}
	// Atom asks for all four of a feed.
	if feed.Title == "" || feed.ID == "" || feed.Author == "" || len(feed.Entries) == 0 {
		t.Fatalf("plan.xml: wanted a title, an id, an author and entries, got %q, %q, %q and %d entries", feed.Title, feed.ID, feed.Author, len(feed.Entries))
	}
	self := false
	for _, l := range feed.Links {
		self = self || (l.Rel == "self" && l.Href == "https://usr.games/plan.xml")
	}
	if !self {
		t.Errorf("plan.xml: wanted a link to itself at https://usr.games/plan.xml, got %+v", feed.Links)
	}
	if len(feed.Entries) != len(notes) {
		t.Fatalf("plan.xml: wanted one entry for each of the %d notes, got %d", len(notes), len(feed.Entries))
	}
	page := read(t, "site", "plan.html")
	for i, e := range feed.Entries {
		n := notes[i]
		at := "https://usr.games/plan#" + n.ID
		if e.Title != n.Title || e.ID != at || e.Link.Href != at {
			t.Errorf("plan.xml: entry %d: wanted %q at %s, got %q with id %s and link %s", i+1, n.Title, at, e.Title, e.ID, e.Link.Href)
		}
		if !strings.Contains(page, `id="`+n.ID+`"`) {
			t.Errorf("plan.html: wanted the note %s under its own id, where the feed sends a reader", n.ID)
		}
		if when, err := time.Parse(time.RFC3339, e.Updated); err != nil || !when.Equal(n.Date) {
			t.Errorf("plan.xml: entry %d: wanted the time %s, got %q", i+1, n.Date.Format(time.RFC3339), e.Updated)
		}
		if strings.TrimSpace(e.Content) == "" {
			t.Errorf("plan.xml: entry %d: wanted the note's text", i+1)
		}
	}
	if feed.Updated != feed.Entries[0].Updated {
		t.Errorf("plan.xml: wanted the feed as old as its newest note, %s, got %s", feed.Entries[0].Updated, feed.Updated)
	}
}

// A feed reader, given any address of the site, finds the feed from the page's head.
func TestEveryPageNamesTheFeed(t *testing.T) {
	const want = `<link rel="alternate" type="application/atom+xml" title="usr.games: the plan" href="/plan.xml">`
	for _, name := range pages {
		if head, _, _ := strings.Cut(read(t, "site", name), "</head>"); !strings.Contains(head, want) {
			t.Errorf("%s: wanted the feed named in the head: %s", name, want)
		}
	}
}

// The line under the wall, after the count of games, word for word as pages.tmpl has it.
const wallLine = "Arrows to choose, return to play, F for a favourite."

// tag returns what a game's screen and its page say after its name: how many play, then, for a
// game with a board, what the board keeps of you.
func tag(g games.Game) string {
	return g.Players + map[string]string{"": "", "first": ", one go", "best": ", best today"}[g.Keeps]
}

// The front page is a wall of screens, as tty1's floor is: every game once, A to Z, each a link to
// its page that names the game and its tag before the still of its recording, whose description
// is the still's. The game's page carries the same tag under its name. Every game's words, its blurb, Play to the same page and "or press
// return", are in the page, so that without the script they are there to be shown. One screen is
// faced as the page comes, the first: its recording plays and its words show, and every other's
// recording and words are hidden until floor.js faces it. The line under the wall counts the
// games, so the line under the sign never has to. A program that holds several games is not a
// screen: its games are.
func TestTheWallHoldsEveryGameAndCountsThem(t *testing.T) {
	index, gs := read(t, "site", "index.html"), games.ByName(games.Rows(list(t)))
	if got := strings.Count(index, `<div class="cell">`); got != len(gs) {
		t.Errorf("wanted %d screens on the wall, got %d", len(gs), got)
	}
	if got := strings.Count(index, `<div class="att"`); got != len(gs) {
		t.Errorf("wanted the words of %d games, got %d", len(gs), got)
	}
	last := -1
	for i, g := range gs {
		name, hidden := regexp.QuoteMeta(g.Name), map[bool]string{true: "", false: " hidden"}[i == 0]
		link := `href="/` + name + `(?:#play)?"`
		screen := regexp.MustCompile(`<div class="cell"><a class="row" ` + link + `><span class="cap"><span>` + name + `\(6\)</span><span>` + regexp.QuoteMeta(tag(g)) + `</span></span>` +
			`<span class="screen"><img class="pic" src="/media/` + name + `/` + name + `\.png" alt="` + regexp.QuoteMeta(html.EscapeString(g.Recording)) + `" width="660" height="336">` +
			`<img class="pic moving" src="/media/` + name + `/` + name + `\.gif" alt="" width="660" height="336" loading="lazy"` + hidden + `></span></a></div>`)
		at := screen.FindStringIndex(index)
		if at == nil {
			t.Errorf("wanted a screen for %s: a link to its page with its name first, then %q, then its still described as its recording is, and its recording %s", g.Name, tag(g), map[bool]string{true: "playing", false: "hidden"}[i == 0])
			continue
		}
		if !strings.Contains(read(t, "site", g.Name+".html"), `height="80"></h1>
      <p class="dim">`+tag(g)+`</p>`) {
			t.Errorf("%s.html: wanted %q under its name", g.Name, tag(g))
		}
		if at[0] < last {
			t.Errorf("wanted the screens from A to Z, found %s out of place", g.Name)
		}
		last = at[0]
		words := regexp.MustCompile(`<div class="att"` + hidden + `>\s*<img class="name" src="/media/` + name + `/name\.svg" alt="` + name + `\(6\)" width="\d+" height="80">\s*` +
			`<p class="dim">` + regexp.QuoteMeta(html.EscapeString(g.Blurb)) + `</p>\s*<p><a class="rev" ` + link + `>&nbsp;Play&nbsp;</a> <span class="blink">or press return</span></p>\s*</div>`)
		if !words.MatchString(index) {
			t.Errorf("wanted %s's words in the page, %s: its name, its blurb, Play to its page and \"or press return\"", g.Name, map[bool]string{true: "shown", false: "hidden"}[i == 0])
		}
		if links := regexp.MustCompile(link).FindAllString(index, -1); len(links) != 2 || links[0] != links[1] {
			t.Errorf("wanted %s's screen and its Play to lead to the same page, got %q", g.Name, links)
		}
	}
	if got := strings.Count(index, `class="pic moving"`) - strings.Count(index, `loading="lazy" hidden>`); got != 1 {
		t.Errorf("wanted one recording playing as the page comes, the faced screen's, got %d", got)
	}
	if got := strings.Count(index, `<div class="att">`); got != 1 {
		t.Errorf("wanted one game's words shown as the page comes, the faced screen's, got %d", got)
	}
	want := fmt.Sprintf("%d games.", len(gs))
	if len(gs) == 1 {
		want = "1 game."
	}
	if !strings.Contains(index, `<p class="hint dim">`+want+" "+wallLine) {
		t.Errorf("wanted the line under the wall to say %q", want+" "+wallLine)
	}
}

// The arcade's page opens with five short lines for players, under its about line, before any
// heading; the rest is the fine print. There, the boards sentence names each game whose board
// keeps the first go or the best once, by what it keeps, and no other: breakshot's board, which
// pays, has a paragraph of its own.
func TestTheArcadePageOpensWithFivePlayerLines(t *testing.T) {
	page := read(t, "site", "arcade.html")
	top, _, _ := strings.Cut(page, "<h2")
	about, lines, _ := strings.Cut(top, `<p class="about">`)
	if strings.Contains(about, "<p>") || strings.Count(lines, "<p") != 5 || strings.Count(lines, "<p>") != 5 {
		t.Errorf("arcade.html: wanted five <p> with no class under the about line, before the first heading, got %d", strings.Count(lines, "<p>"))
	}
	if !strings.Contains(page, "<h2>The fine print</h2>") {
		t.Error("arcade.html: wanted the paragraphs under The fine print")
	}
	m := regexp.MustCompile(`It keeps a board for each of the other games with a day of its own: (.*?)\. None earns tickets yet\.`).FindStringSubmatch(page)
	if m == nil {
		t.Fatal("arcade.html: wanted the sentence that names the boards")
	}
	first, best, ok := strings.Cut(m[1], ", where your first go of the day counts")
	if !ok {
		first, best = "", m[1]
	}
	group := map[string]string{"first": first, "best": best}
	for _, g := range games.Rows(list(t)) {
		word := regexp.MustCompile(`\b` + g.Name + `\b`)
		want := map[bool]int{true: 1}[g.Keeps != "" && g.Name != "breakshot"]
		if n := len(word.FindAllString(m[1], -1)); n != want || n == 1 && !word.MatchString(group[g.Keeps]) {
			t.Errorf("arcade.html: wanted %s named %d times in the boards sentence, with the games whose board keeps %q, got %d: %s", g.Name, want, g.Keeps, n, m[1])
		}
	}
}

// A game's page says how to take it home: the installer's line, for Windows and for the rest, what
// that does, then tty1 and the game's own name for the next time, which brings it home and plays it. A game a program holds is
// started by its own name too, never the program's, which would open the program's own menu. The
// front page says the same of the arcade itself.
func TestAGamesPageSaysHowToTakeItHome(t *testing.T) {
	const lines = `<p class="unix"><span class="dim">$</span> curl -fsSL https://usr.games/install.sh | sh</p>
      <p class="dim windows">On Windows, in PowerShell:</p>
      <p class="windows"><span class="dim">&gt;</span> irm https://usr.games/install.ps1 | iex</p>
`
	front := lines + `      <p class="dim note">That installs <a href="/tty1">tty1</a> and opens the arcade: pick a game, and play.</p>
      <p class="dim">Next time, in a new terminal:</p>
      <p><span class="dim">$</span> tty1</p>`
	if !strings.Contains(read(t, "site", "index.html"), front) {
		t.Error("index.html: wanted the installer's line, what it does, then tty1 alone")
	}
	for _, g := range games.Rows(list(t)) {
		want := `<h2>Take it home</h2>
      ` + lines + `      <p class="dim note">That installs tty1 and opens the arcade, with ` + g.Name + ` in it.</p>
      <p class="dim">Next time, in a new terminal:</p>
      <p><span class="dim">$</span> tty1 ` + g.Name + `</p>`
		if page := read(t, "site", g.Name+".html"); !strings.Contains(page, want) {
			t.Errorf("%s.html: wanted Take it home to give the installer's line, what it does, then tty1 %s", g.Name, g.Name)
		}
	}
}

// A program that holds several games is no row and has no page: to a player each of its games
// is a game of its own, with its own page. Its name still shows on its manual page, at /man/NAME,
// which each of its games links for every key and option. No page links to where its own page
// was, by path or by the site's full address, with or without a slash at the end: that address
// answers with the not-found page.
func TestAProgramThatHoldsGamesHasNoPage(t *testing.T) {
	all := list(t)
	for _, p := range games.Programs(all) {
		if len(games.RowsOf(all, p.Name)) == 0 {
			continue
		}
		if slices.Contains(pages, p.Name+".html") {
			t.Errorf("wanted no page for %s, which holds games, got site/%s.html", p.Name, p.Name)
		}
		to := regexp.MustCompile(`href="(?:https?://(?:www\.)?usr\.games)?/` + regexp.QuoteMeta(p.Name) + `/?(?:[#?][^"]*)?"`)
		for _, name := range pages {
			if to.MatchString(read(t, "site", name)) {
				t.Errorf("%s: wanted no link to /%s, which holds games and has no page", name, p.Name)
			}
		}
	}
}

// The round was a game until 2026-12-14, when it retired before it ever paid (#133). Nothing the
// site writes names it as a game: no page or folder of its own, no link, screen or line of a list,
// no page opened at it, and no sentence of the arcade's page. man/ and play/ are left out: a
// manual page and a build are their release's own, and change only with a pin.
func TestNothingTheSiteWritesNamesTheRound(t *testing.T) {
	round := regexp.MustCompile(`(?i)/round\b|\bround\(6\)|"round"|\bthe round\b`)
	err := filepath.WalkDir(site, func(path string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(site, path)
		switch rel = filepath.ToSlash(rel); {
		case err != nil:
			return err
		case rel == "man" || rel == "play":
			return filepath.SkipDir
		case rel == "media/round":
			t.Errorf("site/%s: wanted no folder of the round's", rel)
			return filepath.SkipDir
		case d.IsDir() || !slices.Contains([]string{".html", ".css", ".js", ".json", ".svg", ".xml", ".txt", ".sh", ""}, filepath.Ext(path)):
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		// The privacy page's "the round's number" is an ordinary round of any game (arcade#153).
		if rel == "privacy.html" {
			data = bytes.Replace(data, []byte("the round's number"), nil, 1)
		}
		for _, m := range round.FindAll(data, -1) {
			t.Errorf("site/%s: wanted the round named nowhere, found %q", rel, m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The front page names a few good terminals in one line, and the terminals page has the whole
// list. A name on the first must be on the second.
func TestTheFrontPagesTerminalsAreOnTheTerminalsPage(t *testing.T) {
	m := regexp.MustCompile(`Best in ([^.]+)\.`).FindStringSubmatch(read(t, "site", "index.html"))
	if m == nil {
		t.Fatal(`index.html: wanted the line that starts "Best in"`)
	}
	full := read(t, "site", "terminals.html")
	for _, name := range regexp.MustCompile(`,| or `).Split(m[1], -1) {
		if name = strings.TrimSpace(name); name != "" && !strings.Contains(full, "<li>"+name+"</li>") && !strings.Contains(full, "<li>"+name+" 1.25 or newer</li>") {
			t.Errorf("wanted %q, named on the front page, in the list on the terminals page", name)
		}
	}
}

// The site names no person. The company that runs it is named once, in the foot of each page.
func TestTheSiteNamesItsOperatorAndNoPerson(t *testing.T) {
	person := regexp.MustCompile(`(?i)kyro|\bkohan\b`)
	err := filepath.WalkDir(site, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !slices.Contains([]string{".html", ".css", ".js", ".json", ".svg", ".xml", ".txt", ".sh"}, filepath.Ext(path)) {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if m := person.Find(data); m != nil {
			t.Errorf("%s: wanted no person named, found %q", path, m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range pages {
		if got := strings.Count(read(t, "site", name), "Operated by KOHANTIC LLC."); got != 1 {
			t.Errorf("%s: wanted the operator named once in the foot, got %d", name, got)
		}
	}
}

// The stylesheet's four colours are the brand's, by the names the pages use for them.
func TestTheStylesheetWearsTheBrandsColours(t *testing.T) {
	css := read(t, "site", "style.css")
	for name, hex := range map[string]string{"--glass": brand.Glass, "--p": brand.Phosphor, "--hot": brand.Bright, "--dim": brand.Dim} {
		if want := name + ": " + hex + ";"; !strings.Contains(css, want) {
			t.Errorf("style.css: wanted %s", want)
		}
	}
	if !strings.Contains(css, "prefers-reduced-motion") {
		t.Error("style.css: wanted the blink to stop for someone who asks for less motion")
	}
	// Blinking that lasts more than five seconds needs a way to stop it, so it stops by itself.
	if strings.Contains(css, "infinite") {
		t.Error("style.css: wanted nothing to move without end")
	}
}

// The playing game's canvas takes the keyboard, so it wears the page's own focus ring, a link's:
// the stylesheet that hid the browser's ring there left with xterm.js.
func TestThePlayingCanvasWearsThePagesRing(t *testing.T) {
	rules, _ := parseCSS(read(t, "site", "style.css"))
	decls := map[string][][2]string{}
	for _, r := range rules {
		for _, p := range parts(r.sel) {
			decls[p] = r.decls
		}
	}
	if want, got := decls["a:focus-visible"], decls[".game canvas:focus-visible"]; len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("style.css: wanted .game canvas:focus-visible to wear a link's ring, %v, got %v", want, got)
	}
}

// Focus is always seen. Only the lit screen on the wall drops the page's dashed ring, since its own
// ring and reversed name mark it; any other place that takes the keys keeps it, a screen focused
// and not lit among them, as without the script. Where colours are forced, which drop that ring
// and the reversed name, a later rule gives the lit screen a ring again.
func TestFocusIsAlwaysSeen(t *testing.T) {
	const lit = ".cell.on .row:focus-visible"
	rules, _ := parseCSS(read(t, "site", "style.css"))
	hides := regexp.MustCompile(`^(none|hidden|0(px)?)\b`)
	dropped, forced := -1, -1
	for i, r := range rules {
		for _, d := range r.decls {
			if !slices.Contains([]string{"outline", "outline-style", "outline-width"}, d[0]) {
				continue
			}
			if !hides.MatchString(d[1]) {
				if d[0] == "outline" && slices.Contains(parts(r.sel), lit) && slices.Equal(r.conds, []string{"@media (forced-colors: active)"}) {
					forced = i
				}
				continue
			}
			for _, p := range parts(r.sel) {
				if p != lit {
					t.Errorf("style.css: wanted the focus ring kept everywhere but on the lit screen, got %s: %s on %s", d[0], d[1], p)
				}
			}
			dropped = i
		}
	}
	if dropped >= 0 && forced < dropped {
		t.Errorf("style.css: wanted the lit screen's focus ringed where colours are forced, in a rule after the one that drops its ring")
	}
}

// glassWords are the only words the glass's rules may hold, so that every colour in them is hex
// and counted against the brand's caps: rgb(), hsl() or a named colour would slip past.
var glassWords = map[string]bool{
	"radial-gradient": true, "repeating-linear-gradient": true, "linear-gradient": true,
	"at": true, "to": true, "top": true, "bottom": true, "left": true, "right": true, "center": true,
	"circle": true, "ellipse": true, "none": true, "fixed": true, "absolute": true, "auto": true,
}

// glassProps are the only properties a ::before or ::after may set. Any other, background-color
// or an outline among them, could paint over the page where the caps do not look.
var glassProps = map[string]bool{
	"content": true, "position": true, "inset": true, "pointer-events": true, "background": true, "display": true,
}

// A cssRule is one rule of the stylesheet: the at-rules it sits in, outermost first, its
// selector, and its declarations as property and value.
type cssRule struct {
	conds []string
	sel   string
	decls [][2]string
}

// parseCSS reads a stylesheet into its rules, lowercased, with strings kept whole, comments
// dropped and !important left off. A block that holds blocks (@media, @keyframes) is a condition
// on the rules inside it. It also gives what it could not read plainly: a block that holds both
// declarations and blocks, as nesting or a brace in a value makes, and a block left open.
func parseCSS(css string) (rules []cssRule, unread []string) {
	type block struct {
		prelude string
		decls   [][2]string
		nested  bool
	}
	important := regexp.MustCompile(`\s*!\s*important\s*$`)
	css = strings.ToLower(css)
	stack := []*block{{}}
	var buf strings.Builder
	flush := func() string {
		s := strings.Join(strings.Fields(buf.String()), " ")
		buf.Reset()
		return s
	}
	for i := 0; i < len(css); i++ {
		switch c := css[i]; {
		case c == '"' || c == '\'':
			j := i + 1
			for ; j < len(css) && css[j] != c; j++ {
				if css[j] == '\\' {
					j++
				}
			}
			buf.WriteString(css[i:min(j+1, len(css))])
			i = j
		case strings.HasPrefix(css[i:], "/*"):
			end := strings.Index(css[i+2:], "*/")
			if end < 0 {
				end = len(css)
			}
			buf.WriteByte(' ')
			i += end + 3
		case c == '\\':
			buf.WriteString(css[i:min(i+2, len(css))])
			i++
		case c == '{':
			stack[len(stack)-1].nested = true
			stack = append(stack, &block{prelude: flush()})
		case c == ';' || c == '}':
			top := stack[len(stack)-1]
			if p, v, ok := strings.Cut(flush(), ":"); ok && len(stack) > 1 {
				top.decls = append(top.decls, [2]string{strings.TrimSpace(p), important.ReplaceAllString(strings.TrimSpace(v), "")})
			}
			if c == ';' {
				continue
			}
			if len(stack) == 1 {
				unread = append(unread, "a } with no block to close")
				continue
			}
			stack = stack[:len(stack)-1]
			if top.nested && len(top.decls) > 0 {
				unread = append(unread, top.prelude)
			}
			if !top.nested || len(top.decls) > 0 {
				var conds []string
				for _, b := range stack[1:] {
					conds = append(conds, b.prelude)
				}
				rules = append(rules, cssRule{conds, top.prelude, top.decls})
			}
		default:
			buf.WriteByte(c)
		}
	}
	for _, b := range stack[1:] {
		unread = append(unread, b.prelude+" left open")
	}
	return rules, unread
}

// The glass's tests read the stylesheet through parseCSS, so it holds nothing that parse would
// misread: a block of both declarations and blocks, a block left open, a registered property,
// whose initial value the tests do not count, or a selector whose subject they cannot see.
func TestTheStylesheetReadsPlainly(t *testing.T) {
	rules, unread := parseCSS(read(t, "site", "style.css"))
	for _, u := range unread {
		t.Errorf("style.css: wanted every block closed and holding declarations or blocks, not both, got %q", u)
	}
	hidden := regexp.MustCompile(`\\|:(is|where|not|has|matches|-webkit-any|-moz-any)\(`)
	for _, r := range rules {
		if strings.HasPrefix(r.sel, "@property") {
			t.Errorf("style.css: wanted no registered properties, got %q", r.sel)
		}
		if hidden.MatchString(r.sel) {
			t.Errorf("style.css: wanted selectors with no escapes and no :is(), :where(), :not() or :has(), got %q", r.sel)
		}
	}
}

// parts splits a selector list, each selector's ::before and ::after written with two colons.
func parts(sel string) []string {
	var out []string
	for _, s := range strings.Split(sel, ",") {
		out = append(out, regexp.MustCompile(`(^|[^:]):(before|after)\b`).ReplaceAllString(strings.TrimSpace(s), "$1::$2"))
	}
	return out
}

// pseudo says whether a selector styles a ::before or an ::after.
func pseudo(sel string) bool {
	return strings.Contains(sel, "::before") || strings.Contains(sel, "::after")
}

// subject reads the element a selector styles: the names in its last part (tag, classes, id),
// with :root read as html, and its pseudo-element. Pseudo-classes and attributes are dropped,
// so .screen:hover::after is .screen's ::after.
func subject(sel string) (names []string, pseudo string) {
	sel = strings.ReplaceAll(sel, ":root", "html")
	f := strings.Fields(strings.NewReplacer(">", " ", "+", " ", "~", " ").Replace(sel))
	if len(f) == 0 {
		return nil, ""
	}
	last := f[len(f)-1]
	if m := regexp.MustCompile(`::(after|before)\b`).FindString(last); m != "" {
		pseudo = m
	}
	base := regexp.MustCompile(`::?[a-z-]+(\([^)]*\))?|\[[^\]]*\]`).ReplaceAllString(last, "")
	return regexp.MustCompile(`[.#]?[a-z_][\w-]*`).FindAllString(base, -1), pseudo
}

// mayStyle says whether a selector may style the same pseudo-element as want: one that shares a
// name with it, or one that names nothing and so styles every element. The pages' body carries
// no class and no id, so only a selector naming body or nothing can reach the window's glass.
func mayStyle(sel, want string) bool {
	wn, wp := subject(want)
	n, p := subject(sel)
	return p != "" && p == wp && (len(n) == 0 || slices.ContainsFunc(n, func(x string) bool { return slices.Contains(wn, x) }))
}

// layers splits a background into its layers, at the commas outside any brackets.
func layers(v string) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range v {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(v[start:i]))
				start = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(v[start:]))
}

// alphaOf reads a hex colour as its six digits and its alpha, 0 to 1. One without an alpha is
// opaque.
func alphaOf(hex string) (string, float64) {
	h := strings.ToLower(strings.TrimPrefix(hex, "#"))
	if len(h) == 3 || len(h) == 4 {
		var b []byte
		for i := range len(h) {
			b = append(b, h[i], h[i])
		}
		h = string(b)
	}
	if len(h) == 6 {
		h += "ff"
	}
	a, err := strconv.ParseUint(h[min(6, len(h)):], 16, 8)
	if len(h) != 8 || err != nil {
		return h, 1
	}
	return h[:6], float64(a) / 255
}

// The tube's glass and its scan lines are overlays, laid over the window and over each attract
// screen. They take no clicks, blend and blur nothing under them, darken and lighten no more than
// the brand's caps, so every voice still reads at 4.5 to 1 under them (internal/brand), and stay
// off a printed page, where they would repeat on every sheet. Every rule that styles a ::before
// or an ::after is held to the glass's properties and caps, under any condition, with every
// definition of each variable it uses; one that paints or covers a box is an overlay.
func TestTheGlassTakesNoClicksAndKeepsToTheBrandsCaps(t *testing.T) {
	css := read(t, "site", "style.css")
	for _, blend := range []string{"mix-blend-mode", "backdrop-filter"} {
		if strings.Contains(css, blend) {
			t.Errorf("style.css: wanted no %s, since the glass is plain alpha", blend)
		}
	}
	rules, _ := parseCSS(css)
	var overlays []string
	defs := map[string][]string{}
	for _, r := range rules {
		for _, d := range r.decls {
			if strings.HasPrefix(d[0], "--") {
				defs[d[0]] = append(defs[d[0]], d[1])
			}
			if d[0] == "background" || d[0] == "inset" {
				for _, p := range parts(r.sel) {
					if pseudo(p) && !slices.Contains(overlays, p) {
						overlays = append(overlays, p)
					}
				}
			}
		}
	}
	if !slices.Contains(overlays, "body::after") || len(overlays) < 2 {
		t.Errorf("style.css: wanted the glass over the window and over each attract screen, found %q", overlays)
	}
	hexes := regexp.MustCompile(`#[0-9a-f]+`)
	words := func(where, val string) {
		rest := regexp.MustCompile(`"[^"]*"|--[a-z0-9-]+|#[0-9a-f]+|-?[0-9]*\.?[0-9]+[a-z%]*`).ReplaceAllString(val, " ")
		for _, w := range regexp.MustCompile(`[a-z-]+`).FindAllString(rest, -1) {
			if !glassWords[w] {
				t.Errorf("style.css: wanted only hex colours in %s, found %q", where, w)
			}
		}
	}
	// expand gives every value v can take, each var() in it replaced by each of its definitions.
	vars := regexp.MustCompile(`var\((--[a-z0-9-]+)\)`)
	var expand func(where, v string, depth int) []string
	expand = func(where, v string, depth int) []string {
		m := vars.FindStringSubmatchIndex(v)
		if m == nil {
			if strings.Contains(v, "var(") {
				t.Errorf("style.css: wanted every var() in %s plain, so the test can read it: %s", where, v)
			}
			return []string{v}
		}
		name := v[m[2]:m[3]]
		if len(defs[name]) == 0 || depth > 8 {
			t.Errorf("style.css: wanted %s, used by %s, defined where the test can read it", name, where)
			return nil
		}
		var out []string
		for _, d := range defs[name] {
			out = append(out, expand(where, v[:m[0]]+d+v[m[1]:], depth+1)...)
		}
		return out
	}
	// Every layer but one of the scan lines, which the brand counts, is the glass's: black and
	// white alone, and its layers together within the caps, however the stack repeats them.
	stack := func(sel, val string) {
		dark, light, scan := 1.0, 1.0, false
		for _, layer := range layers(val) {
			if layer == brand.ScanLines && !scan {
				scan = true
				continue
			}
			var black, white float64
			for _, c := range hexes.FindAllString(layer, -1) {
				switch rgb, a := alphaOf(c); rgb {
				case "000000":
					black = max(black, a)
				case "ffffff":
					white = max(white, a)
				default:
					t.Errorf("style.css: wanted the glass of %s in black and white alone, got %s", sel, c)
				}
			}
			dark, light = dark*(1-black), light*(1-white)
		}
		if 1-dark > brand.GlassDark {
			t.Errorf("style.css: wanted the glass of %s no darker than %.2f, got %.3f", sel, brand.GlassDark, 1-dark)
		}
		if 1-light > brand.GlassLight {
			t.Errorf("style.css: wanted the glass of %s no lighter than %.2f, got %.3f", sel, brand.GlassLight, 1-light)
		}
	}
	inset := regexp.MustCompile(`^(0|auto)( (0|auto)){0,3}$`)
	for _, r := range rules {
		ps := parts(r.sel)
		if !slices.ContainsFunc(ps, pseudo) {
			continue
		}
		window := !slices.ContainsFunc(ps, func(p string) bool { return p != "body::after" })
		glass := slices.ContainsFunc(ps, func(p string) bool {
			return slices.ContainsFunc(overlays, func(o string) bool { return mayStyle(p, o) })
		})
		paper := slices.Equal(r.conds, []string{"@media print"})
		for _, d := range r.decls {
			prop, val := d[0], d[1]
			switch {
			case strings.HasPrefix(prop, "margin") && glass, !glassProps[prop] && !strings.HasPrefix(prop, "margin"):
				t.Errorf("style.css: wanted only the glass's own properties on %s, got %s", r.sel, prop)
			case prop == "content" && glass && val != `""`:
				t.Errorf("style.css: wanted %s to write nothing over the page, got content: %s", r.sel, val)
			case prop == "pointer-events" && val != "none":
				t.Errorf("style.css: wanted %s to take no clicks, got pointer-events: %s", r.sel, val)
			case prop == "display" && (!paper || val != "none"):
				t.Errorf("style.css: wanted %s shown or hidden only by the print rule, got display: %s under %q", r.sel, val, r.conds)
			case prop == "inset" && (!inset.MatchString(val) || window && val != "0"):
				t.Errorf("style.css: wanted %s to cover its own box, and the window all of it, got inset: %s", r.sel, val)
			}
			for _, v := range expand(r.sel, val, 0) {
				words(r.sel, v)
				if prop == "background" {
					stack(r.sel, v)
				}
			}
		}
	}
	for _, o := range overlays {
		takes := false
		for _, r := range rules {
			if len(r.conds) == 0 && slices.Contains(parts(r.sel), o) && slices.Contains(r.decls, [2]string{"pointer-events", "none"}) {
				takes = true
			}
		}
		if !takes {
			t.Errorf("style.css: wanted %s to take no clicks", o)
		}
		// Only a print rule at top level always applies on paper.
		if !slices.ContainsFunc(rules, func(r cssRule) bool {
			return slices.Equal(r.conds, []string{"@media print"}) && slices.Contains(parts(r.sel), o) && slices.Contains(r.decls, [2]string{"display", "none"})
		}) {
			t.Errorf("style.css: wanted %s left off a printed page", o)
		}
	}
	for _, m := range regexp.MustCompile(`#([0-9a-fA-F]{8}|[0-9a-fA-F]{4})\b`).FindAllString(css, -1) {
		switch rgb, a := alphaOf(m); {
		case rgb == "000000" && a > brand.GlassDark:
			t.Errorf("style.css: wanted no black over the page past %.2f, got %s", brand.GlassDark, m)
		case rgb == "ffffff" && a > brand.GlassLight:
			t.Errorf("style.css: wanted no white over the page past %.2f, got %s", brand.GlassLight, m)
		}
	}
	if !strings.Contains(css, "@media (prefers-contrast: more) { :root { --shine: none; --falloff: none; } }") {
		t.Error("style.css: wanted the glass's highlight and fall-off left out for anyone who asks for more contrast")
	}
	// The brand reckons the contrast over these, so the stylesheet must draw them.
	for _, drawn := range []string{brand.ScanLines, brand.Middle} {
		if !strings.Contains(css, drawn) {
			t.Errorf("style.css: wanted %s, which the brand's contrast counts", drawn)
		}
	}
}

// Every corner the site draws is square, the window's glass included (BRAND.md): no rule rounds
// one, under any condition.
func TestEveryCornerIsSquare(t *testing.T) {
	rules, _ := parseCSS(read(t, "site", "style.css"))
	for _, r := range rules {
		for _, d := range r.decls {
			if strings.HasSuffix(d[0], "radius") {
				t.Errorf("style.css: wanted every corner square, got %s: %s on %s under %q", d[0], d[1], r.sel, r.conds)
			}
		}
	}
}

// A manual page is what mandoc wrote from a release, and may hold a word or a pre longer than a
// phone's line, so a word breaks where it must and a pre scrolls in its own box (#113). This holds
// those two rules in place, at top level. It lays nothing out, so it finds no new overflow: a
// page's width is measured in a browser.
func TestAManualPageKeepsInsideItsWindow(t *testing.T) {
	rules, _ := parseCSS(read(t, "site", "style.css"))
	sets := func(sel, prop string, vals ...string) bool {
		return slices.ContainsFunc(rules, func(r cssRule) bool {
			return len(r.conds) == 0 && slices.Contains(parts(r.sel), sel) && slices.ContainsFunc(r.decls, func(d [2]string) bool {
				return d[0] == prop && slices.Contains(vals, d[1])
			})
		})
	}
	if !sets(".manual", "overflow-wrap", "break-word", "anywhere") {
		t.Error("style.css: wanted .manual to break a word longer than a line, with overflow-wrap: break-word or anywhere at top level")
	}
	if !sets(".manual pre", "overflow-x", "auto", "scroll") {
		t.Error("style.css: wanted .manual pre to scroll in its own box, with overflow-x: auto or scroll at top level")
	}
}

// fields reads what SSH writes one after another in a key or a certificate: a text or a blob
// as four bytes of length and then that many bytes, and a number as eight bytes or four.
type fields struct {
	t    *testing.T
	what string
	rest []byte
}

func (f *fields) take(n int) []byte {
	f.t.Helper()
	if n < 0 || n > len(f.rest) {
		f.t.Fatalf("%s: cut short", f.what)
	}
	b := f.rest[:n]
	f.rest = f.rest[n:]
	return b
}
func (f *fields) blob() []byte  { return f.take(int(binary.BigEndian.Uint32(f.take(4)))) }
func (f *fields) num64() uint64 { return binary.BigEndian.Uint64(f.take(8)) }
func (f *fields) num32() uint32 { return binary.BigEndian.Uint32(f.take(4)) }

// sshKey returns the 32 bytes of an Ed25519 public key from the form SSH writes it in.
func sshKey(t *testing.T, what string, b []byte) []byte {
	t.Helper()
	f := &fields{t: t, what: what, rest: b}
	if kind := string(f.blob()); kind != "ssh-ed25519" {
		t.Fatalf("%s: wanted an ssh-ed25519 key, got %q", what, kind)
	}
	key := f.blob()
	if len(key) != ed25519.PublicKeySize || len(f.rest) != 0 {
		t.Fatalf("%s: wanted a key of %d bytes and nothing after it", what, ed25519.PublicKeySize)
	}
	return key
}

// A release is checked against two files of the site: the list that names the root key, and
// the certificate in which the root vouches, for a year, for the key that signs releases. They
// have to belong together, or nothing the studio releases can be installed. And the certificate
// is inside every signature, so a release stops checking out the day it ends: this fails a
// month before that. KEYS.md says how it is renewed.
func TestTheRootVouchesForTheReleaseKey(t *testing.T) {
	const who = "release@usr.games"
	var roots [][]byte
	for _, line := range strings.Split(read(t, "site", "etc", "allowed_signers"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// One identity, one purpose: the root may vouch for the release key and for nothing else.
		f := strings.Fields(line)
		if len(f) != 4 || f[0] != who || f[1] != `cert-authority,namespaces="`+who+`"` || f[2] != "ssh-ed25519" {
			t.Fatalf("allowed_signers: wanted `%s cert-authority,namespaces=\"%s\" ssh-ed25519 KEY`, got %q", who, who, line)
		}
		raw, err := base64.StdEncoding.DecodeString(f[3])
		if err != nil {
			t.Fatalf("allowed_signers: the key is not base64: %v", err)
		}
		roots = append(roots, sshKey(t, "allowed_signers", raw))
	}
	if len(roots) != 1 {
		t.Fatalf("allowed_signers: wanted one root key, got %d", len(roots))
	}
	// Someone who opens either file in a browser should be shown it, not offered a download.
	for _, name := range []string{"/etc/allowed_signers", "/etc/release-cert.pub"} {
		if got := headers(t, name)["Content-Type"]; !strings.HasPrefix(got, "text/plain") {
			t.Errorf("_headers: wanted %s served as text/plain, got %q", name, got)
		}
	}

	text := strings.Fields(read(t, "site", "etc", "release-cert.pub"))
	if len(text) < 2 || text[0] != "ssh-ed25519-cert-v01@openssh.com" {
		t.Fatalf("release-cert.pub: wanted an ssh-ed25519 certificate")
	}
	whole, err := base64.StdEncoding.DecodeString(text[1])
	if err != nil {
		t.Fatalf("release-cert.pub: not base64: %v", err)
	}
	c := &fields{t: t, what: "release-cert.pub", rest: whole}
	c.blob()  // the kind, again
	c.blob()  // a nonce
	c.blob()  // the release key itself
	c.num64() // the serial
	kind := c.num32()
	c.blob() // the key's id
	names := c.blob()
	after, before := time.Unix(int64(c.num64()), 0), time.Unix(int64(c.num64()), 0)
	options, extensions := c.blob(), c.blob()
	c.blob() // reserved
	signer := c.blob()
	signed := whole[:len(whole)-len(c.rest)] // the root signed everything up to here
	s := &fields{t: t, what: "release-cert.pub: the signature", rest: c.blob()}
	if alg := string(s.blob()); alg != "ssh-ed25519" {
		t.Fatalf("release-cert.pub: wanted an ssh-ed25519 signature, got %q", alg)
	}
	signature := s.blob()
	if len(c.rest) != 0 {
		t.Fatalf("release-cert.pub: %d bytes after the signature", len(c.rest))
	}

	if !bytes.Equal(sshKey(t, "release-cert.pub: the signer", signer), roots[0]) || !ed25519.Verify(roots[0], signed, signature) {
		t.Errorf("release-cert.pub: wanted it signed by the root key in allowed_signers")
	}
	n := &fields{t: t, what: "release-cert.pub: the names", rest: names}
	if kind != 1 || string(n.blob()) != who || len(n.rest) != 0 {
		t.Errorf("release-cert.pub: wanted a certificate for %s alone", who)
	}
	if len(options) != 0 || len(extensions) != 0 {
		t.Errorf("release-cert.pub: wanted it to permit nothing but signing; issue it with -O clear")
	}
	switch left := time.Until(before); {
	case time.Now().Before(after):
		t.Errorf("release-cert.pub: it is not good until %s", after.UTC().Format(time.DateOnly))
	case left < 30*24*time.Hour:
		t.Errorf("release-cert.pub: it ends on %s, and every release stops checking out that day: renew it as KEYS.md says", before.UTC().Format(time.DateOnly))
	case before.Sub(after) > 366*24*time.Hour:
		t.Errorf("release-cert.pub: wanted it good for a year at most, got %s to %s", after.UTC().Format(time.DateOnly), before.UTC().Format(time.DateOnly))
	}
}

// tty1 reads this file to know which games there are. In games it holds each program of
// games.json once, from A to Z, with the release the site pins, older than which tty1 installs
// nothing, in the shape every released tty1 reads. In rows it holds each game of the floor once,
// from A to Z, with the program it comes in, which games holds.
func TestTheLauncherIsServedEveryGame(t *testing.T) {
	var doc struct {
		Schema int `json:"schema"`
		Games  []struct {
			Name    string `json:"name"`
			Players string `json:"players"`
			Blurb   string `json:"blurb"`
			Version string `json:"version"`
		} `json:"games"`
		Rows []struct {
			Name    string `json:"name"`
			Program string `json:"program"`
			Players string `json:"players"`
			Blurb   string `json:"blurb"`
		} `json:"rows"`
	}
	if err := json.Unmarshal([]byte(read(t, "site", "etc", "games.json")), &doc); err != nil {
		t.Fatalf("site/etc/games.json: %v", err)
	}
	all := list(t)
	want, rows := games.ByName(games.Programs(all)), games.ByName(games.Rows(all))
	if doc.Schema != 1 || len(doc.Games) != len(want) || len(doc.Rows) != len(rows) {
		t.Fatalf("site/etc/games.json: wanted schema 1, %d games and %d rows, got schema %d, %d and %d", len(want), len(rows), doc.Schema, len(doc.Games), len(doc.Rows))
	}
	for i, g := range rows {
		if got := doc.Rows[i]; got.Name != g.Name || got.Program != g.Program || got.Players != g.Players || got.Blurb != g.Blurb {
			t.Errorf("site/etc/games.json: wanted the row %s of %s (%s) at %d, as games.json has it, got %+v", g.Name, g.Program, g.Players, i, got)
		}
	}
	pins, err := games.LoadLock(filepath.Join("..", "..", "games.lock.json"), all)
	if err != nil {
		t.Fatal(err)
	}
	pinned := map[string]string{}
	for _, p := range pins {
		pinned[p.Name] = p.Version
	}
	for i, g := range want {
		if got := doc.Games[i]; got.Name != g.Name || got.Players != g.Players || got.Blurb != g.Blurb {
			t.Errorf("site/etc/games.json: wanted %s (%s) at %d, as games.json has it, got %+v", g.Name, g.Players, i, got)
		}
		if got := doc.Games[i].Version; got == "" || got != pinned[g.Name] {
			t.Errorf("site/etc/games.json: wanted %s at %s, the release games.lock.json pins, got %q", g.Name, pinned[g.Name], got)
		}
	}
}

// Online clients read this file for notices. It must stay plain JSON they can parse.
func TestTheNoticeFileIsPlainJSON(t *testing.T) {
	var notice struct {
		Schema  int     `json:"schema"`
		Message *string `json:"message"`
	}
	if err := json.Unmarshal([]byte(read(t, "site", "etc", "arcade.json")), &notice); err != nil {
		t.Fatalf("site/etc/arcade.json: %v", err)
	}
	if notice.Schema != 1 || notice.Message == nil {
		t.Errorf("site/etc/arcade.json: wanted schema 1 and a message, even an empty one, got %+v", notice)
	}
}
