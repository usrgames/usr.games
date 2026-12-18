package games

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// row is an entry of games.json with everything a row needs, and the program it names: a game a
// program holds has a board that keeps the first go.
func row(name, program string) string {
	p := ""
	if program != "" {
		p = `"program": "` + program + `", "keeps": "first", `
	}
	return `{"name": "` + name + `", ` + p + `"players": "1p", "blurb": "b", "about": "a", "facts": "f", "recording": "r", "keys": [["Space", "go"]]}`
}

// holder is an entry of games.json for a program that holds other games.
const holder = `{"name": "merryround", "players": "2p", "blurb": "b"}`

func load(t *testing.T, entries ...string) ([]Game, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "games.json")
	if err := os.WriteFile(path, []byte("["+strings.Join(entries, ",")+"]"), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

func names(gs []Game) []string {
	var out []string
	for _, g := range gs {
		out = append(out, g.Name)
	}
	return out
}

// A program that holds games is released, but is no row and has no page: its games are the rows,
// and a game that names no program is a program of its own.
func TestAProgramHoldsTheGamesThatNameIt(t *testing.T) {
	list, err := load(t, row("rustwake", ""), holder, row("round", "merryround"), row("ringroll", "merryround"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(Rows(list)), []string{"rustwake", "round", "ringroll"}; !slices.Equal(got, want) {
		t.Errorf("Rows = %q, want %q", got, want)
	}
	if got, want := names(Programs(list)), []string{"rustwake", "merryround"}; !slices.Equal(got, want) {
		t.Errorf("Programs = %q, want %q", got, want)
	}
	if got, want := names(RowsOf(list, "merryround")), []string{"round", "ringroll"}; !slices.Equal(got, want) {
		t.Errorf("RowsOf(merryround) = %q, want %q", got, want)
	}
	if got := RowsOf(list, "rustwake"); len(got) != 0 {
		t.Errorf("RowsOf(rustwake) = %q, want none", names(got))
	}
	if got, want := Names(list), []string{"rustwake", "merryround", "tty1", "arcade"}; !slices.Equal(got, want) {
		t.Errorf("Names = %q, want %q", got, want)
	}
	for _, g := range list {
		want := g.Name
		if g.Name == "round" || g.Name == "ringroll" {
			want = "merryround"
		}
		if g.Program != want {
			t.Errorf("%s: Program = %q, want %q", g.Name, g.Program, want)
		}
	}
}

// A game with a board says what the board keeps of each player; a game with none says nothing.
func TestABoardSaysWhatItKeeps(t *testing.T) {
	best := strings.Replace(row("ringroll", "merryround"), `"keeps": "first"`, `"keeps": "best"`, 1)
	list, err := load(t, row("rustwake", ""), holder, row("round", "merryround"), best)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"", "", "first", "best"} {
		if list[i].Keeps != want {
			t.Errorf("%s: Keeps = %q, want %q", list[i].Name, list[i].Keeps, want)
		}
	}
}

// A game whose page posts its runs says so; any other plays as a guest in its page.
func TestAGameSaysWhetherItsPagePosts(t *testing.T) {
	posts := strings.Replace(row("ringroll", "merryround"), `"players"`, `"posts": true, "players"`, 1)
	list, err := load(t, holder, row("round", "merryround"), posts)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{false, false, true} {
		if list[i].Posts != want {
			t.Errorf("%s: Posts = %t, want %t", list[i].Name, list[i].Posts, want)
		}
	}
}

func TestAListThatCannotBeMadeIntoPagesIsRefused(t *testing.T) {
	for _, c := range []struct {
		what    string
		entries []string
		refused string
	}{
		{"a program no entry is", []string{row("round", "merryround")}, `its program "merryround"`},
		{"a program that is another's game", []string{`{"name": "fair", "players": "2p", "blurb": "b"}`, holder[:len(holder)-1] + `, "program": "fair"}`, row("round", "merryround")}, `its program "merryround"`},
		{"a program with keys of its own", []string{holder[:len(holder)-1] + `, "keys": [["Space", "go"]]}`, row("round", "merryround")}, "merryround holds other games"},
		{"a program with facts of its own", []string{holder[:len(holder)-1] + `, "facts": "f"}`, row("round", "merryround")}, "merryround holds other games"},
		{"a program with a recording of its own", []string{holder[:len(holder)-1] + `, "recording": "r"}`, row("round", "merryround")}, "merryround holds other games"},
		{"a program with an about of its own", []string{holder[:len(holder)-1] + `, "about": "a"}`, row("round", "merryround")}, "merryround holds other games"},
		{"a program with no blurb", []string{`{"name": "merryround", "players": "2p"}`, row("round", "merryround")}, "merryround holds other games"},
		{"a game with no recording", []string{holder, `{"name": "round", "program": "merryround", "players": "1p", "blurb": "b", "about": "a", "facts": "f", "keys": [["Space", "go"]]}`}, "round: a blurb"},
		{"a game named as its program", []string{holder, row("round", "merryround"), row("merryround", "")}, `"merryround" is used twice`},
		{"a board that keeps neither the first go nor the best", []string{holder, strings.Replace(row("round", "merryround"), `"keeps": "first"`, `"keeps": "most"`, 1)}, `round: keeps is first or best`},
		{"a game a program holds that keeps nothing", []string{holder, strings.Replace(row("round", "merryround"), `"keeps": "first", `, "", 1)}, `round: a game a program holds has a board`},
		{"a program with keeps of its own", []string{holder[:len(holder)-1] + `, "keeps": "best"}`, row("round", "merryround")}, "merryround holds other games"},
		{"a game with no board that posts", []string{strings.Replace(row("rustwake", ""), `"players"`, `"posts": true, "players"`, 1)}, "rustwake: posts is for a game with a board"},
		{"a program that holds games and posts", []string{holder[:len(holder)-1] + `, "posts": true}`, row("round", "merryround")}, "merryround: posts is for a game with a board"},
	} {
		t.Run(c.what, func(t *testing.T) {
			if _, err := load(t, c.entries...); err == nil || !strings.Contains(err.Error(), c.refused) {
				t.Errorf("wanted it refused with %q, got %v", c.refused, err)
			}
		})
	}
}
