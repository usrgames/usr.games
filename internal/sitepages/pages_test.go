// Package sitepages writes the pages of the site, the devlog's feed and the headers Cloudflare
// sends, from games.json, the notes in plan/, the manual pages games.lock.json pins and the templates beside this file. It has no code of its own outside its test: the pages are committed, Cloudflare serves
// them as they are, and no Go runs when the site is deployed.
//
// To write them again after a change to games.json, a note, a pin or a template:
//
//	go test ./internal/sitepages -run TestThePagesAreWhatTheSourceSays -update
//
// or `make site`, which also draws the brand's files.
package sitepages

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"html"
	"html/template"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/usrgames/usr.games/internal/games"
	"github.com/usrgames/usr.games/internal/plan"
)

var update = flag.Bool("update", false, "write the pages again from games.json, the notes and the templates")

func root(path string) string { return filepath.Join("..", "..", filepath.FromSlash(path)) }

// page is what a template is given.
type page struct {
	Title    string
	GoTags   template.HTML // the tags the go command reads, one go-import for every module
	Describe template.HTML // the description, and on the front page and a game's the link-preview tags
	Home     bool
	NoIndex  bool
	Scripts  []string     // the scripts the page loads, each a file of the site
	Count    string       // "3 games."
	Games    []games.Game // the rows, A to Z, as a listing prints them
	Game     *games.Game
	Others   []games.Game
	Example  string            // a game to name in the launcher's examples
	Notes    []plan.Note       // the devlog, newest first
	Contact  template.HTML     // where the notices say to write
	Play     map[string]string // the version of each game that can be played in its page
	Player   string            // the folder of glonk's player, /play/glonk/VERSION/
	Man      map[string]string // the section of each program with a manual page on the site
	Manuals  []manual          // every manual page, A to Z
	Manual   *manual           // on a manual's own page, that manual
	First    []string          // on the arcade's page, the games whose board keeps the first go
	Best     []string          // and those whose board keeps the best
}

// manual is one pinned manual page: its program, its section, the release it came in, its
// text, ready to be set in a page of the site, and whether the program has a page to link: a
// program that holds several games has none, since each of its games has its own.
type manual struct {
	Name, Section, Version string
	Body                   template.HTML
	Page                   bool
}

