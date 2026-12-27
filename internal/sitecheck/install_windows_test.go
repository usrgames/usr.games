package sitecheck

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Pages are played in Chrome on other systems alone.
func killTogether(*exec.Cmd) {}

const (
	added   = "tty1's folder was added to your PATH, so new terminals find tty1."
	already = "tty1's folder is already on your PATH."
	byHand  = "Your PATH could not be changed. Add this folder to it, then open a new terminal:"
	blocked = "tty1 v9.9.9 could not start on this PC, so nothing was installed.\n" +
		"If Windows said it blocked the app, that is its Smart App Control.\n" +
		"The games also play in the browser, at https://usr.games\n"
)

// What site/install.ps1 does, run as a player runs it: fetched with irm and piped to iex, under
// the Restricted policy a new Windows has, in Windows PowerShell and in PowerShell 7.
//
// A release has to be spoiled and signed again to be refused, which the studio's keys are not here
// for. The tests make a root key, a release key and its certificate as KEYS.md says the studio's are
// made, sign a stand-in tty1 with them, and run a copy of the script. Two lines of the copy are
// not the site's: the root key is the test's, and the PATH is read and written under a key of the
// test's own, not in the machine's real variables. Neither can be changed from outside the script,
// so neither is a way around it for anyone else. What the site's own script refuses is tried on
// the script as it is.
func TestTheWindowsInstaller(t *testing.T) {
	good, old := standInRelease(t), readFile(t, buildStandIn(t, "v9.9.8"))
	eachPowerShell(t, func(t *testing.T, shell string) {
		run := func(name string, test func(t *testing.T, tr *windowsTrial)) {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				test(t, newWindowsTrial(t, shell, good))
			})
		}
		// An install over the tty1 of another version.
		over := func(name string, test func(t *testing.T, tr *windowsTrial)) {
			run(name, func(t *testing.T, tr *windowsTrial) {
				write(t, tr.self(), old, 0o755)
				test(t, tr)
			})
		}

		run("installs, and again", func(t *testing.T, tr *windowsTrial) {
			tr.says(added, "", "Start it with:", "", "    tty1")
			tr.says(already, "", "Start it with:", "", "    tty1")
		})

		// Windows replaces no program that is running. It is moved aside, plays on, and is cleared by
		// the first install after it has ended.
		over("over a tty1 that is running", func(t *testing.T, tr *windowsTrial) {
			playing := exec.Command(tr.self(), "wait")
			end, err := playing.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := playing.Start(); err != nil {
				t.Fatal(err)
			}
			status, out := tr.run()
			if status != 0 || !strings.HasPrefix(out, "tty1 v9.9.9 is installed, at "+tr.self()+".\n") {
				t.Errorf("wanted tty1 v9.9.9 installed, got %d: %q", status, out)
			}
			if left := tr.names(); len(left) != 2 || !regexp.MustCompile(`^\.tty1-old\.\d+\.exe$`).MatchString(left[0]) || left[1] != "tty1.exe" {
				t.Errorf("wanted the running tty1 beside the new one, as .tty1-old.NUMBER.exe, got %q", left)
			}
			if !bytes.Equal(readFile(t, tr.self()), good.program) {
				t.Error("wanted the new tty1 in the place of the running one")
			}
			end.Close()
			if err := playing.Wait(); err != nil {
				t.Errorf("wanted the running tty1 left to play on, got %v", err)
			}
			tr.says(already, "", "Start it with:", "", "    tty1")
		})

		// Something else on the machine, a scanner for one, may hold the new file just as it is moved.
		over("a tty1 that cannot take its place", func(t *testing.T, tr *windowsTrial) {
			free := filepath.Join(t.TempDir(), "free")
			tr.env = append(tr.env, "STAND_IN=held", "HOLDER="+good.stub, "FREE="+free)
			tr.refused("tty1 could not be put in " + tr.bin() + ". An earlier tty1 there is as it was.\n")
			if !bytes.Equal(readFile(t, tr.self()), old) {
				t.Error("wanted the tty1 installed before back in its place")
			}
			write(t, free, nil, 0o644)
			// The test's own folder can be cleared only once the file is let go.
			for range 500 {
				if held, _ := filepath.Glob(filepath.Join(tr.bin(), ".tty1-new.*")); len(held) == 0 || os.Remove(held[0]) == nil {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
			t.Error("wanted the new tty1 let go")
		})

		over("a manifest with one byte changed", func(t *testing.T, tr *windowsTrial) {
			tr.served["/tty1/releases/latest/download/manifest.json"][20] ^= 1
			out := tr.refused("The release's signature is not the studio's, or this ssh-keygen cannot check it,\nso nothing was installed. ssh-keygen said:\n")
			if !strings.Contains(out, "incorrect signature") {
				t.Errorf("wanted what ssh-keygen said shown, got %q", out)
			}
			tr.asItWas(old)
		})

		run("a release signed with a key that is not the studio's, by the site's own script", func(t *testing.T, tr *windowsTrial) {
			tr.script = []byte(read(t, "site", "install.ps1"))
			tr.refused("The release's signature is not the studio's, or this ssh-keygen cannot check it,\nso nothing was installed. ssh-keygen said:\n")
			tr.nothing()
		})

		run("the relay's release, which the studio signed, by the site's own script", func(t *testing.T, tr *windowsTrial) {
			tr.script = []byte(read(t, "site", "install.ps1"))
			for _, name := range []string{"manifest.json", "manifest.json.sig"} {
				tr.served["/tty1/releases/latest/download/"+name] = readFile(t, filepath.Join(kept("relay"), name))
			}
			tr.refused("The release is signed by the studio, but not as a release of tty1, so nothing was installed.\n")
			tr.nothing()
		})

		over("an archive other than the one signed for", func(t *testing.T, tr *windowsTrial) {
			tr.served[tr.archive()] = gzipped(t, "./tty1.exe", string(old))
			tr.refused("The archive downloaded is not the one the studio signed for, so nothing was installed.\n")
			tr.asItWas(old)
		})

		run("an archive that is not there", func(t *testing.T, tr *windowsTrial) {
			delete(tr.served, tr.archive())
			tr.refused("tty1 could not be downloaded from " + tr.server.URL + tr.archive() + ", so nothing was installed.\n")
			tr.nothing()
		})

		over("a tty1 that ends in an error", func(t *testing.T, tr *windowsTrial) {
			tr.env = append(tr.env, "STAND_IN=broken")
			tr.refused(blocked)
			tr.asItWas(old)
		})

		run("a folder where tty1 goes", func(t *testing.T, tr *windowsTrial) {
			write(t, filepath.Join(tr.self(), "kept"), []byte("kept"), 0o644)
			tr.refused("tty1 could not be put in " + tr.bin() + ". An earlier tty1 there is as it was.\n")
			if left := tr.names(); !slices.Equal(left, []string{"tty1.exe"}) || string(readFile(t, filepath.Join(tr.self(), "kept"))) != "kept" {
				t.Errorf("wanted the folder tty1.exe as it was, got %q", left)
			}
		})

		run("a file where its folder goes", func(t *testing.T, tr *windowsTrial) {
			write(t, filepath.Join(tr.local, "Programs"), nil, 0o644)
			tr.refused("The folder " + tr.bin() + " could not be made, so nothing was installed.\n")
		})

		// Windows' own ssh-keygen is out of reach under another SystemRoot, which is set only once
		// PowerShell has started and fetched the script, since both need the real one.
		elsewhere := func(t *testing.T, tr *windowsTrial) {
			root := t.TempDir()
			for _, name := range []string{"cmd.exe", "tar.exe"} {
				write(t, filepath.Join(root, "System32", name), readFile(t, filepath.Join(system32(), name)), 0o755)
			}
			tr.after = "$env:SystemRoot = '" + root + "'"
		}
		run("no ssh-keygen", func(t *testing.T, tr *windowsTrial) {
			elsewhere(t, tr)
			tr.path = system32()
			tr.refused("tty1 is installed only once the studio's signature on it is checked, and that takes\n" +
				"ssh-keygen, which Windows has as OpenSSH Client (Settings, Optional features).\n" +
				"This machine has none, so nothing was installed.\n")
			tr.nothing()
		})
		run("an ssh-keygen on the PATH alone", func(t *testing.T, tr *windowsTrial) {
			elsewhere(t, tr)
			tr.path = system32() + `\OpenSSH;` + system32()
			tr.says(added, "", "Start it with:", "", "    tty1")
		})
		// Its words and its status both have to say that the signature is good.
		for _, c := range []struct{ name, does, says string }{
			{"an ssh-keygen that cannot check signatures", "unknown", "unknown option -- Y\n"},
			{"an ssh-keygen that says good and fails", "fails", "Good \"release@usr.games\" signature for release@usr.games\n"},
		} {
			run(c.name, func(t *testing.T, tr *windowsTrial) {
				elsewhere(t, tr)
				other := t.TempDir()
				write(t, filepath.Join(other, "ssh-keygen.exe"), readFile(t, good.stub), 0o755)
				tr.path, tr.env = other+";"+system32(), append(tr.env, "STAND_IN="+c.does)
				tr.refused("The release's signature is not the studio's, or this ssh-keygen cannot check it,\nso nothing was installed. ssh-keygen said:\n" + c.says)
				tr.nothing()
			})
		}

		// As on a PC whose owner, a company or a school, lets PowerShell do little.
		run("a PowerShell locked down", func(t *testing.T, tr *windowsTrial) {
			tr.after = "$ExecutionContext.SessionState.LanguageMode = 'ConstrainedLanguage'"
			tr.refused("Something stopped the installer. PowerShell said:\n")
			tr.nothing()
		})

		run("a 32-bit processor", func(t *testing.T, tr *windowsTrial) {
			tr.after = "$env:PROCESSOR_ARCHITECTURE = 'x86'; $env:PROCESSOR_ARCHITEW6432 = $null"
			tr.refused("There is no build of tty1 for x86 processors.\n")
			tr.nothing()
		})
		run("an ARM processor", func(t *testing.T, tr *windowsTrial) {
			tr.after = "$env:PROCESSOR_ARCHITECTURE = 'ARM64'"
			tr.says(added, "", "Start it with:", "", "    tty1")
		})

		// A folder of Windows is named for its user, in any alphabet, and cmd reads some letters as its
		// own.
		run("folders with odd names", func(t *testing.T, tr *windowsTrial) {
			odd := `Zoë & Łukasz's 100%OS% (é^) 日本`
			tr.tmp, tr.local = filepath.Join(tr.tmp, odd), filepath.Join(tr.local, odd)
			for _, dir := range []string{tr.tmp, tr.local} {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			// What is shown of such a name depends on the console's alphabet, so it is not read here.
			if status, out := tr.run(); status != 0 || !strings.Contains(out, "\n"+added+"\n") {
				t.Errorf("wanted tty1 installed, got %d: %q", status, out)
			}
			tr.installed()
		})

		run("a download cut short", func(t *testing.T, tr *windowsTrial) {
			whole := bytes.LastIndexByte(tr.script, '}')
			tr.command = fmt.Sprintf("$s = irm %s/install.ps1; $cuts = 0; for ($i = 1; $i -le %d; $i += 23) { try { $s.Substring(0, $i) | iex } catch { $cuts++ } }; $s.Substring(0, %d) | iex", tr.server.URL, whole, whole)
			status, out := tr.run()
			if status == 0 || strings.Contains(out, "tty1 ") || tr.asked.Load() != 1 {
				t.Errorf("wanted no part of the script to do or say a thing, got %d after %d downloads: %q", status, tr.asked.Load(), out)
			}
			tr.nothing()
		})

		// Ctrl+C stops the pipeline the script runs in. Here another thread stops it, halfway through
		// an archive that comes slowly.
		run("stopped halfway", func(t *testing.T, tr *windowsTrial) {
			tr.slow = tr.archive()
			tr.command = fmt.Sprintf(`$p = [powershell]::Create().AddScript((irm %[1]s/install.ps1)); $null = $p.BeginInvoke()
				while ((irm %[1]s/slow) -ne 'yes') { Start-Sleep -Milliseconds 50 }
				"$(@(Get-ChildItem $env:TEMP -Filter tty1-install.*).Count) folder"; $p.Stop(); "$($p.InvocationStateInfo.State)"`, tr.server.URL)
			if status, out := tr.run(); status != 0 || out != "1 folder\nStopped\n" {
				t.Errorf("wanted it stopped with its folder there, got %d: %q", status, out)
			}
			tr.nothing()
		})

		// Whatever the player's window is set to, the installer works, and leaves it so.
		run("the window it runs in", func(t *testing.T, tr *windowsTrial) {
			tr.before = `Set-StrictMode -Version Latest; $ErrorActionPreference = 'Inquire'; $ProgressPreference = 'Continue'
				$PSNativeCommandUseErrorActionPreference = $true; [Net.ServicePointManager]::SecurityProtocol = 'Tls11'
				function look { $own = 'a', 'b', '?', '^', '$', 'Error', 'LASTEXITCODE', 'StackTrace', 'Matches', 'PWD'
					Get-Variable -Scope Global | Where-Object { $own -notcontains $_.Name } | ForEach-Object { '{0}={1}' -f $_.Name, $_.Value }
					Get-ChildItem function: | ForEach-Object Name; Get-ChildItem env: | Where-Object Name -ne Path | ForEach-Object { $_.Name + '=' + $_.Value }
					[string] (Get-Location); (Get-Location -Stack).Count; [Net.ServicePointManager]::SecurityProtocol }
				Set-Location HKCU:\Software; $a = $b = $null; $a = @(look)`
			tr.after = ""
			tr.last = `$b = @(look); Compare-Object $a $b | ForEach-Object { 'changed: ' + $_.InputObject }; 'looked at {0}' -f ($a.Count -gt 50)`
			status, out := tr.run()
			if status != 0 || !strings.HasSuffix(out, "\n    tty1\nlooked at True\n") {
				t.Errorf("wanted tty1 installed and the window as it was, got %d: %q", status, out)
			}
			tr.installed()
		})
	})
}

// Releases the studio could sign and this installer still has to refuse, or to say what is wrong.
func TestTheWindowsInstallerOnOtherReleases(t *testing.T) {
	for _, c := range []struct {
		name, says string
		release    *signedRelease
	}{
		{"no Windows build", "tty1 v9.9.9 has no build for Windows on amd64, so nothing was installed.\n", signRelease(t, "", nil)},
		{"no tty1.exe", "The archive holds no tty1, so nothing was installed.\n", signRelease(t, "", gzipped(t, "./tty1", "hello"))},
		{"not an archive", "The archive could not be unpacked, so nothing was installed.\n", signRelease(t, "", []byte("hello"))},
		// As Windows refuses to start one it has blocked.
		{"not a program", blocked, signRelease(t, "", gzipped(t, "./tty1.exe", "hello"))},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			eachPowerShell(t, func(t *testing.T, shell string) {
				t.Parallel()
				tr := newWindowsTrial(t, shell, c.release)
				tr.refused(c.says)
				if left := tr.names(); len(left) != 0 {
					t.Errorf("wanted nothing left in %s, got %q", tr.bin(), left)
				}
			})
		})
	}
}

