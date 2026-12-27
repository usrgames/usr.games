package sitecheck

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// The installer, site/install.sh, is what the front page's one line pipes to sh, and
// site/install.ps1 is its twin for Windows. Each carries the root's key in itself, so that no
// download and no variable can change whose signature it accepts, and that key has to be the one
// the site publishes.
func TestTheInstallersTrustTheSitesRootKeyAlone(t *testing.T) {
	var published []string
	for _, line := range strings.Split(read(t, "site", "etc", "allowed_signers"), "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			published = append(published, line)
		}
	}
	// A download cut short must run nothing, so the one line that runs anything is the last: a call
	// of main, or the end of the block that holds everything.
	for _, c := range []struct{ name, root, last string }{
		{"install.sh", "root='", `main "$@"`},
		{"install.ps1", "$root = '", "}"},
	} {
		script := read(t, "site", c.name)
		var carried []string
		lines := strings.Split(strings.TrimRight(script, "\n"), "\n")
		for _, line := range lines {
			if key, ok := strings.CutPrefix(strings.TrimSpace(line), c.root); ok {
				carried = append(carried, strings.TrimSuffix(key, "'"))
			}
		}
		if len(published) != 1 || !slices.Equal(carried, published) {
			t.Errorf("%s: wanted the one key of allowed_signers, %q, got %q", c.name, published, carried)
		}
		if last := lines[len(lines)-1]; last != c.last {
			t.Errorf("%s: wanted its last line to be %s, got %q", c.name, c.last, last)
		}
		// Someone careful reads it before piping it to a shell, so a browser shows it.
		if got := headers(t, "/"+c.name)["Content-Type"]; !strings.HasPrefix(got, "text/plain") {
			t.Errorf("_headers: wanted /%s served as text/plain, got %q", c.name, got)
		}
	}
}

// Nothing outside the Windows installer changes whose signature it takes: the key is written down
// once and read once, and the variables it reads are these alone.
func TestTheWindowsInstallerReadsNoKeyFromOutside(t *testing.T) {
	script := read(t, "site", "install.ps1")
	if n := strings.Count(script, "$root"); n != 2 {
		t.Errorf("install.ps1: wanted $root set once and used once, got it %d times", n)
	}
	reads := regexp.MustCompile(`(?i)\benv:\w+`).FindAllString(script, -1)
	slices.Sort(reads)
	if want := []string{"env:LOCALAPPDATA", "env:NO_COLOR", "env:PROCESSOR_ARCHITECTURE", "env:PROCESSOR_ARCHITEW6432", "env:Path", "env:SystemRoot", "env:TTY1_RELEASES"}; !slices.Equal(slices.Compact(reads), want) {
		t.Errorf("install.ps1: wanted it to read %q and no other variable, got %q", want, slices.Compact(reads))
	}
}

// PowerShell 5.1 reads a script in whatever alphabet the machine is set to, and `exit` in a script
// piped to iex closes the player's window.
func TestTheWindowsInstallerIsPlainAndNeverExits(t *testing.T) {
	for i, line := range strings.Split(read(t, "site", "install.ps1"), "\n") {
		if strings.ContainsFunc(line, func(r rune) bool { return r < ' ' || r > '~' }) {
			t.Errorf("install.ps1:%d: wanted plain ASCII and no tab, got %q", i+1, line)
		}
		if code, _, _ := strings.Cut(line, "#"); regexp.MustCompile(`(?i)\bexit\b`).MatchString(code) {
			t.Errorf("install.ps1:%d: wanted no exit, got %q", i+1, line)
		}
	}
}

// What the installer does, run as a player runs it, piped to sh. It is tried on a copy of tty1's
// latest real release, with its archives, in the folder TTY1_RELEASE names, which CI downloads
// and runs this by name, and on the relay's release kept in testdata. Every sh and dash the
// machine has runs every case.
func TestTheInstaller(t *testing.T) {
	tty1, relay := os.Getenv("TTY1_RELEASE"), kept("relay")
	if tty1 == "" {
		t.Skip("TTY1_RELEASE names no copy of tty1's latest release, with its archives")
	}
	eachShell(t, func(t *testing.T, shell string) { installerCases(t, shell, tty1, relay) })
}

