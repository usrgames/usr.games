package games

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// row is an entry of games.json with everything a row needs, and the program it names.
func row(name, program string) string {
	p := ""
	if program != "" {
		p = `"program": "` + program + `", `
	}
	return `{"name": "` + name + `", ` + p + `"players": "1p", "blurb": "b", "about": "a", "facts": "f", "recording": "r", "keys": [["Space", "go"]]}`
}

// holder is an entry of games.json for a program that holds other games.
const holder = `{"name": "merryround", "players": "2p", "blurb": "b", "about": "a", "recording": "r"}`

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

// A program that holds games is released and has a page, but is no row: its games are the rows,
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

func TestAListThatCannotBeMadeIntoPagesIsRefused(t *testing.T) {
	for _, c := range []struct {
		what    string
		entries []string
		refused string
	}{
		{"a program no entry is", []string{row("round", "merryround")}, `its program "merryround"`},
		{"a program that is another's game", []string{`{"name": "fair", "players": "2p", "blurb": "b", "about": "a", "recording": "r"}`, holder[:len(holder)-1] + `, "program": "fair"}`, row("round", "merryround")}, `its program "merryround"`},
		{"a program with keys of its own", []string{holder[:len(holder)-1] + `, "keys": [["Space", "go"]]}`, row("round", "merryround")}, "merryround holds other games"},
		{"a program with facts of its own", []string{holder[:len(holder)-1] + `, "facts": "f"}`, row("round", "merryround")}, "merryround holds other games"},
		{"a program with a board of its own", []string{holder[:len(holder)-1] + `, "board": true}`, row("round", "merryround")}, "merryround holds other games"},
		{"a program with no recording", []string{`{"name": "merryround", "players": "2p", "blurb": "b", "about": "a"}`, row("round", "merryround")}, "merryround holds other games"},
		{"a program with no about", []string{`{"name": "merryround", "players": "2p", "blurb": "b", "recording": "r"}`, row("round", "merryround")}, "merryround holds other games"},
		{"a game with no recording", []string{holder, `{"name": "round", "program": "merryround", "players": "1p", "blurb": "b", "about": "a", "facts": "f", "keys": [["Space", "go"]]}`}, "round: a blurb"},
		{"a game named as its program", []string{holder, row("round", "merryround"), row("merryround", "")}, `"merryround" is used twice`},
	} {
		t.Run(c.what, func(t *testing.T) {
			if _, err := load(t, c.entries...); err == nil || !strings.Contains(err.Error(), c.refused) {
				t.Errorf("wanted it refused with %q, got %v", c.refused, err)
			}
		})
	}
}
