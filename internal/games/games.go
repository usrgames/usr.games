// Package games reads games.json, the one list of what is in /usr/games. The pages, the drawn
// names and the tags the go command reads are all made from it, so a new game is one new entry.
//
// An entry is a row of the listing, a game with its own page, and most are a program too, released
// on their own. A program that holds several games is an entry of its own that its games name as
// their program: it is released and installed, but is not a row and has no page, since to a
// player each of its games is a game of its own.
package games

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
)

// Game is one entry of games.json, in the order the games were added.
type Game struct {
	Name string `json:"name"`
	// Program is the release the game comes in: in games.json the program that holds it with
	// others, and after Load the game's own name where games.json gives none.
	Program string      `json:"program,omitempty"`
	Players string      `json:"players"`
	Blurb   string      `json:"blurb"`
	About   string      `json:"about"`
	Facts   string      `json:"facts"`
	Keys    [][2]string `json:"keys"`
	// Recording says what the game's recording shows, for anyone who cannot see it. A game is
	// listed only once a release with its recording is pinned, so every row has one.
	Recording string `json:"recording"`
	// Cells is the size the game plays at in its page, columns by rows: 160 by 53 if not given,
	// the most at which both games held their frame rate, and breakshot its sound, in Chrome on
	// 2026-11-29 (#53); at 200 by 66 they stuttered. A game whose drawing costs more for each cell
	// plays smaller, and so faster.
	Cells [2]int `json:"cells,omitempty"`
	// Keeps says what a game's day board keeps of each player: "first", their first go of the
	// day, or "best", their best. A game with no board has none; a game a program holds always has
	// one. The wall shows it as the game's tag, and the arcade's page names each game by it.
	Keeps string `json:"keeps,omitempty"`
	// Posts says the game's page may post its runs to its board for a player signed in on the
	// site: play.js asks the relay for a pass and hands it to the game, and the page may reach the
	// relay. A row without it plays as a guest in its page, a new row among them, until a release
	// of it is known to post from a page.
	Posts bool `json:"posts,omitempty"`
}

// PlaySize returns the size the game plays at in its page: columns, then rows.
func (g Game) PlaySize() [2]int {
	if g.Cells == [2]int{} {
		return [2]int{160, 53}
	}
	return g.Cells
}

// Tools are the studio's modules that are not games: the launcher and the server.
var Tools = []string{"tty1", "arcade"}

// Load reads the list at path and refuses one a page could not be made from.
func Load(path string) ([]Game, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var list []Game
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	holds, seen := map[string]bool{}, map[string]bool{}
	for _, g := range list {
		if g.Program != "" && g.Program != g.Name {
			holds[g.Program] = true
		}
	}
	for i, g := range list {
		switch {
		case g.Name == "" || strings.Trim(g.Name, "abcdefghijklmnopqrstuvwxyz") != "":
			return nil, fmt.Errorf("%s: a name is lowercase letters only, got %q", path, g.Name)
		case seen[g.Name] || slices.Contains(Tools, g.Name):
			return nil, fmt.Errorf("%s: the name %q is used twice", path, g.Name)
		case !slices.Contains([]string{"1p", "2p", "2p net", "net"}, g.Players):
			return nil, fmt.Errorf("%s: %s: players is 1p, 2p, 2p net or net, got %q", path, g.Name, g.Players)
		case g.Program != "" && g.Program != g.Name && !slices.ContainsFunc(list, func(p Game) bool { return p.Name == g.Program && (p.Program == "" || p.Program == p.Name) }):
			return nil, fmt.Errorf("%s: %s: its program %q is not an entry that names no program of its own", path, g.Name, g.Program)
		case holds[g.Name] && (g.Blurb == "" || g.About != "" || g.Recording != "" || g.Facts != "" || len(g.Keys) != 0 || g.Cells != [2]int{} || g.Keeps != ""):
			return nil, fmt.Errorf("%s: %s holds other games: it needs a blurb, which tty1's list shows, and has no about, facts, recording, keys, cells or keeps, which its games have on their pages", path, g.Name)
		case !holds[g.Name] && (g.Blurb == "" || g.About == "" || g.Facts == "" || g.Recording == "" || len(g.Keys) == 0):
			return nil, fmt.Errorf("%s: %s: a blurb, an about, facts, a recording and keys are all needed", path, g.Name)
		case g.Cells != [2]int{} && (g.Cells[0] < 80 || g.Cells[0] > 240 || g.Cells[1] < 24 || g.Cells[1] > 80):
			return nil, fmt.Errorf("%s: %s: cells is columns from 80 to 240 and rows from 24 to 80, got %v", path, g.Name, g.Cells)
		case !slices.Contains([]string{"", "first", "best"}, g.Keeps):
			return nil, fmt.Errorf("%s: %s: keeps is first or best, or left out for a game with no board, got %q", path, g.Name, g.Keeps)
		case g.Posts && g.Keeps == "":
			return nil, fmt.Errorf("%s: %s: posts is for a game with a board, so keeps is first or best", path, g.Name)
		// A program's game is a row only with a board (its registered.json), so it says what it keeps.
		case g.Program != "" && g.Program != g.Name && !holds[g.Name] && g.Keeps == "":
			return nil, fmt.Errorf("%s: %s: a game a program holds has a board, so keeps is first or best", path, g.Name)
		}
		seen[g.Name] = true
		if g.Program == "" {
			list[i].Program = g.Name
		}
	}
	return list, nil
}

// RowsOf returns the games a program holds, in the order they were added: none for a program
// that is a game of its own.
func RowsOf(list []Game, program string) []Game {
	var out []Game
	for _, g := range list {
		if g.Program == program && g.Name != program {
			out = append(out, g)
		}
	}
	return out
}

// Rows returns the games the listing shows, each with its own page, in the order they were added:
// every entry but a program that holds others.
func Rows(list []Game) []Game {
	var out []Game
	for _, g := range list {
		if len(RowsOf(list, g.Name)) == 0 {
			out = append(out, g)
		}
	}
	return out
}

// Programs returns what is released and installed, in the order it was added: every entry that
// is no other's game.
func Programs(list []Game) []Game {
	var out []Game
	for _, g := range list {
		if g.Program == g.Name {
			out = append(out, g)
		}
	}
	return out
}

// ByName returns the games from A to Z, the order a listing prints them in.
func ByName(list []Game) []Game {
	out := slices.Clone(list)
	slices.SortFunc(out, func(a, b Game) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// GoModules are the modules the site answers the go command for: tty1 alone, since the games'
// and the arcade's source is private (usrgames/usr.games#33), and `go install` of them ends.
var GoModules = []string{"tty1"}

// Names returns every program the site may pin a release of: the programs in the order they
// were added, then the tools.
func Names(list []Game) []string {
	var out []string
	for _, g := range Programs(list) {
		out = append(out, g.Name)
	}
	return append(out, Tools...)
}