func installerCases(t *testing.T, shell, tty1, relay string) {
	t.Run("it installs, and installs again", func(t *testing.T) {
		tr := newTrial(t, shell, tty1)
		for range 2 {
			status, out, errs := tr.run()
			if status != 0 || !strings.Contains(out, "tty1 "+tr.version+" is installed, at "+tr.self()+".") {
				t.Fatalf("wanted tty1 %s installed, got %d: %q %q", tr.version, status, out, errs)
			}
			tr.installed()
		}
	})

	t.Run("a manifest with one byte changed", func(t *testing.T) {
		tr := newTrial(t, shell, tty1)
		before := tr.installFirst()
		manifest := filepath.Join(tr.latest(), "manifest.json")
		b, err := os.ReadFile(manifest)
		if err != nil {
			t.Fatal(err)
		}
		b[len(b)/2] ^= 1
		write(t, manifest, b, 0o644)
		tr.refused("The release's signature is not the studio's")
		if !bytes.Equal(tr.installed(), before) {
			t.Error("wanted the tty1 installed before left as it was")
		}
	})

	t.Run("an archive other than the one signed for, that would leave a mark if run", func(t *testing.T) {
		tr := newTrial(t, shell, tty1)
		before := tr.installFirst()
		mark := filepath.Join(t.TempDir(), "ran")
		write(t, tr.archive(), gzipped(t, "./tty1", "#!/bin/sh\ntouch '"+mark+"'\necho tty1 v9.9.9\n"), 0o644)
		tr.refused("The archive downloaded is not the one the studio signed for")
		if _, err := os.Stat(mark); !errors.Is(err, os.ErrNotExist) {
			t.Error("wanted nothing of the archive run, and it was")
		}
		if !bytes.Equal(tr.installed(), before) {
			t.Error("wanted the tty1 installed before left as it was")
		}
	})

	// A tty1 the studio signed that cannot start here, as Linux's cannot without glibc, is tried
	// beside where it goes and never takes the place of one that can. The release's own is made
	// unable to start: Go's runtime stops before main on a malformed GOMEMLIMIT.
	t.Run("a tty1 that cannot start on this machine, on a new one and over an earlier tty1", func(t *testing.T) {
		tr := newTrial(t, shell, tty1)
		tr.env = []string{"GOMEMLIMIT=malformed"}
		says := "tty1 " + tr.version + " does not run on this machine, so nothing was installed."
		tr.refused(says)
		if left, _ := os.ReadDir(filepath.Dir(tr.self())); len(left) != 0 {
			t.Errorf("wanted no tty1 and nothing else left in %s, got %d entries", filepath.Dir(tr.self()), len(left))
		}
		earlier := []byte("#!/bin/sh\necho tty1 v0.0.1\n")
		write(t, tr.self(), earlier, 0o755)
		tr.refused(says)
		if !bytes.Equal(readFile(t, tr.self()), earlier) {
			t.Error("wanted the tty1 installed before left as it was")
		}
		if left, _ := os.ReadDir(filepath.Dir(tr.self())); len(left) != 1 {
			t.Errorf("wanted the earlier tty1 alone in its folder, got %d entries", len(left))
		}
	})

	// The temporary folder may be mounted noexec, as /tmp often is on a hardened Linux, so the new
	// tty1 is not tried there. Here tar and chmod leave nothing in that folder allowed to run.
	t.Run("a temporary folder where nothing may run", func(t *testing.T) {
		tr := newTrial(t, shell, tty1)
		real := map[string]string{}
		for _, name := range []string{"tar", "chmod"} {
			path, err := exec.LookPath(name)
			if err != nil {
				t.Fatal(err)
			}
			real[name] = path
		}
		for name, path := range real {
			tr.path = tool(t, name, "'"+path+"' \"$@\" || exit\nfind \"$TMPDIR\" -type f -exec '"+real["chmod"]+"' a-x {} +\n") + ":" + tr.path
		}
		if status, out, errs := tr.run(); status != 0 || !strings.Contains(out, "tty1 "+tr.version+" is installed, at "+tr.self()+".") {
			t.Fatalf("wanted tty1 %s installed, got %d: %q %q", tr.version, status, out, errs)
		}
		tr.installed()
	})

	// mv would put the new tty1 inside a folder named tty1, and the install would seem to succeed.
	t.Run("a folder where tty1 goes", func(t *testing.T) {
		tr := newTrial(t, shell, tty1)
		kept := filepath.Join(tr.self(), "kept")
		write(t, kept, []byte("kept\n"), 0o644)
		tr.refused("tty1 could not be put in " + filepath.Dir(tr.self()) + ". An earlier tty1 there is as it was.")
		if left, _ := os.ReadDir(filepath.Dir(tr.self())); len(left) != 1 || left[0].Name() != "tty1" {
			t.Errorf("wanted the folder tty1 alone in its folder, got %v", left)
		}
		if left, _ := os.ReadDir(tr.self()); len(left) != 1 || !bytes.Equal(readFile(t, kept), []byte("kept\n")) {
			t.Errorf("wanted the folder tty1 to hold its one file as it was, got %v", left)
		}
	})

	t.Run("the relay's release, which the studio signed, in the place of tty1's", func(t *testing.T) {
		tr := newTrial(t, shell, relay)
		tr.refused("not as a release of tty1")
		tr.nothing()
	})

	t.Run("an ssh-keygen that cannot check signatures", func(t *testing.T) {
		tr := newTrial(t, shell, tty1)
		tr.path = tool(t, "ssh-keygen", "echo 'unknown option -- Y' >&2\nexit 1\n") + ":" + tr.path
		if errs := tr.refused("this ssh-keygen cannot check it"); !strings.Contains(errs, "unknown option -- Y") {
			t.Errorf("wanted what ssh-keygen said shown, got %q", errs)
		}
		tr.nothing()
	})

	for _, m := range []struct{ system, processor, says string }{
		{"FreeBSD", "amd64", "There is no build of tty1 for FreeBSD."},
		{"Linux", "riscv64", "There is no build of tty1 for riscv64 processors."},
	} {
		t.Run("a machine there is no build for: "+m.system+" on "+m.processor, func(t *testing.T) {
			tr := newTrial(t, shell, tty1)
			tr.path = tool(t, "uname", "case $1 in -s) echo "+m.system+" ;; -m) echo "+m.processor+" ;; esac\n") + ":" + tr.path
			tr.refused(m.says)
			tr.nothing()
		})
	}
}