// The folder goes on the player's own PATH once, first, and the rest of it stays as it is written.
func TestTheWindowsInstallersPath(t *testing.T) {
	good := standInRelease(t)
	eachPowerShell(t, func(t *testing.T, shell string) {
		for _, c := range []struct {
			name, kind, value string
			wantKind, want    string // BIN is tty1's folder
			says              string
		}{
			{name: "none", wantKind: "REG_EXPAND_SZ", want: "BIN", says: added},
			{"empty", "REG_SZ", "", "REG_SZ", "BIN", added},
			{"plain text", "REG_SZ", `C:\a b;C:\c`, "REG_SZ", `BIN;C:\a b;C:\c`, added},
			{"with variables", "REG_EXPAND_SZ", `%USERPROFILE%\go\bin;;%NOT_SET%\x\;"C:\q r"; C:\s ;`, "REG_EXPAND_SZ", `BIN;%USERPROFILE%\go\bin;;%NOT_SET%\x\;"C:\q r"; C:\s ;`, added},
			{"folders like it", "REG_EXPAND_SZ", `BIN2;C:\x\BIN;BIN\sub`, "REG_EXPAND_SZ", `BIN;BIN2;C:\x\BIN;BIN\sub`, added},
			{"there", "REG_SZ", `C:\a;BIN`, "REG_SZ", `C:\a;BIN`, already},
			{"there in capitals, with a backslash", "REG_EXPAND_SZ", `C:\a;CAPITALS\;C:\b`, "REG_EXPAND_SZ", `C:\a;CAPITALS\;C:\b`, already},
			{"there by a variable", "REG_EXPAND_SZ", `%LOCALAPPDATA%\Programs\tty1;C:\a`, "REG_EXPAND_SZ", `%LOCALAPPDATA%\Programs\tty1;C:\a`, already},
			{"not text", "REG_DWORD", "5", "REG_DWORD", "0x5", byHand},
		} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				tr := newWindowsTrial(t, shell, good)
				names := strings.NewReplacer("BIN", tr.bin(), "CAPITALS", strings.ToUpper(tr.bin()))
				if c.kind != "" {
					tr.setPath(c.kind, names.Replace(c.value))
				}
				says := []string{c.says, "", "Start it with:", "", "    tty1"}
				if c.says == byHand {
					says = []string{byHand, "", "    " + tr.bin(), "", "In this terminal, start it with:", "", "    tty1"}
				}
				tr.says(says...)
				if kind, value := tr.userPath(); kind != c.wantKind || value != names.Replace(c.want) {
					t.Errorf("wanted the PATH %s %q, got %s %q", c.wantKind, names.Replace(c.want), kind, value)
				}
			})
		}

		t.Run("another tty1 before it", func(t *testing.T) {
			t.Parallel()
			tr := newWindowsTrial(t, shell, good)
			other := batch(t, "tty1.cmd", "@echo the other\r\n")
			tr.path = other + ";" + tr.bin() + ";" + tr.path
			tr.says(added, "", "Another tty1 comes first on your PATH, at "+filepath.Join(other, "tty1.cmd")+".",
				"Remove it, or put "+tr.bin()+" before it. Until then, start", "this one with:", "", "    "+tr.self())
		})
	})
}

