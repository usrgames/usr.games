// Package sitecheck holds the tests of the finished site in ../../site: what is served, as it
// is served. It has no code of its own. The tests of how the pages and the drawings are made
// are beside what makes them, in internal/sitepages and internal/brand.
package sitecheck

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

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
	want := []string{"index.html", "404.html", "terminals.html", "plan.html", "privacy.html", "terms.html"}
	for _, g := range list(t) {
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

// A page runs at most one script of the site's, and nothing is written inside a page, so that
// what runs is a file anyone can read: floor.js on the front page, which asks no one for
// anything, and play.js on a page that plays its game, which loads the game and glonk's player
// from this site alone, when asked.
func TestTheScriptsAreTheListingAndPlay(t *testing.T) {
	for _, name := range pages {
		page := read(t, "site", name)
		var tag string
		switch {
		case name == "index.html":
			tag = `<script src="/floor.js" defer></script>`
		case plays(page):
			tag = `<script src="/play.js" defer></script>`
		}
		want := map[bool]int{true: 1, false: 0}[tag != ""]
		if got := strings.Count(strings.ToLower(page), "<script"); got != want || (tag != "" && strings.Count(page, tag) != 1) {
			t.Errorf("%s: wanted %d script, %s, found %d", name, want, tag, got)
		}
		if regexp.MustCompile(`(?i)\son[a-z]+="`).MatchString(page) {
			t.Errorf("%s: wanted no script written into a tag", name)
		}
	}
	_, version := player(t)
	for _, file := range []string{"floor.js", "play.js", filepath.Join("play", "glonk", version, "glonk.js")} {
		script := read(t, "site", file)
		asks := []string{"XMLHttpRequest", "import(", "://", "sendBeacon", "WebSocket", "eval(", "Function("}
		if file == "floor.js" || file == "play.js" {
			asks = append(asks, "fetch(") // glonk.js fetches the game it is given, from this site
		}
		for _, a := range asks {
			if strings.Contains(script, a) {
				t.Errorf("%s: wanted it to ask no other site for anything, found %q", file, a)
			}
		}
	}
}

// A page that plays its game names the game's build, its wasm_exec.js and glonk's player, and
// each has to be a file of the site, at the address that carries its version. A game of a program
// that holds several plays in the program's build, opened at that game, and stays with it, so that
// a page never reaches another game, nor a way to play that its policy refuses: play.js hands the
// program the game's name, and the program shows that game alone (usrgames/merryround's
// TestAPageOpenedAtAGameStaysWithIt).
func TestAPageThatPlaysNamesFilesOfTheSite(t *testing.T) {
	found := 0
	data := regexp.MustCompile(` data-(game|exec|player|open)="([^"]*)"`)
	entries := map[string]games.Game{}
	for _, g := range list(t) {
		entries[g.Name] = g
	}
	if !strings.Contains(read(t, "site", "play.js"), `this.argv = ["js", open]`) {
		t.Error(`play.js: wanted it to hand the program the game it is opened at, data-open, as its argument: this.argv = ["js", open]`)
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
		open := ""
		if g.Program != g.Name {
			open = g.Name
		}
		if got["open"] != open || !strings.HasPrefix(got["game"], "/play/"+g.Program+"/") || !strings.HasSuffix(got["game"], "/"+g.Program+".wasm.gz") {
			t.Errorf("%s: wanted %s's build, opened at %q, got the build %q opened at %q", name, g.Program, open, got["game"], got["open"])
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

// What a chat or a social site shows beside a link to usr.games comes from these tags. The
// picture is named by its full address, which the test for local links does not follow, so it
// is checked here that the address is a file of the site.
func TestTheLinkPreviewNamesAFileOfTheSite(t *testing.T) {
	index := read(t, "site", "index.html")
	for _, tag := range []string{`<meta property="og:title" content="`, `<meta property="og:description" content="`, `<meta property="og:image:alt" content="`, `<meta name="twitter:card" content="summary_large_image">`} {
		if !strings.Contains(index, tag) {
			t.Errorf("index.html: wanted %s", tag)
		}
	}
	m := regexp.MustCompile(`<meta property="og:image" content="https://usr\.games/([^"]+)">`).FindStringSubmatch(index)
	if m == nil {
		t.Fatal(`index.html: wanted <meta property="og:image"> with an address on usr.games`)
	}
	if _, err := os.Stat(filepath.Join(site, m[1])); err != nil {
		t.Errorf("index.html: wanted the picture of the link preview, %q, to be a file of the site, got %v", m[1], err)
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

// overTheNet returns the policy of the page of a game played over the net: the game's policy, and
// the studio's relay, which answers pages of the site. rustwake's page holds its co-op room open as
// a socket, which a policy names by wss apart from https.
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
	// browser compiles the game's WebAssembly, and the relay for a game played over the net
	// (overTheNet). No other page has a rule of its own.
	game := strings.Replace(all["Content-Security-Policy"], "script-src 'self' ", "script-src 'self' 'wasm-unsafe-eval' ", 1)
	net := map[string]bool{}
	for _, g := range list(t) {
		net[g.Name] = strings.Contains(g.Players, "net")
	}
	for _, name := range pages {
		path := "/" + strings.TrimSuffix(name, ".html")
		got := rule(t, path)
		switch {
		case plays(read(t, "site", name)):
			want, also := game, ""
			if g := strings.TrimSuffix(name, ".html"); net[g] {
				want, also = overTheNet(game, g), " and the relay"
			}
			if _, off := got["! Content-Security-Policy"]; !off || got["Content-Security-Policy"] != want || len(got) != 2 {
				t.Errorf("_headers: %s plays its game, so wanted it to take the policy off and set it again with 'wasm-unsafe-eval'%s and nothing else, got %v", path, also, got)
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
		"a form":                       regexp.MustCompile(`<form\b`),
	}
	for _, name := range pages {
		page := read(t, "site", name)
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

// The front page lists every game once, in a row and on a screen, and the line under the
// listing counts them, so the line under the sign never has to. A program that holds several
// games is not a row: its games are.
func TestTheListingHoldsEveryGameAndCountsThem(t *testing.T) {
	index, gs := read(t, "site", "index.html"), games.Rows(list(t))
	if got := strings.Count(index, `<a class="row"`); got != len(gs) {
		t.Errorf("wanted %d rows in the listing, got %d", len(gs), got)
	}
	if got := strings.Count(index, `<div class="att"`); got != len(gs) {
		t.Errorf("wanted %d screens beside the listing, got %d", len(gs), got)
	}
	if got := strings.Count(index, `<div class="att" hidden>`); got != len(gs)-1 {
		t.Errorf("wanted every screen but the first hidden until its row is chosen, got %d hidden", got)
	}
	want := fmt.Sprintf("%d games.", len(gs))
	if len(gs) == 1 {
		want = "1 game."
	}
	if !strings.Contains(index, want+" Up and down to choose") {
		t.Errorf("wanted the line under the listing to say %q", want)
	}
	last := -1
	for _, g := range games.ByName(gs) {
		i := strings.Index(index, `<a class="row" href="/`+g.Name)
		if i < 0 {
			t.Errorf("wanted a row for %s", g.Name)
		}
		if i < last {
			t.Errorf("wanted the rows from A to Z, found %s out of place", g.Name)
		}
		last = i
	}
}

// A program that holds several games has a short page of its own: it shows its own recording,
// with the pause every moving screen has, lists its games, each a link to the game's page, says
// how to install it, and plays nothing, since each game plays in its own.
func TestAProgramThatHoldsGamesHasAPageThatListsThem(t *testing.T) {
	all := list(t)
	for _, p := range games.Programs(all) {
		held := games.RowsOf(all, p.Name)
		if len(held) == 0 {
			continue
		}
		page := read(t, "site", p.Name+".html")
		if plays(page) || strings.Contains(page, `id="play"`) {
			t.Errorf("%s.html: wanted a page that plays nothing", p.Name)
		}
		var links []string
		for _, g := range held {
			links = append(links, `<a href="/`+g.Name+`">`+g.Name+`</a>`)
		}
		for _, want := range []string{
			`<img class="pic" src="/media/` + p.Name + `/` + p.Name + `.png"`, `<img class="pic moving" src="/media/` + p.Name + `/` + p.Name + `.gif"`, `<label for="hold" class="hold">pause</label>`,
			"Its rows: " + strings.Join(links, ", ") + ".", "</span> tty1 install " + p.Name + "</p>",
		} {
			if !strings.Contains(page, want) {
				t.Errorf("%s.html: wanted %s", p.Name, want)
			}
		}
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
		if name = strings.TrimSpace(name); name != "" && !strings.Contains(full, "<li>"+name+"</li>") {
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
	"content": true, "position": true, "inset": true, "pointer-events": true, "border-radius": true,
	"box-shadow": true, "background": true, "display": true,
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
			case prop == "box-shadow" && (!window || !regexp.MustCompile(`^0 0 0 \d+px #000$`).MatchString(val)):
				t.Errorf("style.css: wanted a shadow only on the window, and only to black out the corners outside it, got %s: %s", r.sel, val)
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

// Nothing on a page reaches under the glass's rounded corners: at every width the page's inset,
// its padding, is at least the corner's radius, and the shadow that blacks out the corners
// reaches as far as the radius does. The padding, the radius and the shadow are each read where
// the test knows them and refused anywhere else, so none can change at a width it does not check,
// and no other rule names the tube, so none can pull the page past its padding.
func TestThePageStaysClearOfTheGlasssCorners(t *testing.T) {
	rules, _ := parseCSS(read(t, "site", "style.css"))
	breakpoint := regexp.MustCompile(`^@media \(max-width: (\d+)px\)$`)
	tube := regexp.MustCompile(`\.tube($|[^\w-])`)
	var pad, wide, narrow, spread, below string
	for _, r := range rules {
		ps := parts(r.sel)
		at := strings.Join(r.conds, " ")
		if slices.ContainsFunc(ps, tube.MatchString) {
			if r.sel != ".tube" || at != "" || pad != "" {
				t.Errorf("style.css: wanted .tube named only in its own rule, at top level, got %q under %q", r.sel, at)
			}
			for _, d := range r.decls {
				if d[0] == "padding" && pad == "" {
					pad = d[1]
				} else if strings.HasPrefix(d[0], "padding") {
					t.Errorf("style.css: wanted .tube's padding set once, got %s: %s", d[0], d[1])
				}
			}
		}
		window := slices.Contains(ps, "body::after")
		if !slices.ContainsFunc(ps, func(p string) bool { return mayStyle(p, "body::after") }) {
			continue
		}
		for _, d := range r.decls {
			switch {
			case d[0] != "border-radius" && d[0] != "box-shadow":
			case window && d[0] == "border-radius" && at == "" && wide == "":
				wide = d[1]
			case window && d[0] == "border-radius" && len(r.conds) == 1 && breakpoint.MatchString(at) && narrow == "":
				narrow, below = d[1], breakpoint.FindStringSubmatch(at)[1]
			case window && d[0] == "box-shadow" && at == "" && spread == "":
				spread = d[1]
			default:
				t.Errorf("style.css: wanted the window's %s set on body::after, at top level and under its one breakpoint, got %s in %q under %q", d[0], d[1], r.sel, at)
			}
		}
	}
	pads := regexp.MustCompile(`^(\d+)px clamp\((\d+)px, ([\d.]+)vw, (\d+)px\) (\d+)px$`).FindStringSubmatch(pad)
	px := regexp.MustCompile(`^(\d+)px$`)
	shadow := regexp.MustCompile(`^0 0 0 (\d+)px #000$`).FindStringSubmatch(spread)
	if pads == nil || !px.MatchString(wide) || !px.MatchString(narrow) || shadow == nil {
		t.Fatalf("style.css: wanted .tube's padding as top, clamp() for the sides and bottom, the glass's radius, wide and under its breakpoint, and its corners' shadow; got %q, %q, %q, %q", pad, wide, narrow, spread)
	}
	num := func(s string) float64 {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 64)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	top, least, vw, most, bottom := num(pads[1]), num(pads[2]), num(pads[3]), num(pads[4]), num(pads[5])
	// The sides grow with the window, so each range is narrowest at its narrowest window.
	for _, c := range []struct {
		widths       string
		side, radius float64
	}{
		{"up to " + below + " px", least, num(narrow)},
		{"wider than " + below + " px", min(max(least, vw*(num(below)+1)/100), most), num(wide)},
	} {
		for _, inset := range []float64{top, c.side, bottom} {
			if inset < c.radius {
				t.Errorf("style.css: %s, wanted the page at least %.0f px inside the window, the glass's radius, got %.1f", c.widths, c.radius, inset)
			}
		}
		if num(shadow[1]) < c.radius {
			t.Errorf("style.css: %s, wanted the corners' shadow to reach the glass's radius, %.0f px, got %s px", c.widths, c.radius, shadow[1])
		}
	}
}

// narrowCells is how many of VT323's cells a line holds in a phone's window, 390 px wide: the
// 350 px inside .tube's least padding, 20 px a side, over a cell of 0.4 em at 23 px.
const narrowCells = 38

// wider gives what on a page could make it wider than a phone's window, under the rules of a
// stylesheet at top level: a pre that scrolls in no box of its own, since its lines never wrap,
// and a run of text longer than narrowCells that no line can break. A run ends at a space and at
// a box: an element neither inline by its tag nor by the stylesheet, or one a flex or grid lays
// out. overflow-wrap breaks a run, but not under white-space: nowrap, nor in a table cell, which
// widens to its longest word unless overflow-wrap is anywhere. Only selectors of tags and
// classes apart by spaces are read: a part spelled with anything else names no element.
func wider(page string, rules []cssRule) []string {
	type elem struct {
		tag, wrap, space        string
		classes                 []string
		box, lays, scroll, cell bool
	}
	is := func(c string, e elem) bool {
		names := strings.Split(c, ".")
		return (names[0] == "" || names[0] == e.tag) && !slices.ContainsFunc(names[1:], func(n string) bool { return !slices.Contains(e.classes, n) })
	}
	styles := func(sel string, stack []elem) bool {
		want := strings.Fields(sel)
		i := len(stack) - 1
		if len(want) == 0 || !is(want[len(want)-1], stack[i]) {
			return false
		}
		for j := len(want) - 2; j >= 0; j-- {
			for i--; i >= 0 && !is(want[j], stack[i]); i-- {
			}
			if i < 0 {
				return false
			}
		}
		return true
	}
	inline := map[string]bool{"a": true, "b": true, "i": true, "code": true, "var": true, "span": true, "em": true, "strong": true, "small": true, "kbd": true, "samp": true, "abbr": true, "label": true}
	void := map[string]bool{"br": true, "img": true, "input": true, "meta": true, "link": true, "hr": true, "wbr": true, "source": true}
	class := regexp.MustCompile(`class="([^"]*)"`)
	// Only the rules at top level that set what wider reads are matched against each element.
	var kept []cssRule
	for _, r := range rules {
		if len(r.conds) == 0 && slices.ContainsFunc(r.decls, func(d [2]string) bool {
			return slices.Contains([]string{"display", "overflow-wrap", "white-space", "overflow-x"}, d[0])
		}) {
			kept = append(kept, r)
		}
	}
	var found []string
	var stack, at []elem
	var unit strings.Builder
	held := false
	flush := func() {
		if n := len([]rune(unit.String())); n > narrowCells && !at[len(at)-1].scroll {
			if e := at[len(at)-1]; held || !(e.wrap == "anywhere" || e.wrap == "break-word" && !e.cell) {
				found = append(found, fmt.Sprintf("%q, %d cells, where no line can break it", unit.String(), n))
			}
		}
		unit.Reset()
		held = false
	}
	if i := strings.Index(page, "<body"); i >= 0 {
		page = page[i:]
	}
	for _, m := range regexp.MustCompile(`<!--[\s\S]*?-->|<(/?)([a-z][a-z0-9]*)([^>]*)>|[^<]+`).FindAllStringSubmatch(page, -1) {
		tag := m[2]
		switch {
		case strings.HasPrefix(m[0], "<!--"):
		case tag == "" && len(stack) > 0:
			top := stack[len(stack)-1]
			nowrap := top.space == "nowrap"
			for _, r := range html.UnescapeString(m[0]) {
				if unicode.IsSpace(r) && !nowrap {
					flush()
					continue
				}
				if unit.Len() == 0 {
					at = slices.Clone(stack)
				}
				unit.WriteRune(r)
				held = held || nowrap
			}
		case tag == "":
		case m[1] == "/":
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i].tag == tag {
					if stack[i].box {
						flush()
					}
					stack = stack[:i]
					break
				}
			}
		case void[tag] || strings.HasSuffix(m[3], "/"):
			flush()
		default:
			e := elem{tag: tag, box: !inline[tag], cell: tag == "td" || tag == "th"}
			laid := false
			if len(stack) > 0 {
				up := stack[len(stack)-1]
				e.wrap, e.space, e.scroll, e.cell, laid = up.wrap, up.space, up.scroll, up.cell || e.cell, up.lays
			}
			if c := class.FindStringSubmatch(m[3]); c != nil {
				e.classes = strings.Fields(c[1])
			}
			probe := append(slices.Clip(stack), e)
			for _, r := range kept {
				for _, sel := range parts(r.sel) {
					if !styles(sel, probe) {
						continue
					}
					for _, d := range r.decls {
						switch d[0] {
						case "display":
							e.box, e.lays = d[1] != "inline", strings.Contains(d[1], "flex") || strings.Contains(d[1], "grid")
						case "overflow-wrap":
							e.wrap = d[1]
						case "white-space":
							e.space = d[1]
						case "overflow-x":
							e.scroll = e.scroll || d[1] == "auto" || d[1] == "scroll"
						}
					}
				}
			}
			e.box = e.box || laid
			if e.box {
				flush()
			}
			stack = append(stack, e)
			if tag == "pre" && !e.scroll {
				found = append(found, "a pre that scrolls in no box of its own")
			}
		}
	}
	flush()
	return found
}

// No page is wider than a phone's window, 390 px. A manual page is what mandoc wrote from a
// release, and may hold a word or a pre longer than a line there. The test has no browser and
// lays nothing out, so it cannot see an indent or a column, which leave a line fewer cells, text
// in another font, a box wider than its text, or a rule under @media.
func TestNoPageIsWiderThanAPhonesWindow(t *testing.T) {
	rules, _ := parseCSS(read(t, "site", "style.css"))
	for _, p := range pages {
		for _, w := range wider(read(t, "site", p), rules) {
			t.Errorf("%s: wanted nothing wider than a phone's window, %d cells, got %s", p, narrowCells, w)
		}
	}
	// What wider reads, on made-up pages: a line holds narrowCells, a word runs on through bold
	// and ends at <br> and at a box, only overflow-wrap breaks it, never under nowrap nor in a
	// cell, a box that scrolls holds all inside it, and a rule under @media is not read.
	sheet, _ := parseCSS(`.m { overflow-wrap: break-word; } .m code { white-space: nowrap; } .a { overflow-wrap: anywhere; } .s { overflow-x: auto; } .s b { overflow-x: visible; } .k { display: block; } .f { display: flex; } @media print { .m code { white-space: normal; } }`)
	long := strings.Repeat("x", narrowCells+1)
	for page, want := range map[string]bool{
		`<body><p>` + long[1:] + `</p></body>`:                                                                           false,
		`<body><p>` + long + `</p></body>`:                                                                               true,
		`<body><p><b>` + long[:9] + `</b>` + long[9:] + `</p></body>`:                                                    true,
		`<body><p>` + long[:20] + `<br>` + long[20:] + `</p></body>`:                                                     false,
		`<body><p>` + long[:20] + `<!-- -->` + long[20:] + `</p></body>`:                                                 true,
		`<body><p>` + long[:20] + `<a class="k">` + long[:20] + `</a>` + long[:20] + `</p></body>`:                       false,
		`<body><p class="f"><a>` + long[:20] + `</a><a>` + long[20:] + `</a></p></body>`:                                 false,
		`<body><p>` + strings.Repeat("&#x2588;", narrowCells) + `</p></body>`:                                            false,
		`<body><div class="m"><p>` + long + `</p></div></body>`:                                                          false,
		`<body><div class="m"><p><code><var>` + strings.Repeat("x ", narrowCells/2+1) + `</var></code></p></div></body>`: true,
		`<body><p><code>` + strings.Repeat("x ", narrowCells/2+1) + `</code></p></body>`:                                 false,
		`<body><div class="m"><table><tr><td><b>` + long + `</b></td></tr></table></div></body>`:                         true,
		`<body><div class="a"><table><tr><td>` + long + `</td></tr></table></div></body>`:                                false,
		`<body><div class="m"><pre>x</pre></div></body>`:                                                                 true,
		`<body><div class="s"><pre>` + long + `</pre></div></body>`:                                                      false,
		`<body><div class="s"><p><b>` + long + `</b></p></div></body>`:                                                   false,
	} {
		if got := wider(page, sheet); len(got) > 0 != want {
			t.Errorf("wider(%s): wanted something too wide %v, got %q", page, want, got)
		}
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