// What the installer does once tty1 is in its place: the one line it adds to a startup file, what
// it says, and what it leaves alone. The tty1 is a stand-in, from a release the test signs with a
// key of its own, so nothing is downloaded and the test runs everywhere; the script is the site's
// with that key in the place of the studio's.
func TestTheInstallersLine(t *testing.T) {
	eachShell(t, lineCases)
}

const (
	pathLine = `export PATH="$HOME/.local/bin:$PATH"`
	fishLine = "fish_add_path ~/.local/bin"
	// What tty1 uninstall knows the installer's line by.
	mark = " # added by tty1's installer"
)

func lineCases(t *testing.T, shell string) {
	release, script := standIn(t)
	machine := func(t *testing.T, system, shellVar string) *trial {
		tr := newTrial(t, shell, release)
		tr.script, tr.shellVar = script, shellVar
		tr.path = tool(t, "uname", "case $1 in -s) echo "+system+" ;; -m) echo arm64 ;; esac\n") + ":" + tr.path
		return tr
	}

	// Each way of finding the file, on a new home or with files there before. A run adds the line
	// to that file alone, and a second one says it is there and adds nothing.
	type files map[string]string
	for _, c := range []struct {
		name, system, shell string
		before              files
		env                 string
		file, line          string
	}{
		{name: "zsh", system: "Darwin", shell: "/bin/zsh", file: ".zshrc", line: pathLine},
		{name: "zsh on Linux, with a .zshrc", system: "Linux", shell: "/usr/bin/zsh", before: files{".zshrc": "alias ll='ls -l'\n"}, file: ".zshrc", line: pathLine},
		{name: "zsh, with files of its own in a folder", system: "Darwin", shell: "/bin/zsh", before: files{"dots/.zshrc": "# mine\n", ".zshrc": "# not read\n"}, env: "ZDOTDIR=HOME/dots", file: "dots/.zshrc", line: pathLine},
		{name: "zsh, with that folder missing", system: "Darwin", shell: "/bin/zsh", env: "ZDOTDIR=HOME/dots", file: "dots/.zshrc", line: pathLine},
		{name: "zsh, with that folder not a full path", system: "Darwin", shell: "/bin/zsh", env: "ZDOTDIR=dots", file: ".zshrc", line: pathLine},
		{name: "zsh, with that folder empty", system: "Darwin", shell: "/bin/zsh", env: "ZDOTDIR=", file: ".zshrc", line: pathLine},
		{name: "bash on Linux", system: "Linux", shell: "/bin/bash", before: files{".profile": "# mine\n"}, file: ".bashrc", line: pathLine},
		{name: "bash on a Mac", system: "Darwin", shell: "/bin/bash", before: files{".bashrc": "# mine\n"}, file: ".profile", line: pathLine},
		{name: "bash on a Mac, with a .profile", system: "Darwin", shell: "/bin/bash", before: files{".profile": "# mine\n"}, file: ".profile", line: pathLine},
		{name: "bash on a Mac, with a .bash_login", system: "Darwin", shell: "/bin/bash", before: files{".bash_login": "# mine\n", ".profile": "# not read\n"}, file: ".bash_login", line: pathLine},
		{name: "bash on a Mac, with a .bash_profile", system: "Darwin", shell: "/opt/homebrew/bin/bash", before: files{".bash_profile": "# mine\n", ".bash_login": "# not read\n", ".profile": "# not read\n"}, file: ".bash_profile", line: pathLine},
		{name: "fish, with no folder for its file", system: "Linux", shell: "/usr/bin/fish", file: ".config/fish/config.fish", line: fishLine},
		{name: "fish", system: "Darwin", shell: "/opt/homebrew/bin/fish", before: files{".config/fish/config.fish": "set -g fish_greeting\n"}, file: ".config/fish/config.fish", line: fishLine},
		{name: "sh", system: "Linux", shell: "/bin/sh", file: ".profile", line: pathLine},
		{name: "no shell named", system: "Linux", file: ".profile", line: pathLine},
		{name: "a file with no newline at its end", system: "Darwin", shell: "/bin/zsh", before: files{".zshrc": "# mine\n\nalias ll='ls -l'"}, file: ".zshrc", line: pathLine},
		{name: "a file that is not all text", system: "Darwin", shell: "/bin/zsh", before: files{".zshrc": "# \xff\x00\r\n# é"}, file: ".zshrc", line: pathLine},
		{name: "an empty file", system: "Darwin", shell: "/bin/zsh", before: files{".zshrc": ""}, file: ".zshrc", line: pathLine},
		{name: "a file with the line changed by hand", system: "Darwin", shell: "/bin/zsh", before: files{".zshrc": pathLine + "\n#" + pathLine + mark + "\n" + pathLine + mark + " \n"}, file: ".zshrc", line: pathLine},
	} {
		t.Run(c.name, func(t *testing.T) {
			tr := machine(t, c.system, c.shell)
			if c.env != "" {
				tr.env = []string{strings.Replace(c.env, "HOME", tr.home, 1)}
			}
			want := files{}
			for name, text := range c.before {
				write(t, filepath.Join(tr.home, name), []byte(text), 0o644)
				want[name] = text
			}
			if was := want[c.file]; was != "" && !strings.HasSuffix(was, "\n") {
				want[c.file] += "\n"
			}
			want[c.file] += c.line + mark + "\n"
			file := filepath.Join(tr.home, c.file)
			tr.says("One line was added to "+file+", so new terminals find tty1:", "", "    "+c.line+mark, "",
				"In this terminal, start it with:", "", "    "+tr.self())
			if got := tr.files(); !maps.Equal(got, want) {
				t.Errorf("wanted the line at the end of %s and nothing else changed, %q, got %q", c.file, want, got)
			}
			tr.says("The line that lets new terminals find tty1 is already in "+file+".",
				"In this terminal, start it with:", "", "    "+tr.self())
			if got := tr.files(); !maps.Equal(got, want) {
				t.Errorf("wanted a second run to change no file, %q, got %q", want, got)
			}
		})
	}

	t.Run("a file that ends in the line, with no newline", func(t *testing.T) {
		tr := machine(t, "Darwin", "/bin/zsh")
		write(t, filepath.Join(tr.home, ".zshrc"), []byte("# mine\n"+pathLine+mark), 0o644)
		tr.says("The line that lets new terminals find tty1 is already in "+filepath.Join(tr.home, ".zshrc")+".",
			"In this terminal, start it with:", "", "    "+tr.self())
		if got := tr.files(); got[".zshrc"] != "# mine\n"+pathLine+mark {
			t.Errorf("wanted the file as it was, got %q", got)
		}
	})

	t.Run("a file that is a link", func(t *testing.T) {
		tr := machine(t, "Darwin", "/bin/zsh")
		write(t, filepath.Join(tr.home, "dots", "zshrc"), []byte("# mine\n"), 0o600)
		link := filepath.Join(tr.home, ".zshrc")
		if err := os.Symlink(filepath.Join("dots", "zshrc"), link); err != nil {
			t.Fatal(err)
		}
		tr.run()
		if to, err := os.Readlink(link); err != nil || to != filepath.Join("dots", "zshrc") {
			t.Errorf("wanted .zshrc the link it was, got %q, %v", to, err)
		}
		if got := string(readFile(t, link)); got != "# mine\n"+pathLine+mark+"\n" {
			t.Errorf("wanted the line in the file the link leads to, got %q", got)
		}
	})

	// The install stands, and its reader is told what to add.
	for _, c := range []struct {
		name, shell, file, line string
		spoil                   func(t *testing.T, tr *trial)
	}{
		{"a file that is read-only", "/bin/zsh", ".zshrc", pathLine, func(t *testing.T, tr *trial) {
			write(t, filepath.Join(tr.home, ".zshrc"), []byte("# mine"), 0o444)
		}},
		{"a file that cannot be read", "/bin/zsh", ".zshrc", pathLine, func(t *testing.T, tr *trial) {
			write(t, filepath.Join(tr.home, ".zshrc"), []byte("# mine"), 0o200)
		}},
		{"a folder that cannot be made", "/usr/bin/fish", ".config/fish/config.fish", fishLine, func(t *testing.T, tr *trial) {
			write(t, filepath.Join(tr.home, ".config"), []byte("# mine"), 0o644)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if os.Getuid() == 0 && c.shell == "/bin/zsh" {
				t.Skip("root may read and write every file")
			}
			tr := machine(t, "Darwin", c.shell)
			c.spoil(t, tr)
			tr.says(filepath.Dir(tr.self())+" is not on your PATH, and "+filepath.Join(tr.home, c.file)+" could not",
				"be changed. Add this line to it, then open a new terminal:", "", "    "+c.line, "",
				"In this terminal, start it with:", "", "    "+tr.self())
			spoiled := filepath.Join(tr.home, strings.Split(c.file, "/")[0])
			if err := os.Chmod(spoiled, 0o644); err != nil {
				t.Fatal(err)
			}
			if got := tr.files(); len(got) != 1 || string(readFile(t, spoiled)) != "# mine" {
				t.Errorf("wanted the file as it was and no other, got %q", got)
			}
		})
	}

	t.Run("on the PATH", func(t *testing.T) {
		tr := machine(t, "Darwin", "/bin/zsh")
		tr.path = filepath.Dir(tr.self()) + ":" + tr.path
		for range 2 {
			tr.says("Start it with:", "", "    tty1")
		}
		if got := tr.files(); len(got) != 0 {
			t.Errorf("wanted no file written, got %q", got)
		}
	})

	t.Run("on the PATH, after another tty1", func(t *testing.T) {
		tr := machine(t, "Darwin", "/bin/zsh")
		other := tool(t, "tty1", "echo tty1 dev\n")
		tr.path = other + ":" + filepath.Dir(tr.self()) + ":" + tr.path
		tr.says("Another tty1 comes first on your PATH, at "+filepath.Join(other, "tty1")+".",
			"Remove it, or put "+filepath.Dir(tr.self())+" before it. Until then, start", "this one with:", "", "    "+tr.self())
		if got := tr.files(); len(got) != 0 {
			t.Errorf("wanted no file written, got %q", got)
		}
	})

	t.Run("a refused run", func(t *testing.T) {
		tr := machine(t, "Darwin", "/bin/zsh")
		tr.env = []string{"STAND_IN=broken"}
		tr.refused("tty1 " + tr.version + " does not run on this machine, so nothing was installed.")
		if got := tr.files(); len(got) != 0 {
			t.Errorf("wanted no file written, got %q", got)
		}
	})
}