// Windows' desktop hands a new terminal the variables it last heard of, so it has to be told. This
// test runs alone: what it listens for reaches every program there is.
func TestTheWindowsInstallerTellsWindows(t *testing.T) {
	good := standInRelease(t)
	eachPowerShell(t, func(t *testing.T, shell string) {
		tr := newWindowsTrial(t, shell, good)
		tr.flags = []string{"-Mta"} // or .NET leaves the listening to this very thread, which is busy
		tr.before = `Register-ObjectEvent -InputObject ([Microsoft.Win32.SystemEvents]) -EventName UserPreferenceChanged -SourceIdentifier told | Out-Null
			Start-Sleep -Milliseconds 500; 'told {0} times before' -f @(Get-Event).Count`
		tr.last = `'told {0}' -f [bool] (Wait-Event told -Timeout 10)`
		if status, out := tr.run(); status != 0 || !strings.HasPrefix(out, "told 0 times before\n") || !strings.HasSuffix(out, "\ntold True\n") {
			t.Errorf("wanted Windows told that the variables changed, got %d: %q", status, out)
		}
	})
}

// A 32-bit PowerShell on 64-bit Windows, which some programs still open, is shown another System32,
// with no ssh-keygen in it.
func TestTheWindowsInstallerIn32Bits(t *testing.T) {
	shell := filepath.Join(os.Getenv("SystemRoot"), "SysWOW64", "WindowsPowerShell", "v1.0", "powershell.exe")
	tr := newWindowsTrial(t, shell, standInRelease(t))
	tr.before = `"{0} bits" -f (8 * [IntPtr]::Size); Test-Path $env:SystemRoot\System32\OpenSSH\ssh-keygen.exe`
	if status, out := tr.run(); status != 0 || !strings.HasPrefix(out, "32 bits\nFalse\ntty1 v9.9.9 is installed, at ") {
		t.Errorf("wanted tty1 installed, got %d: %q", status, out)
	}
	tr.installed()
}

