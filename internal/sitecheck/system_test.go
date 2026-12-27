package sitecheck

import (
	"slices"
	"testing"
)

// A visitor on Windows sees the line that installs tty1 there, everyone else the other, and with
// scripts off a page shows both. /tty1 always shows both, for whoever installs on another machine.
// It skips itself where there is no Chrome, and CI runs it by name and fails it if it skipped.
func TestAVisitorSeesTheirSystemsLineInABrowser(t *testing.T) {
	const (
		unix    = "$ curl -fsSL https://usr.games/install.sh | sh"
		windows = "> irm https://usr.games/install.ps1 | iex"
		says    = "On Windows, in PowerShell:"
	)
	url, _ := served(t)
	p := open(t, url+"/tty1")
	for _, on := range []struct {
		name, agent string
		off         bool // scripts are off
		want        []string
	}{
		{"Windows", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36", false, []string{says, windows}},
		{"a Mac", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15", false, []string{unix}},
		{"Linux", "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0", false, []string{unix}},
		{"Windows with scripts off", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0", true, []string{unix, says, windows}},
	} {
		p.call("Emulation.setUserAgentOverride", map[string]any{"userAgent": on.agent}, &struct{}{})
		p.call("Emulation.setScriptExecutionDisabled", map[string]any{"value": on.off}, &struct{}{})
		for path, want := range map[string][]string{"/": on.want, "/breakshot": on.want, "/tty1": {unix, says, windows}} {
			p.goTo(t, url+path)
			// What shows, read line by line: innerText leaves out what is not displayed.
			if got := p.texts(t, `document.body.innerText.split("\n").map((l) => l.trim()).filter((l) => /install\.(sh|ps1)|PowerShell/.test(l))`); !slices.Equal(got, want) {
				t.Errorf("%s on %s: wanted the lines %q, got %q", path, on.name, want, got)
			}
		}
	}
}