// The installer in a terminal, as a player sees it: the command to type stands out, and it ends by
// starting the arcade, from the terminal and not from the pipe the script came by, with nothing
// of its own left behind. The terminal is one that script(1) makes, and the tty1 is the stand-in.
func TestTheInstallerInATerminal(t *testing.T) {
	if _, err := exec.LookPath("script"); err != nil {
		t.Skip("no script(1) here to make a terminal")
	}
	eachShell(t, terminalCases)
}

func terminalCases(t *testing.T, shell string) {
	release, script := standIn(t)
	const green, plain, opening = "\x1b[1;32m", "\x1b[0m", "\nOpening the arcade.\n"
	started := func(tr *trial) string {
		return tr.self() + ", 0 arguments, a terminal in, a terminal out, 0 left behind\n"
	}

	for _, c := range []struct {
		name  string
		env   []string
		color bool
	}{
		{"in color", []string{"TERM=xterm-256color"}, true},
		{"with NO_COLOR empty", []string{"TERM=xterm-256color", "NO_COLOR="}, true},
		{"with NO_COLOR", []string{"TERM=xterm-256color", "NO_COLOR=1"}, false},
		{"in a terminal with no color", []string{"TERM=dumb"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			tr := newTrial(t, shell, release)
			tr.script, tr.env = script, c.env
			command := tr.self()
			if c.color {
				command = green + command + plain
			}
			shown, record := tr.terminal("", "hello\n")
			want := "tty1 " + tr.version + " is installed, at " + tr.self() + ".\n\nOne line was added to " + filepath.Join(tr.home, ".zshrc") +
				", so new terminals find tty1:\n\n    " + pathLine + mark + "\n\nIn this terminal, start it with:\n\n    " + command + "\n" + opening
			if !strings.HasPrefix(shown, want) {
				t.Errorf("wanted to be shown %q, got %q", want, shown)
			}
			if want := started(tr) + "typed hello\n"; record != want {
				t.Errorf("wanted tty1 started once, by its full path and from the terminal, %q, got %q", want, record)
			}
			// The stand-in ends with status 3.
			if !strings.HasSuffix(shown, "status 0\n") {
				t.Errorf("wanted status 0 whatever tty1's is, got %q", shown)
			}
		})
	}

	t.Run("on the PATH, after another tty1", func(t *testing.T) {
		tr := newTrial(t, shell, release)
		tr.script, tr.env = script, []string{"TERM=xterm-256color"}
		tr.path = tool(t, "tty1", "echo the other >> \"$RECORD\"\n") + ":" + filepath.Dir(tr.self()) + ":" + tr.path
		shown, record := tr.terminal("", "hello\n")
		if want := started(tr) + "typed hello\n"; record != want || !strings.Contains(shown, "\n    "+green+tr.self()+plain+"\n"+opening) {
			t.Errorf("wanted the tty1 it installed started, %q, got %q: %q", want, record, shown)
		}
	})

	// Ctrl-C reaches the installer's shell as well as tty1. If that shell ended first, the terminal
	// would be handed back with tty1 still putting it right.
	t.Run("Ctrl-C while the arcade is open", func(t *testing.T) {
		tr := newTrial(t, shell, release)
		tr.script, tr.env = script, []string{"STAND_IN=slow"}
		shown, record := tr.terminal("", "\x03")
		if want := started(tr) + "put the terminal back\n"; record != want || !strings.HasSuffix(shown, "put the terminal back\nstatus 0\n") {
			t.Errorf("wanted the installer to end after tty1 had, %q, got %q: %q", want, record, shown)
		}
	})

	// Its output is a terminal, but it has none to read from.
	t.Run("with no terminal of its own", func(t *testing.T) {
		if _, err := exec.LookPath("perl"); err != nil {
			t.Skip("no perl here to leave the terminal with")
		}
		tr := newTrial(t, shell, release)
		tr.script, tr.env = script, []string{"TERM=xterm-256color"}
		shown, record := tr.terminal(`perl -MPOSIX -e 'if (my $p = fork) { waitpid $p, 0; exit $? >> 8 } POSIX::setsid(); exec @ARGV' `, "")
		if record != "" || strings.Contains(shown, "Opening") || !strings.HasSuffix(shown, "\n    "+green+tr.self()+plain+"\nstatus 0\n") {
			t.Errorf("wanted nothing started and no word of it, got %q: %q", record, shown)
		}
	})
}