// The installer as a player has it: its line typed at the prompt of a PowerShell in a console. The
// command to type stands out, and it ends by starting the arcade, which has the console itself, to
// read keys from and to draw on, and nothing of the installer's left behind. Then the prompt is
// back, also after Ctrl+C.
func TestTheWindowsInstallerInAConsole(t *testing.T) {
	good := standInRelease(t)
	eachPowerShell(t, func(t *testing.T, shell string) {
		for _, c := range []struct {
			name  string
			env   []string
			shows string
		}{
			{"in color", nil, "    tty1 in Green\n\nOpening the arcade.\nthe arcade\nPS "},
			{"with NO_COLOR", []string{"NO_COLOR=1"}, "    tty1 in Gray\n\nOpening the arcade.\nthe arcade\nPS "},
			{"left with Ctrl+C", []string{"STAND_IN=plays"}, "    tty1 in Green\n\nOpening the arcade.\n"},
		} {
			t.Run(c.name, func(t *testing.T) {
				tr := newWindowsTrial(t, shell, good)
				record, shown, then := filepath.Join(t.TempDir(), "record"), filepath.Join(t.TempDir(), "shown"), filepath.Join(t.TempDir(), "then")
				write(t, then, []byte(`$status = $LASTEXITCODE
					$raw = $Host.UI.RawUI; $wide = $raw.BufferSize.Width
					$cells = $raw.GetBufferContents((New-Object Management.Automation.Host.Rectangle 0, 0, ($wide - 1), $raw.CursorPosition.Y))
					$lines = foreach ($y in 0..($cells.GetLength(0) - 1)) {
						$line = (-join (0..($wide - 1) | ForEach-Object { $cells[$y, $_].Character })).TrimEnd()
						if ($line -eq '    tty1') { $line += ' in ' + $cells[$y, 4].ForegroundColor }
						$line
					}
					[IO.File]::WriteAllText('`+shown+`', ($lines -join "`+"`n"+`") + "`+"`n"+`status $status in $PWD")
					exit`), 0o644)
				tr.env = append(append(tr.env, c.env...), "RECORD="+record, "FIRST=irm "+tr.server.URL+"/install.ps1 | iex", "THEN="+then)
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
				defer cancel()
				cmd := exec.CommandContext(ctx, filepath.Join(system32(), "cmd.exe"))
				cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd /d /c start "" /min /wait "` + good.stub + `" type "` + shell + `"`}
				cmd.Env = tr.environ()
				if said, err := cmd.CombinedOutput(); err != nil {
					t.Errorf("start: %v: %s", err, said)
				}
				said, _ := os.ReadFile(shown)
				if want := "\n" + added + "\n\nStart it with:\n\n" + c.shows; !strings.Contains(string(said), want) {
					t.Errorf("wanted to be shown %q, got %q", want, said)
				}
				here, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				if !regexp.MustCompile(`\nstatus -?\d* in ` + regexp.QuoteMeta(here) + `$`).Match(said) {
					t.Errorf("wanted the prompt back where it was, in %s, got %q", here, said)
				}
				b, _ := os.ReadFile(record)
				if want := tr.self() + ", 0 arguments, a terminal in, a terminal out, 0 left behind\n"; string(b) != want {
					t.Errorf("wanted tty1 started once, on the console, %q, got %q", want, b)
				}
				tr.installed()
			})
		}
	})
}

func system32() string { return filepath.Join(os.Getenv("SystemRoot"), "System32") }

// eachPowerShell runs the cases with each PowerShell the machine has: Windows' own, and 7.
func eachPowerShell(t *testing.T, cases func(t *testing.T, shell string)) {
	t.Helper()
	t.Run("powershell", func(t *testing.T) {
		cases(t, filepath.Join(system32(), "WindowsPowerShell", "v1.0", "powershell.exe"))
	})
	if pwsh, err := exec.LookPath("pwsh.exe"); err == nil {
		t.Run("pwsh", func(t *testing.T) { cases(t, pwsh) })
	}
}

// standInSource is a tty1 that only says how it was started. Named ssh-keygen or cmd, it is a
// decoy: it writes down that it was asked, and finds every signature good. STAND_IN has it be a tty1
// or an ssh-keygen with something wrong with it.
const standInSource = `package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var version string

func main() {
	argument := strings.Join(os.Args[1:], " ")
	switch {
	case strings.HasPrefix(filepath.Base(os.Args[0]), "ssh-keygen"), strings.HasPrefix(filepath.Base(os.Args[0]), "cmd"):
		good := "Good \"release@usr.games\" signature for release@usr.games"
		switch os.Getenv("STAND_IN") {
		case "unknown":
			fmt.Println("unknown option -- Y")
		case "fails":
			fmt.Println(good)
			os.Exit(255)
		default:
			add(os.Getenv("DECOY"), argument)
			fmt.Println(good)
		}
	case argument == "--version":
		if os.Getenv("STAND_IN") == "broken" {
			os.Exit(3)
		}
		if os.Getenv("STAND_IN") == "held" {
			// Another program that has this one's file open, and lets nobody move it meanwhile.
			self, _ := os.Executable()
			if err := exec.Command(os.Getenv("HOLDER"), "hold", self).Start(); err != nil {
				panic(err)
			}
			for !there(os.Getenv("FREE") + ".held") {
				time.Sleep(10 * time.Millisecond)
			}
		}
		fmt.Println("tty1 " + version)
	case len(os.Args) == 3 && os.Args[1] == "hold":
		name, _ := syscall.UTF16PtrFromString(os.Args[2])
		if _, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, 0, 0); err != nil {
			panic(err)
		}
		add(os.Getenv("FREE")+".held", "")
		for i := 0; i < 3000 && !there(os.Getenv("FREE")); i++ {
			time.Sleep(20 * time.Millisecond)
		}
	case argument == "wait":
		_, _ = io.Copy(io.Discard, os.Stdin)
	case len(os.Args) == 3 && os.Args[1] == "type":
		player(os.Args[2])
	default:
		left, _ := filepath.Glob(filepath.Join(os.Getenv("TEMP"), "tty1-install*"))
		add(os.Getenv("RECORD"), fmt.Sprintf("%s, %d arguments, %s in, %s out, %d left behind", os.Args[0], len(os.Args)-1, kind(os.Stdin), kind(os.Stdout), len(left)))
		if os.Getenv("STAND_IN") == "plays" {
			time.Sleep(time.Minute)
		}
		fmt.Println("the arcade")
		os.Exit(3)
	}
}

// player types FIRST at the prompt of a PowerShell on this console, presses Ctrl+C in an arcade
// that plays on, and has the prompt run what the file THEN holds.
func player(shell string) {
	signal.Notify(make(chan os.Signal, 1), os.Interrupt) // Ctrl+C is for the others on the console
	// A program told to ignore Ctrl+C, as those of a CI's runner are, tells what it starts to.
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	kernel32.NewProc("SetConsoleCtrlHandler").Call(0, 0)
	keys, err := os.OpenFile("CONIN$", os.O_RDWR, 0)
	if err != nil {
		panic(err)
	}
	line := func(s string) {
		for _, c := range s + "\r" {
			// The key that types it, and in the high byte whether Shift is held.
			key, _, _ := syscall.NewLazyDLL("user32.dll").NewProc("VkKeyScanW").Call(uintptr(c))
			for _, down := range []int32{1, 0} {
				event := struct {
					kind         uint16
					down         int32
					repeat       uint16
					key, scan, c uint16
					held         uint32
				}{1, down, 1, uint16(key & 0xff), 0, uint16(c), uint32(key>>8&1) << 4}
				var written uint32
				if ok, _, err := kernel32.NewProc("WriteConsoleInputW").Call(keys.Fd(), uintptr(unsafe.Pointer(&event)), 1, uintptr(unsafe.Pointer(&written))); ok == 0 {
					panic(err)
				}
			}
		}
	}
	at := exec.Command(shell, "-NoLogo", "-NoProfile", "-ExecutionPolicy", "Restricted")
	at.Stdin, at.Stdout, at.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := at.Start(); err != nil {
		panic(err)
	}
	line(os.Getenv("FIRST"))
	for i := 0; i < 5000 && !there(os.Getenv("RECORD")); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if os.Getenv("STAND_IN") == "plays" {
		time.Sleep(time.Second)
		kernel32.NewProc("GenerateConsoleCtrlEvent").Call(0, 0)
		time.Sleep(2 * time.Second)
	}
	ended := make(chan error, 1)
	go func() { ended <- at.Wait() }()
	// What is typed while PowerShell still stops the arcade can be lost, in part too, so it is typed
	// again, and holds no quote that could be left open.
	for i := 0; i < 6; i++ {
		line("Get-Content -Raw $env:THEN | iex")
		select {
		case <-ended:
			return
		case <-time.After(10 * time.Second):
		}
	}
	_ = at.Process.Kill()
}

func there(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func kind(f *os.File) string {
	var mode uint32
	if syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil {
		return "a terminal"
	}
	return "nothing"
}

func add(path, line string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	fmt.Fprintln(f, line)
}
`

// buildStandIn builds the stand-in at a version, for amd64 as a release's Windows build is.
func buildStandIn(t *testing.T, version string) (path string) {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "main.go"), []byte(standInSource), 0o644)
	path = filepath.Join(dir, "stand-in.exe")
	cmd := exec.Command("go", "build", "-ldflags", "-X main.version="+version, "-o", path, filepath.Join(dir, "main.go"))
	cmd.Env = append(os.Environ(), "GOARCH=amd64", "CGO_ENABLED=0")
	if said, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v: %s", err, said)
	}
	return path
}

// signedRelease is a release signed with keys made for the test, and all it is checked with.
type signedRelease struct {
	manifest, signature, archive []byte
	program                      []byte // the tty1.exe the archive holds, if it is the stand-in
	stub                         string // the stand-in built, to be started for other ends
	root                         string // the line of allowed_signers that names the test's root key
}

func standInRelease(t *testing.T) *signedRelease {
	t.Helper()
	stub := buildStandIn(t, "v9.9.9")
	program := readFile(t, stub)
	r := signRelease(t, stub, gzipped(t, "./tty1.exe", string(program)))
	r.program = program
	return r
}

// signRelease writes a manifest in the shape the studio's release workflow writes, naming the
// archive given as tty1's for Windows, or none for Windows if there is none, and signs it as the
// workflow does, with keys made as KEYS.md says.
func signRelease(t *testing.T, stub string, archive []byte) *signedRelease {
	t.Helper()
	type file struct {
		Name   string `json:"name"`
		Size   int    `json:"size"`
		Sha256 string `json:"sha256"`
		OS     string `json:"os,omitempty"`
		Arch   string `json:"arch,omitempty"`
	}
	listed := func(name, os, arch string, b []byte) file {
		return file{name, len(b), fmt.Sprintf("%x", sha256.Sum256(b)), os, arch}
	}
	files := []file{listed("tty1.1.html", "", "", []byte("a page")), listed("tty1_linux_amd64.tar.gz", "linux", "amd64", []byte("Linux's"))}
	if archive != nil {
		files = append(files, listed("tty1_windows_amd64.tar.gz", "windows", "amd64", archive))
	}
	manifest, err := json.MarshalIndent(struct {
		Schema  int    `json:"schema"`
		Name    string `json:"name"`
		Version string `json:"version"`
		Files   []file `json:"files"`
	}{1, "tty1", "v9.9.9", files}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	write(t, at("manifest.json"), append(manifest, '\n'), 0o644)
	// Windows' own, which this machine has to have: the installer is held to it below.
	for _, args := range [][]string{
		{"-q", "-t", "ed25519", "-N", "", "-C", "test root", "-f", at("root")},
		{"-q", "-t", "ed25519", "-N", "", "-C", "test release", "-f", at("release")},
		{"-q", "-s", at("root"), "-I", "test", "-n", "release@usr.games", "-V", "+1h", "-z", "1", "-O", "clear", at("release.pub")},
		{"-q", "-Y", "sign", "-f", at("release-cert.pub"), "-n", "release@usr.games", at("manifest.json")},
	} {
		if said, err := exec.Command(filepath.Join(system32(), "OpenSSH", "ssh-keygen.exe"), args...).CombinedOutput(); err != nil {
			t.Fatalf("Windows' own ssh-keygen %q: %v: %s", args, err, said)
		}
	}
	key := strings.Fields(string(readFile(t, at("root.pub"))))
	return &signedRelease{
		manifest: readFile(t, at("manifest.json")), signature: readFile(t, at("manifest.json.sig")), archive: archive, stub: stub,
		root: `release@usr.games cert-authority,namespaces="release@usr.games" ` + key[0] + " " + key[1],
	}
}

// windowsTrial is one player's machine: folders of its own for programs and for temporary files,
// the second empty again after each run, a PATH of its own in the registry, and a server that
// answers as usr.games and GitHub do.
type windowsTrial struct {
	t          *testing.T
	shell      string
	flags      []string
	local, tmp string
	path       string
	env        []string
	key        string // under HKCU, in the place of Environment
	decoy      string // the file the decoy ssh-keygen writes in
	script     []byte
	server     *httptest.Server
	served     map[string][]byte
	slow       string // an address answered half at once, and then a byte at a time
	slowed     atomic.Bool
	asked      atomic.Int32
	before     string // PowerShell run before the script is fetched
	after      string // between its download and its start
	last       string // after it
	command    string // in the place of all of it
}

// trials tells the trials' keys in the registry apart.
var trials atomic.Int64

func newWindowsTrial(t *testing.T, shell string, r *signedRelease) *windowsTrial {
	t.Helper()
	tr := &windowsTrial{t: t, shell: shell, local: t.TempDir(), tmp: t.TempDir(), served: map[string][]byte{}}
	const latest = "/tty1/releases/latest/download/"
	tr.served[latest+"manifest.json"], tr.served[latest+"manifest.json.sig"] = bytes.Clone(r.manifest), r.signature
	if r.archive != nil {
		tr.served[tr.archive()] = r.archive
	}

	tr.key = fmt.Sprintf(`Software\usr.games installer test %d-%d`, os.Getpid(), trials.Add(1))
	tr.reg(true, "add", `HKCU\`+tr.key, "/f")
	t.Cleanup(func() { tr.reg(true, "delete", `HKCU\`+tr.key, "/f") })
	tr.script = []byte(read(t, "site", "install.ps1"))
	for _, line := range []struct{ was, is string }{
		{`(?m)^    \$root = '.*'$`, `    $root = '` + r.root + `'`},
		{`(?m)^    \$variables = 'Environment'$`, `    $variables = '` + tr.key + `'`},
	} {
		was := regexp.MustCompile(line.was)
		if n := len(was.FindAll(tr.script, -1)); n != 1 {
			t.Fatalf("install.ps1: wanted one line %s to put the test's in the place of, got %d", line.was, n)
		}
		tr.script = was.ReplaceAllLiteral(tr.script, []byte(line.is))
	}

	tr.server = httptest.NewServer(http.HandlerFunc(tr.answer))
	t.Cleanup(tr.server.Close)
	// The first ssh-keygen on the PATH is one that finds every signature good, and so is the first
	// cmd. Windows' own are the ones that have to be asked, not these and not Git's.
	decoys := t.TempDir()
	tr.decoy = filepath.Join(decoys, "asked")
	tr.path = decoys + ";" + os.Getenv("PATH")
	if r.stub != "" {
		for _, name := range []string{"ssh-keygen.exe", "cmd.exe"} {
			write(t, filepath.Join(decoys, name), readFile(t, r.stub), 0o755)
		}
	}
	return tr
}

func (tr *windowsTrial) answer(w http.ResponseWriter, r *http.Request) {
	switch b, ok := tr.served[r.URL.Path]; {
	case r.URL.Path == "/slow":
		fmt.Fprint(w, map[bool]string{true: "yes", false: "no"}[tr.slowed.Load()])
	case r.URL.Path == "/install.ps1":
		tr.asked.Add(1)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(tr.script)
	case r.URL.Path == tr.slow:
		w.Header().Set("Content-Length", fmt.Sprint(len(b)))
		_, _ = w.Write(b[:len(b)/2])
		_ = http.NewResponseController(w).Flush()
		tr.slowed.Store(true)
		for _, b := range b[len(b)/2:] {
			if _, err := w.Write([]byte{b}); err != nil {
				return
			}
			_ = http.NewResponseController(w).Flush()
			time.Sleep(20 * time.Millisecond)
		}
	case ok:
		tr.asked.Add(1)
		_, _ = w.Write(b)
	default:
		tr.asked.Add(1)
		http.NotFound(w, r)
	}
}

func (tr *windowsTrial) archive() string {
	return "/tty1/releases/download/v9.9.9/tty1_windows_amd64.tar.gz"
}
func (tr *windowsTrial) bin() string  { return filepath.Join(tr.local, "Programs", "tty1") }
func (tr *windowsTrial) self() string { return filepath.Join(tr.bin(), "tty1.exe") }

// environ is this machine's environment with the trial's folders and PATH in it. PowerShell 7
// leaves its own module folders in the environment, and 5.1 started under it breaks on them.
func (tr *windowsTrial) environ() []string {
	var env []string
	for _, e := range os.Environ() {
		if name, _, _ := strings.Cut(strings.ToUpper(e), "="); !slices.Contains([]string{"PSMODULEPATH", "NO_COLOR", "PATH", "TEMP", "TMP", "LOCALAPPDATA"}, name) {
			env = append(env, e)
		}
	}
	return append(env, append([]string{"Path=" + tr.path, "TEMP=" + tr.tmp, "TMP=" + tr.tmp, "LOCALAPPDATA=" + tr.local, "TTY1_RELEASES=" + tr.server.URL + "/", "DECOY=" + tr.decoy}, tr.env...)...)
}

// run is `irm https://usr.games/install.ps1 | iex` typed in the trial's PowerShell, and what it
// says. It returns the status the script leaves, which PowerShell is asked for after it: a script
// that closed the window would never get there.
func (tr *windowsTrial) run() (status int, out string) {
	tr.t.Helper()
	command := tr.command
	if command == "" {
		command = fmt.Sprintf("%s\nirm %s/install.ps1 | iex\n%s\n", tr.before, tr.server.URL, tr.last)
		if tr.after != "" {
			command = fmt.Sprintf("%s\n$fetched = irm %s/install.ps1; %s; $fetched | iex\n%s\n", tr.before, tr.server.URL, tr.after, tr.last)
		}
		command += "'still here'; exit $LASTEXITCODE"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, tr.shell, append(tr.flags, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Restricted", "-Command", command)...)
	cmd.Env = tr.environ()
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	var exit *exec.ExitError
	switch err := cmd.Run(); {
	case errors.As(err, &exit):
		status = exit.ExitCode()
	case err != nil:
		tr.t.Fatal(err)
	}
	out = strings.ReplaceAll(o.String(), "\r\n", "\n")
	tr.t.Logf("status %d, and it said:\n%s", status, out)
	if tr.command == "" {
		var here bool
		// tar says itself what is wrong with an archive.
		if out, here = strings.CutSuffix(out, "still here\n"); !here || e.Len() != 0 && !strings.HasPrefix(e.String(), "tar.exe: ") {
			tr.t.Errorf("wanted the window left open and no error of PowerShell's, got %q %q", out, e.String())
		}
	}
	if left, _ := filepath.Glob(filepath.Join(tr.tmp, "tty1-install*")); len(left) != 0 {
		tr.t.Errorf("wanted the temporary folder empty after the run, got %q", left)
	}
	if asked, err := os.ReadFile(tr.decoy); err == nil {
		tr.t.Errorf("wanted Windows' own ssh-keygen asked, by its own cmd, and the first on the PATH was, for %q", asked)
	}
	return status, out
}

// says holds that the run installs tty1 and says so, then the lines given, and nothing else: with
// its output not a console, there is no word of the arcade, which it does not open.
func (tr *windowsTrial) says(lines ...string) {
	tr.t.Helper()
	want := "tty1 v9.9.9 is installed, at " + tr.self() + ".\n\n" + strings.Join(lines, "\n") + "\n"
	if status, out := tr.run(); status != 0 || out != want {
		tr.t.Errorf("wanted status 0 and to be told %q, got %d: %q", want, status, out)
	}
	tr.installed()
}

// refused holds that the run stops with what it says, and returns it.
func (tr *windowsTrial) refused(says string) string {
	tr.t.Helper()
	status, out := tr.run()
	if status != 1 || !strings.HasPrefix(out, says) {
		tr.t.Errorf("wanted status 1 and to be told %q, got %d: %q", says, status, out)
	}
	if _, value := tr.userPath(); value != "" {
		tr.t.Errorf("wanted the PATH left alone, got %q", value)
	}
	return out
}

// installed holds that the release's tty1 is installed and alone in its folder.
func (tr *windowsTrial) installed() {
	tr.t.Helper()
	if said, err := exec.Command(tr.self(), "--version").Output(); err != nil || string(said) != "tty1 v9.9.9\n" {
		tr.t.Errorf("wanted tty1 to say it is v9.9.9, got %q, %v", said, err)
	}
	if left := tr.names(); !slices.Equal(left, []string{"tty1.exe"}) {
		tr.t.Errorf("wanted tty1.exe alone in its folder, got %q", left)
	}
}

// asItWas holds that the tty1 installed before is there, and alone in its folder.
func (tr *windowsTrial) asItWas(before []byte) {
	tr.t.Helper()
	if left := tr.names(); !slices.Equal(left, []string{"tty1.exe"}) || !bytes.Equal(readFile(tr.t, tr.self()), before) {
		tr.t.Errorf("wanted the tty1 installed before left as it was, got %q", left)
	}
}

// nothing holds that the run made no folder for tty1.
func (tr *windowsTrial) nothing() {
	tr.t.Helper()
	if _, err := os.Stat(filepath.Dir(tr.bin())); !errors.Is(err, os.ErrNotExist) {
		tr.t.Errorf("wanted no folder made for tty1, got %v", err)
	}
}

// names is what is in tty1's folder.
func (tr *windowsTrial) names() []string {
	var names []string
	entries, _ := os.ReadDir(tr.bin())
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func (tr *windowsTrial) reg(must bool, args ...string) string {
	tr.t.Helper()
	said, err := exec.Command(filepath.Join(system32(), "reg.exe"), args...).CombinedOutput()
	if err != nil && must {
		tr.t.Fatalf("reg %q: %v: %s", args, err, said)
	}
	return string(said)
}

func (tr *windowsTrial) setPath(kind, value string) {
	tr.t.Helper()
	tr.reg(true, "add", `HKCU\`+tr.key, "/v", "Path", "/t", kind, "/d", value, "/f")
}

// userPath is the trial's PATH in the registry, as it is written there, and its kind.
func (tr *windowsTrial) userPath() (kind, value string) {
	tr.t.Helper()
	m := regexp.MustCompile(`(?m)^    Path    (\w+)    (.*?)\r?$`).FindStringSubmatch(tr.reg(false, "query", `HKCU\`+tr.key, "/v", "Path"))
	if m == nil {
		return "", ""
	}
	return m[1], m[2]
}

// batch puts a batch file of the given name in a folder of its own, for the front of a PATH.
func batch(t *testing.T, name, script string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, name), []byte(script), 0o755)
	return dir
}