// manuals reads games.lock.json and returns the manual page of each release it pins, A to Z. A
// page goes on the site only as its release shipped it, and scripts/pin.sh checked that release:
// its file in man/ has to match the lock's hash, and man/ may hold nothing the lock does not name.
func manuals(t *testing.T, pins []games.Pin) []manual {
	t.Helper()
	named := map[string]bool{}
	var out []manual
	for _, pin := range pins {
		file, section := pin.Manual()
		named[file] = true
		out = append(out, manual{Name: pin.Name, Section: section, Version: pin.Version, Body: body(t, file, pinned(t, pin, file))})
	}
	files, err := os.ReadDir(root("man"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	for _, f := range files {
		if !named[f.Name()] {
			t.Errorf("man/%s is pinned by nothing in games.lock.json: remove it, or pin it with scripts/pin.sh", f.Name())
		}
	}
	return out
}

// recordings returns the programs and the games with a recording on the site: a program's
// release carries its own and one for each game it holds. A recording is served as its release
// shipped it: each file has to match the lock's hash, and site/media may hold no recording the
// lock does not name.
func recordings(t *testing.T, pins []games.Pin) map[string]bool {
	t.Helper()
	out, named := map[string]bool{}, map[string]bool{}
	for _, pin := range pins {
		for file := range pin.Files {
			// games.LoadLock lets a .gif in only with its .png.
			if stem, ext, _ := strings.Cut(file, "."); ext == "gif" || ext == "png" {
				pinned(t, pin, file)
				named[games.Path(pin.Name, pin.Version, file)] = true
				out[stem] = true
			}
		}
	}
	strays(t, named, "site/media/*/*.gif", "site/media/*/*.png")
	return out
}

// builds returns the games that can be played in a page, with the version of their pinned
// build. A build is served as its release shipped it, at an address that carries its version:
// each file has to match the lock's hash, and site/play may hold no build the lock does not name.
func builds(t *testing.T, pins []games.Pin) map[string]string {
	t.Helper()
	out, named := map[string]string{}, map[string]bool{}
	for _, pin := range pins {
		if !pin.Playable() {
			continue
		}
		out[pin.Name] = pin.Version
		for _, file := range []string{pin.Name + ".wasm.gz", "wasm_exec.js"} {
			pinned(t, pin, file)
			named[games.Path(pin.Name, pin.Version, file)] = true
		}
	}
	strays(t, named, "site/play/*/*/*")
	return out
}

// strays fails for a file that a pattern finds and the lock does not name. glonk's player, in
// site/play/glonk, is not a release of the studio's and is held by a test of its own.
func strays(t *testing.T, named map[string]bool, patterns ...string) {
	t.Helper()
	for _, pattern := range patterns {
		found, err := filepath.Glob(root(pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range found {
			rel, err := filepath.Rel(root(""), f)
			if err != nil {
				t.Fatal(err)
			}
			if rel = filepath.ToSlash(rel); !named[rel] && !strings.HasPrefix(rel, "site/play/glonk/") {
				t.Errorf("%s is pinned by nothing in games.lock.json: remove it, or pin it with scripts/pin.sh", rel)
			}
		}
	}
}

// pinned returns a pinned file as the site keeps it, and fails unless it matches its pin.
func pinned(t *testing.T, pin games.Pin, file string) []byte {
	t.Helper()
	path := games.Path(pin.Name, pin.Version, file)
	raw, err := os.ReadFile(root(path))
	if err != nil {
		t.Fatalf("games.lock.json pins %s (scripts/pin.sh %s %s writes it): %v", path, pin.Name, pin.Version, err)
	}
	if got := sha256.Sum256(raw); hex.EncodeToString(got[:]) != pin.Files[file] {
		t.Fatalf("%s is not the file games.lock.json pins: run scripts/pin.sh %s %s to pin it again", path, pin.Name, pin.Version)
	}
	return raw
}

// body returns the text of a manual page as mandoc writes it, to be set in a page of the site:
// what is between mandoc's head, with its style block the site's policy refuses, and its foot,
// which names the machine mandoc ran on. Each heading goes one level down, under the page's
// own h1.
func body(t *testing.T, file string, raw []byte) template.HTML {
	t.Helper()
	const start, end = `<div class="manual-text">`, "</div>\n<table class=\"foot\">"
	s := string(raw)
	i, j := strings.Index(s, start), strings.LastIndex(s, end)
	if i < 0 || j < i || strings.Count(s, start) != 1 {
		t.Fatalf("man/%s: wanted a page as mandoc writes it, with one %s and its foot after it", file, start)
	}
	down := strings.NewReplacer("<h1", "<h2", "</h1>", "</h2>", "<h2", "<h3", "</h2>", "</h3>")
	return template.HTML(down.Replace(s[i+len(start) : j]))
}

// contact is the address the notices give. Cloudflare rewrites an email address it finds in a
// page into a script that prints it; the two comments tell it to leave this one as written. It
// is passed as a value because html/template drops a comment written in a template.
const contact = template.HTML("<!--email_off-->hello@usr.games<!--/email_off-->")

// goTags returns one go-import tag for every module and, on a module's own page, its go-source:
// the games' pages have none, since their source is private.
// They are built here and not in a template because html/template will not fill in the content
// of a meta tag.
func goTags(modules []string, source string) template.HTML {
	var b strings.Builder
	for _, m := range modules {
		fmt.Fprintf(&b, "<meta name=\"go-import\" content=\"usr.games/%s git https://github.com/usrgames/%s\">\n", m, m)
	}
	if slices.Contains(modules, source) {
		repo := "https://github.com/usrgames/" + source
		fmt.Fprintf(&b, "<meta name=\"go-source\" content=\"usr.games/%s %s %s/tree/main{/dir} %s/blob/main{/dir}/{file}#L{line}\">\n", source, repo, repo, repo)
	}
	return template.HTML(b.String())
}

// card is what a chat or a social site shows beside a link to a page: the page's path on
// usr.games, the picture, by its path in site/, and what the picture shows.
type card struct{ at, picture, alt string }

// describe returns a page's description and, for a page with a card, its link-preview tags, with
// the size its picture really has.
func describe(t *testing.T, title, text string, c *card) template.HTML {
	t.Helper()
	meta := func(key, name, content string) string {
		return "<meta " + key + "=\"" + name + "\" content=\"" + html.EscapeString(content) + "\">\n"
	}
	out := meta("name", "description", text)
	if c != nil {
		raw, err := os.ReadFile(root("site/" + c.picture))
		if err != nil {
			t.Fatal(err)
		}
		size, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("site/%s: %v", c.picture, err)
		}
		out += meta("property", "og:type", "website") +
			meta("property", "og:url", "https://usr.games/"+c.at) +
			meta("property", "og:title", title) +
			meta("property", "og:description", text) +
			meta("property", "og:image", "https://usr.games/"+c.picture) +
			meta("property", "og:image:width", strconv.Itoa(size.Width)) +
			meta("property", "og:image:height", strconv.Itoa(size.Height)) +
			meta("property", "og:image:alt", c.alt) +
			meta("name", "twitter:card", "summary_large_image")
	}
	return template.HTML(out)
}

// feed returns the devlog as an Atom feed. A note has a day and no hour, so its time is midnight
// UTC, and the feed is as old as its newest note: nothing in it changes until a note does.
func feed(t *testing.T, notes []plan.Note) string {
	t.Helper()
	type link struct {
		Rel  string `xml:"rel,attr"`
		Type string `xml:"type,attr"`
		Href string `xml:"href,attr"`
	}
	type content struct {
		Type string `xml:"type,attr"`
		HTML string `xml:",chardata"`
	}
	type entry struct {
		Title   string  `xml:"title"`
		ID      string  `xml:"id"`
		Updated string  `xml:"updated"`
		Link    link    `xml:"link"`
		Content content `xml:"content"`
	}
	doc := struct {
		XMLName xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
		Title   string   `xml:"title"`
		ID      string   `xml:"id"`
		Updated string   `xml:"updated"`
		Author  string   `xml:"author>name"`
		Links   []link   `xml:"link"`
		Entries []entry  `xml:"entry"`
	}{
		Title:   "usr.games: the plan",
		ID:      "https://usr.games/plan",
		Updated: notes[0].Date.Format(time.RFC3339),
		Author:  "usr.games",
		Links: []link{
			{Rel: "self", Type: "application/atom+xml", Href: "https://usr.games/plan.xml"},
			{Rel: "alternate", Type: "text/html", Href: "https://usr.games/plan"},
		},
	}
	for _, n := range notes {
		var body strings.Builder
		for _, p := range n.Paras {
			if p.Command {
				body.WriteString("<pre>$ " + html.EscapeString(p.Text) + "</pre>")
			} else {
				body.WriteString("<p>" + html.EscapeString(p.Text) + "</p>")
			}
		}
		at := "https://usr.games/plan#" + n.ID
		doc.Entries = append(doc.Entries, entry{
			Title: n.Title, ID: at, Updated: n.Date.Format(time.RFC3339),
			Link:    link{Rel: "alternate", Type: "text/html", Href: at},
			Content: content{Type: "html", HTML: body.String()},
		})
	}
	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return xml.Header + string(out) + "\n"
}

// listing returns the list of games as tty1 reads it, at /etc/games.json: in games every
// program from A to Z, with what a listing shows of it and the release the site pins, as tty1
// read it before rows; in rows every row from A to Z, as the floor lists them, with the program
// it comes in, itself for a program that is one game. The launcher's `tty1 ls` is this file, so a
// game is on the floor and in the launcher from the same line of games.json, and tty1 refuses to
// install a release older than the pinned one (usrgames/tty1#16).
func listing(t *testing.T, programs, rows []games.Game, pins []games.Pin) string {
	t.Helper()
	pinned := map[string]string{}
	for _, p := range pins {
		pinned[p.Name] = p.Version
	}
	type game struct {
		Name    string `json:"name"`
		Players string `json:"players"`
		Blurb   string `json:"blurb"`
		Version string `json:"version"`
	}
	type row struct {
		Name    string `json:"name"`
		Program string `json:"program"`
		Players string `json:"players"`
		Blurb   string `json:"blurb"`
	}
	doc := struct {
		Schema int    `json:"schema"`
		Games  []game `json:"games"`
		Rows   []row  `json:"rows"`
	}{Schema: 1}
	for _, g := range programs {
		doc.Games = append(doc.Games, game{g.Name, g.Players, g.Blurb, pinned[g.Name]})
	}
	for _, g := range rows {
		doc.Rows = append(doc.Rows, row{g.Name, g.Program, g.Players, g.Blurb})
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(out) + "\n"
}

// policy is what a browser may load on every page of the site.
const policy = "default-src 'none'; script-src 'self' https://static.cloudflareinsights.com/beacon.min.js/; style-src 'self'; img-src 'self'; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// relay is the studio's relay, which answers pages of usr.games alone.
const relay = "https://relay.usr.games"

// headersAround is site/_headers around the rules of the pages that play: the policy, the account
// page's, then those rules, then the rest.
const headersAround = `# What a browser may load on usr.games: this site's own files, and the one script Cloudflare
# adds to each page at the edge to count visits, which reports back to this same address.
# Nothing written inside a page is run. A test holds the pages to this policy.
/*
  Content-Security-Policy: %s
  X-Content-Type-Options: nosniff
  Referrer-Policy: strict-origin-when-cross-origin

# The account page signs a player in at the studio's relay, so it takes the policy above off and
# sets it again with the relay, by https, and nothing else more. It plays nothing, so it compiles
# nothing.
/account
  ! Content-Security-Policy
  Content-Security-Policy: %s

# A game's page plays the game, and a browser compiles the game's WebAssembly only where the
# policy says 'wasm-unsafe-eval'. Each page that plays takes the policy above off and sets it again
# with that one word more, and a game played over the net, or whose page posts its runs for a
# player signed in on the site, may also reach the studio's relay, which answers pages of usr.games
# alone: by https, and by wss where its page holds a room open as a socket. Its scripts are still
# this site's alone. A test holds every page that plays to this, and no other page.
%s
# A game's build and glonk's player are kept at addresses that carry their version, so a browser
# may keep them for good.
/play/*
  Cache-Control: public, max-age=31536000, immutable

# The two key files are text. Left alone, one has no kind at all and the other, for its ending,
# is called a Publisher document, and a browser told not to guess would only offer to save them.
/etc/allowed_signers
  Content-Type: text/plain; charset=utf-8
/etc/release-cert.pub
  Content-Type: text/plain; charset=utf-8

# The installers are read in a browser by anyone careful before they are piped to a shell.
/install.sh
  Content-Type: text/plain; charset=utf-8
/install.ps1
  Content-Type: text/plain; charset=utf-8

# A preview is a draft, at an address of Cloudflare's: search engines are told not to list it.
https://:preview.:account.workers.dev/*
  X-Robots-Tag: noindex
`

// headers returns site/_headers, which Cloudflare sends with every answer: a rule for the account
// page, and for the page of each row that plays, in the order of games.json, giving the policy with
// 'wasm-unsafe-eval', and the relay for a row played over the net or whose page posts its runs. So
// a new row's page plays with no hand edit here.
func headers(rows []games.Game, play map[string]string) string {
	game := strings.Replace(policy, "script-src 'self' ", "script-src 'self' 'wasm-unsafe-eval' ", 1)
	var b strings.Builder
	for _, g := range rows {
		if play[g.Name] == "" {
			continue
		}
		p := game
		if strings.Contains(g.Players, "net") || g.Posts {
			reach := relay
			// rustwake's page holds its co-op room open as a socket, which a policy names apart.
			if g.Name == "rustwake" {
				reach += " wss://relay.usr.games"
			}
			p = strings.Replace(p, "connect-src 'self'", "connect-src 'self' "+reach, 1)
		}
		fmt.Fprintf(&b, "/%s\n  ! Content-Security-Policy\n  Content-Security-Policy: %s\n", g.Name, p)
	}
	account := strings.Replace(policy, "connect-src 'self'", "connect-src 'self' "+relay, 1)
	return fmt.Sprintf(headersAround, policy, account, b.String())
}

// boards returns the rows the arcade's page names by what their board keeps: first, those that
// keep the first go of the day, then those that keep the best, each in the order of games.json.
// breakshot is left out: its board, which pays, has a paragraph of its own there.
func boards(rows []games.Game) (first, best []string) {
	for _, g := range rows {
		switch {
		case g.Name == "breakshot":
		case g.Keeps == "first":
			first = append(first, g.Name)
		case g.Keeps == "best":
			best = append(best, g.Name)
		}
	}
	return first, best
}

// templates returns the pages' templates.
func templates(t *testing.T) *template.Template {
	t.Helper()
	tmpl, err := template.New("").Funcs(template.FuncMap{
		// The width a drawn name is given in a page: ten units a cell, six cells a letter.
		"namew": func(name string, more int) int { return (len(name) + more) * 60 },
		// Whether i is the last place in a list, where a list of names says "and".
		"last": func(i int, list []string) bool { return i == len(list)-1 },
	}).ParseGlob(filepath.Join("templates", "*.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	return tmpl
}

// pages returns every made text file of the site, the pages, the feed, the list of games and the
// headers, by its path in site/.
func pages(t *testing.T) map[string]string {
	t.Helper()
	list, err := games.Load(root("games.json"))
	if err != nil {
		t.Fatal(err)
	}
	tmpl := templates(t)

	notes, err := plan.Load(root("plan"))
	if err != nil {
		t.Fatal(err)
	}

	rows, programs := games.Rows(list), games.Programs(list)
	sorted := games.ByName(rows)
	count := fmt.Sprintf("%d games.", len(rows))
	if len(rows) == 1 {
		count = "1 game."
	}
	pins, err := games.LoadLock(root("games.lock.json"), list)
	if err != nil {
		t.Fatal(err)
	}
	mans, rec, built := manuals(t, pins), recordings(t, pins), builds(t, pins)
	for i := range mans {
		mans[i].Page = games.RowsOf(list, mans[i].Name) == nil
	}
	// A game plays in its page in its program's build, opened at that game.
	play := map[string]string{}
	for _, g := range rows {
		if v := built[g.Program]; v != "" {
			play[g.Name] = v
		}
	}
	kept, err := filepath.Glob(root("site/play/glonk/*"))
	if err != nil || len(kept) != 1 {
		t.Fatalf("wanted one version of glonk's player in site/play/glonk (scripts/player.sh keeps it), got %v %v", kept, err)
	}
	player := "/play/glonk/" + filepath.Base(kept[0]) + "/"
	// A game's screens show its recording and nothing else, so a game without one is not listed.
	// A program that holds games is no row and has no screen.
	for _, g := range rows {
		if !rec[g.Name] {
			t.Fatalf("games.json: %s has no recording pinned in %s's release: list a game once a release with its recording is pinned (scripts/pin.sh)", g.Name, g.Program)
		}
	}
	man := map[string]string{}
	for _, m := range mans {
		man[m.Name] = m.Section
	}
	base := func(title, text, source string) page {
		return page{Title: title, GoTags: goTags(games.GoModules, source), Describe: describe(t, title, text, nil), Games: sorted, Count: count, Example: programs[0].Name, Play: play, Player: player, Man: man}
	}

	out := map[string]string{}
	render := func(path, name string, p page) {
		var b bytes.Buffer
		if err := tmpl.ExecuteTemplate(&b, name, p); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		out[path] = b.String()
	}

	const pitch = "Games that run in your terminal. Play them here, or take them home. Free play."
	home := base("usr.games: an arcade in your terminal", pitch, "")
	home.Home, home.Scripts = true, []string{"/floor.js"}
	home.Describe = describe(t, home.Title, pitch, &card{"", "card.png", "The sign #!/usr/games in green cells on a dark screen, and under it: an arcade in your terminal. free play."})
	render("index.html", "index", home)

	for i := range sorted {
		g := sorted[i]
		p := base(g.Name+"(6): usr.games", g.Blurb, g.Name)
		p.Game = &g
		p.Describe = describe(t, p.Title, g.Blurb, &card{g.Name, "media/" + g.Name + "/" + g.Name + ".png", g.Recording})
		if play[g.Name] != "" {
			p.Scripts = []string{"/play.js"}
		}
		for _, other := range sorted {
			if other.Name != g.Name {
				p.Others = append(p.Others, other)
			}
		}
		render(g.Name+".html", "game", p)
	}
	render("tty1.html", "tty1", base("tty1: the usr.games launcher", "One command that opens the arcade, installs the games, keeps them current, and starts them.", "tty1"))
	arcade := base("arcade: the usr.games server", "What the arcade's server does, and what it keeps.", "arcade")
	arcade.First, arcade.Best = boards(rows)
	render("arcade.html", "arcade", arcade)
	render("terminals.html", "terminals", base("Bring a good terminal: usr.games", "Which terminals show the games at their best, and what you see in the others.", ""))
	index := base("The manual: usr.games", "The manual pages of the games and of tty1, as each release ships them.", "")
	index.Manuals = mans
	render("man.html", "manindex", index)
	for i := range mans {
		m := &mans[i]
		name := m.Name + "(" + m.Section + ")"
		p := base("The manual of "+name+": usr.games", "The manual page of "+name+", as its release "+m.Version+" ships it.", "")
		p.Manual = m
		render("man/"+m.Name+".html", "man", p)
	}
	devlog := base("The plan: usr.games", "What we are building at usr.games, one part at a time. Newest first.", "")
	devlog.Notes = notes
	render("plan.html", "plan", devlog)
	out["plan.xml"] = feed(t, notes)
	out["etc/games.json"] = listing(t, games.ByName(programs), sorted, pins)
	privacy := base("Privacy: usr.games", "What usr.games keeps about its visitors and players: almost nothing.", "")
	privacy.Contact = contact
	render("privacy.html", "privacy", privacy)
	terms := base("Terms: usr.games", "The house rules of usr.games: free games, what you may do with them, a relay for playing matches, and scores, matches, tickets and prizes.", "")
	terms.Contact = contact
	render("terms.html", "terms", terms)
	account := base("Your account: usr.games", "Sign in to keep your scores on the day's boards. There is no password: we mail you a code.", "")
	account.Scripts = []string{"/account.js"}
	render("account.html", "account", account)
	missing := base("No such file or directory: usr.games", "Nothing lives at this address.", "")
	missing.NoIndex = true
	render("404.html", "404", missing)
	out["_headers"] = headers(rows, play)
	return out
}

func TestThePagesAreWhatTheSourceSays(t *testing.T) {
	for path, want := range pages(t) {
		file := root("site/" + path)
		if *update {
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(want), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		got, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("wanted site/%s (run with -update to write it): %v", path, err)
			continue
		}
		if string(got) != want {
			t.Errorf("site/%s is not what its source says (run with -update, or `make site`, to write it again)", path)
		}
	}
}

// A page or a feed in site/ that nothing here writes was made by hand or left behind by a game
// that has gone: either way it would be served, and stale.
func TestEveryPageOfTheSiteIsWrittenHere(t *testing.T) {
	made := pages(t)
	var found []string
	for _, pattern := range []string{"site/*.html", "site/*.xml", "site/man/*.html"} {
		files, err := filepath.Glob(root(pattern))
		if err != nil {
			t.Fatal(err)
		}
		found = append(found, files...)
	}
	for _, file := range found {
		rel, err := filepath.Rel(root("site"), file)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := made[filepath.ToSlash(rel)]; !ok {
			t.Errorf("site/%s is written by nothing here: remove it, or add it to the pages", filepath.ToSlash(rel))
		}
	}
}

// A new row's pull request is its row in games.json and its pin, and no hand edit: the headers
// give its page the policy of a page that plays, with the relay for a game played over the net,
// and the arcade's page names it by what its board keeps. Tried on games.json with one made-up
// row more, which needs no pin.
func TestANewRowIsOnlyItsRow(t *testing.T) {
	list, err := games.Load(root("games.json"))
	if err != nil {
		t.Fatal(err)
	}
	rows, play := games.Rows(list), map[string]string{}
	for _, g := range rows {
		play[g.Name] = "v1.0.0"
	}
	more := append(slices.Clone(rows), games.Game{Name: "throwaway", Program: "merryround", Players: "2p net", Keeps: "best"})

	was := headers(rows, play)
	if got := headers(more, play); got != was {
		t.Errorf("wanted no rule for a row whose page does not play, got:\n%s", got)
	}
	ringroll := regexp.MustCompile(`(?m)^/ringroll\n(?:  .*\n)+`).FindString(was)
	if ringroll == "" {
		t.Fatal("_headers: wanted a rule for ringroll, a row played over the net")
	}
	want := strings.Replace(was, "\n# A game's build", strings.Replace(ringroll, "/ringroll", "/throwaway", 1)+"\n# A game's build", 1)
	play["throwaway"] = "v1.0.0"
	if got := headers(more, play); got != want {
		t.Errorf("wanted the new row's page given the rule ringroll's has, after the others, got:\n%s", got)
	}

	var p page
	if p.First, p.Best = boards(more); !slices.Contains(p.Best, "throwaway") {
		t.Errorf("wanted the new row among the boards that keep the best, got %q and %q", p.First, p.Best)
	}
	var b bytes.Buffer
	if err := templates(t).ExecuteTemplate(&b, "arcade", p); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), " and throwaway, where your best does. None earns tickets yet.") {
		t.Errorf("wanted the arcade's page to name the new row last of the boards that keep the best, got:\n%s", b.String())
	}
}