// eachShell runs the cases with every sh and dash the machine has.
func eachShell(t *testing.T, cases func(t *testing.T, shell string)) {
	t.Helper()
	seen := map[string]bool{}
	for _, name := range []string{"sh", "dash"} {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		if real, err := filepath.EvalSymlinks(path); err == nil && !seen[real] {
			seen[real] = true
			t.Run(name, func(t *testing.T) { cases(t, path) })
		}
	}
	if len(seen) == 0 {
		t.Fatal("wanted a sh to run the installer with")
	}
}

// standIn is a release of a tty1 that only says how it was started, for every machine there is a
// build for, signed with a key made for the test, and the installer with that key as its root.
func standIn(t *testing.T) (release string, script []byte) {
	t.Helper()
	release = t.TempDir()
	archive := gzipped(t, "./tty1", `#!/bin/sh
if [ "${1:-}" = --version ]; then
	[ "${STAND_IN:-}" != broken ] || exit 1
	echo tty1 v9.9.9
	exit
fi
in=nothing out=nothing
[ ! -t 0 ] || in='a terminal'
[ ! -t 1 ] || out='a terminal'
echo "$0, $# arguments, $in in, $out out, $(ls -A "$TMPDIR" | grep -c .) left behind" >> "$RECORD"
trap 'sleep 1; echo put the terminal back | tee -a "$RECORD"; exit 3' INT
if [ "${STAND_IN:-}" = slow ]; then
	# Ready only once the long sleep is under way, so that Ctrl-C ends it.
	(sleep 1; echo ready) &
	sleep 10
fi
echo ready
read -r typed
echo "typed $typed" >> "$RECORD"
exit 3
`)
	var files []string
	for _, machine := range []string{"darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64"} {
		name := "tty1_" + machine + ".tar.gz"
		write(t, filepath.Join(release, name), archive, 0o644)
		files = append(files, fmt.Sprintf(`{"name":%q,"size":%d,"sha256":"%x"}`, name, len(archive), sha256.Sum256(archive)))
	}
	manifest := filepath.Join(release, "manifest.json")
	write(t, manifest, []byte(`{"schema":1,"name":"tty1","version":"v9.9.9","files":[`+strings.Join(files, ",")+"]}\n"), 0o644)
	key := filepath.Join(t.TempDir(), "key")
	for _, args := range [][]string{
		{"-q", "-t", "ed25519", "-N", "", "-C", "", "-f", key},
		{"-Y", "sign", "-f", key, "-n", "release@usr.games", manifest},
	} {
		if said, err := exec.Command("ssh-keygen", args...).CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen %q: %v: %s", args, err, said)
		}
	}
	root := regexp.MustCompile("(?m)^root='.*'$")
	script = readFile(t, filepath.Join("..", "..", "site", "install.sh"))
	if n := len(root.FindAll(script, -1)); n != 1 {
		t.Fatalf("install.sh: wanted one root key to put the test's in the place of, got %d", n)
	}
	public := strings.TrimSpace(string(readFile(t, key+".pub")))
	return release, root.ReplaceAllLiteral(script, []byte(`root='release@usr.games namespaces="release@usr.games" `+public+"'"))
}

// trial is one player's machine: a home of its own, a temporary folder that has to be empty
// again after each run, and a folder laid out as GitHub's addresses for tty1's releases are.
type trial struct {
	t               *testing.T
	shell           string
	home, tmp, tree string
	path, shellVar  string
	script          []byte
	env             []string
	version         string
}

// newTrial serves the release in the folder given as the newest of tty1's: its manifest and
// signature where the latest are asked for, and its archives under its version.
func newTrial(t *testing.T, shell, release string) *trial {
	t.Helper()
	tr := &trial{t: t, shell: shell, home: t.TempDir(), tmp: t.TempDir(), tree: t.TempDir(), path: os.Getenv("PATH"), shellVar: "/bin/zsh"}
	tr.script = readFile(t, filepath.Join("..", "..", "site", "install.sh"))
	manifest, err := os.ReadFile(filepath.Join(release, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(manifest, &m); err != nil || m.Version == "" {
		t.Fatalf("%s: wanted a manifest with a version, got %v", release, err)
	}
	tr.version = m.Version
	for _, name := range []string{"manifest.json", "manifest.json.sig"} {
		write(t, filepath.Join(tr.latest(), name), readFile(t, filepath.Join(release, name)), 0o644)
	}
	// The relay's release, refused before any archive is asked for, is kept without one.
	archives, err := filepath.Glob(filepath.Join(release, "tty1_*.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	for _, archive := range archives {
		write(t, filepath.Join(filepath.Dir(tr.archive()), filepath.Base(archive)), readFile(t, archive), 0o644)
	}
	return tr
}

func (tr *trial) latest() string {
	return filepath.Join(tr.tree, "tty1", "releases", "latest", "download")
}
func (tr *trial) archive() string {
	return filepath.Join(tr.tree, "tty1", "releases", "download", tr.version, "tty1_"+runtime.GOOS+"_"+runtime.GOARCH+".tar.gz")
}
func (tr *trial) self() string { return filepath.Join(tr.home, ".local", "bin", "tty1") }

// run pipes the installer to the trial's sh, as `curl -fsSL https://usr.games/install.sh | sh`
// does, with nothing of this machine's own environment but its PATH, and the trial's env added.
func (tr *trial) run() (status int, out, errs string) {
	tr.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, tr.shell)
	cmd.Stdin = bytes.NewReader(tr.script)
	cmd.Env = tr.environ()
	var o, e strings.Builder
	cmd.Stdout, cmd.Stderr = &o, &e
	var exit *exec.ExitError
	switch err := cmd.Run(); {
	case errors.As(err, &exit):
		status = exit.ExitCode()
	case err != nil:
		tr.t.Fatal(err)
	}
	if left, _ := os.ReadDir(tr.tmp); len(left) != 0 {
		tr.t.Errorf("wanted the temporary folder empty after the run, and %d entries are left in it", len(left))
	}
	return status, o.String(), e.String()
}

func (tr *trial) environ() []string {
	return append([]string{"HOME=" + tr.home, "TMPDIR=" + tr.tmp, "PATH=" + tr.path, "SHELL=" + tr.shellVar, "TTY1_RELEASES=file://" + tr.tree}, tr.env...)
}

// terminal runs the installer as run does, under the command given if there is one, on a terminal
// of its own, and types the keys once the stand-in is ready for them. It returns all the terminal
// showed, the installer's status last, and what the stand-in recorded.
func (tr *trial) terminal(under, keys string) (shown, record string) {
	tr.t.Helper()
	dir := tr.t.TempDir()
	recorded, run := filepath.Join(dir, "record"), filepath.Join(dir, "run")
	write(tr.t, filepath.Join(dir, "install.sh"), tr.script, 0o644)
	// As the player's own shell does, it waits out a Ctrl-C. Linux's script starts it with $SHELL,
	// which may name a shell this machine lacks, so the trial's is set in here.
	write(tr.t, run, []byte("#!/bin/sh\ntrap : INT\nexport SHELL='"+tr.shellVar+"'\ncat '"+dir+"/install.sh' | "+under+"'"+tr.shell+"'\necho \"status $?\"\n"), 0o755)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	args := []string{"-q", "/dev/null", run}
	if runtime.GOOS == "linux" {
		args = []string{"-q", "-c", run, "/dev/null"}
	}
	cmd := exec.CommandContext(ctx, "script", args...)
	cmd.Env = append(tr.environ(), "RECORD="+recorded, "SHELL=/bin/sh")
	in, err := cmd.StdinPipe()
	if err != nil {
		tr.t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		tr.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		tr.t.Fatal(err)
	}
	var all []byte
	for typed, buf := false, make([]byte, 4096); ; {
		n, err := out.Read(buf)
		all = append(all, buf[:n]...)
		if !typed && bytes.Contains(all, []byte("ready")) {
			typed = true
			if _, err := io.WriteString(in, keys); err != nil {
				tr.t.Error(err)
			}
		}
		if err != nil {
			break
		}
	}
	if err := cmd.Wait(); err != nil {
		tr.t.Errorf("script: %v", err)
	}
	if left, _ := os.ReadDir(tr.tmp); len(left) != 0 {
		tr.t.Errorf("wanted the temporary folder empty after the run, and %d entries are left in it", len(left))
	}
	b, _ := os.ReadFile(recorded)
	return strings.ReplaceAll(string(all), "\r\n", "\n"), string(b)
}

// says holds that the run installs tty1 and says so, then the lines given, and nothing else: off
// a terminal there is no color and no word of the arcade, which it does not open.
func (tr *trial) says(lines ...string) {
	tr.t.Helper()
	want := "tty1 " + tr.version + " is installed, at " + tr.self() + ".\n\n" + strings.Join(lines, "\n") + "\n"
	if status, out, errs := tr.run(); status != 0 || out != want || errs != "" {
		tr.t.Errorf("wanted status 0 and to be told %q, got %d: %q %q", want, status, out, errs)
	}
	tr.installed()
}

// files is every file of the home outside .local, by its path in it, and what it holds.
func (tr *trial) files() map[string]string {
	tr.t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(tr.home, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && d.Name() == ".local":
			return filepath.SkipDir
		case !d.IsDir():
			rel, err := filepath.Rel(tr.home, path)
			if err != nil {
				return err
			}
			found[filepath.ToSlash(rel)] = string(readFile(tr.t, path))
		}
		return nil
	})
	if err != nil {
		tr.t.Fatal(err)
	}
	return found
}

// installFirst installs the release as it is, and returns the tty1 it installed.
func (tr *trial) installFirst() []byte {
	tr.t.Helper()
	if status, out, errs := tr.run(); status != 0 {
		tr.t.Fatalf("wanted tty1 installed first, got %d: %q %q", status, out, errs)
	}
	return tr.installed()
}

// refused holds that the run stops with what it says and does not say tty1 is installed. It
// returns what it said.
func (tr *trial) refused(says string) string {
	tr.t.Helper()
	status, out, errs := tr.run()
	if status != 1 || out != "" || !strings.Contains(errs, says) {
		tr.t.Errorf("wanted status 1 and to be told %q, got %d: %q %q", says, status, out, errs)
	}
	return errs
}

// installed holds that the release's tty1 is installed, runs, and is alone in its folder, and
// returns it.
func (tr *trial) installed() []byte {
	tr.t.Helper()
	info, err := os.Lstat(tr.self())
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o755 {
		tr.t.Fatalf("wanted tty1 a plain program of mode 755, got %v, %v", info, err)
	}
	if said, err := exec.Command(tr.self(), "--version").Output(); err != nil || string(said) != "tty1 "+tr.version+"\n" {
		tr.t.Errorf("wanted tty1 to say it is %s, got %q, %v", tr.version, said, err)
	}
	if left, _ := os.ReadDir(filepath.Dir(tr.self())); len(left) != 1 {
		tr.t.Errorf("wanted tty1 alone in its folder, got %d entries", len(left))
	}
	return readFile(tr.t, tr.self())
}

// nothing holds that the run wrote nothing in the home.
func (tr *trial) nothing() {
	tr.t.Helper()
	if left, _ := os.ReadDir(tr.home); len(left) != 0 {
		tr.t.Errorf("wanted nothing written in the home, and %d entries are in it", len(left))
	}
}

// tool puts a program of the given name in a folder of its own, for the front of a PATH.
func tool(t *testing.T, name, script string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o755)
	return dir
}

// gzipped is an archive of the shape a release's is, holding one program.
func gzipped(t *testing.T, name, program string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(program)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(program)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func write(t *testing.T, path string, b []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, mode); err != nil {
		t.Fatal(err)
	}
}
