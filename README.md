# usr.games

The site of usr.games, an arcade in your terminal. It is plain files in `site/`, served by Cloudflare, and it also answers the `go` command for `usr.games/<name>`.

## What is here

| Path | What |
|---|---|
| `games.json` | The one list of games. The pages, the drawn names, the import tags and `site/_headers` are all made from it. A game that comes in a program holding several names it as its `program`, and that program has an entry of its own. A game with a day board says what it keeps of each player in `keeps`: `first`, the first go of the day, or `best`; and `posts` if its page may post a run to that board for a player signed in on the site. |
| `games.lock.json` | The release of each program the site pins, with the hash of each of its files the site uses. Written by `scripts/pin.sh`. |
| `man/` | The manual page of each pinned release, byte for byte as the release ships it. The pages at `/man/<name>` are made from them. Written by `scripts/pin.sh`. |
| `site/media/<game>/<game>.gif`, `.png` | A game's recording and its still, byte for byte as its release ships them: a program that holds several games ships one for each. Its screens show them. Written by `scripts/pin.sh`. |
| `site/play/<game>/<version>/` | A game's build for a web page and the `wasm_exec.js` of the Go that built it, byte for byte as its release ships them, at an address that carries the version. Written by `scripts/pin.sh`. |
| `scripts/pin.sh` | Pins a release: it checks the studio's signature on the release's manifest and each file against it, then writes the manual page, a game's recording, its build for a web page and their hashes. CI tries it against the latest real releases, and against copies spoiled in each way it must refuse. |
| `site/play/glonk/<version>/` | glonk's player, from that tag of glonk: `glonk.js`, which starts a game in a page and draws it on a canvas of its own. Written by `scripts/player.sh`. |
| `scripts/player.sh` | Keeps glonk's player at one tag. A game built with a glonk whose page protocol changed needs the player of that glonk, so move the two together. |
| `plan/` | The devlog's notes, one text file each. The page at `/plan` and its feed are made from them. |
| `site/` | What is served. The pages and the drawings in it are made files: do not edit them by hand. |
| `site/style.css`, `site/os.js`, `site/floor.js`, `site/play.js`, `site/account.js` | The stylesheet, the script that shows a visitor the install line of their own system, the front page's script, which hands the word of a visitor's link on to the page they open, the script that plays a game in its page, and the script of `/account`, written by hand. `play.js` loads nothing until a visitor asks to play, and offers Play only with a fine pointer, room and WebGL2, which glonk's player draws with. It fits a playing game to the page's column, to the browser's window or, in full screen, to the screen. It asks the relay for the day's board and shows it under the game, offers a finished run's result and an invite to copy, and tells the relay of a start, a finished run and a copy, all with no cookie. For a game that `posts`, with someone signed in, it asks the relay for a pass and hands it to the game, with what the player uses of its prizes. An invite's address, `#join=CODE`, starts the game in its room. `account.js` signs a player in at the relay with a code it mails. Tests play pages and sign in on `/account` in a headless Chrome, where there is one, under the content policy `_headers` gives them, with a stand-in for the relay. |
| `site/_headers` | What a browser may load on a page, sent by Cloudflare with every answer. Not served as a file. A page that plays its game has the same policy with `'wasm-unsafe-eval'`, and nothing else, more, and the relay; `/account` has it with the relay alone more. A test holds every such page to it. A made file: each game's rule comes from its entry in `games.json`. |
| `internal/brand` | Draws the sign, the names, the icons and the link-preview card. |
| `internal/plan` | Reads the notes in `plan/`. |
| `internal/sitepages` | Writes the pages, and the devlog's feed, from `games.json`, the notes and its templates. |
| `internal/sitecheck` | Tests of the finished site: tags, links, nothing loaded from elsewhere. |
| `BRAND.md` | The brand's facts. |
| `KEYS.md` | What signs a release, how to check one, and how a key is renewed or replaced. |
| `site/etc/games.json` | The list of games as the launcher, `tty1`, reads it: `games`, the programs it installs, and `rows`, the games of the floor, each with its program. A made file, written from `games.json`. |
| `site/etc/allowed_signers`, `site/etc/release-cert.pub` | The root's public key, and the certificate in which it vouches for the key that signs releases. A test holds the two together. |
| `site/install.sh` | The installer the front page's line pipes to `sh`. It keeps `tty1` only once the studio's signature on it checks out, with the root's key written into it; a test holds that key to `allowed_signers`. Written by hand. CI tries it on macOS and Linux against the latest release, and against copies spoiled in each way it must refuse. |
| `site/install.ps1` | Its twin for Windows, which the line for Windows pipes to `iex` in PowerShell, with the same key and the same checks. Written by hand. CI tries it on Windows, in Windows PowerShell 5.1 and PowerShell 7, on releases signed with keys made for the run, then against the latest release. |

## Working on it

```sh
make site    # draw the files and write the pages again
make check   # format, tests, vet: fails if a made file has drifted
make lint    # staticcheck, pinned; it needs the network the first time
```

To add a game, once its first release with a recording is out: add its entry to `games.json`, with a `recording` that says what the recording shows for anyone who cannot see it, pin the release with `scripts/pin.sh NAME VERSION`, run `make site`, and commit what it wrote. A game is listed only once its recording is pinned, since its screens show nothing else.

A program that holds several games has an entry with its `players` and a `blurb`, which `tty1`'s list gives, and each of its games an entry of its own that names it as its `program`. Its release carries a recording for each game, `ROW.gif` and `ROW.png`, which `scripts/pin.sh` takes; the program's own recording is not taken. Each game's page plays the program's build opened at that game. The program has no page and is no row, since to a player each of its games is a game of its own.

After a release of a game or of `tty1`, pin it, so that the site shows the manual page the release ships, and a game's recording and its build for a web page:

```sh
scripts/pin.sh rustwake v0.1.0
make site
```

A game's releases come from its release repository, `usrgames/NAME.6`, since its source is private; tty1's from `usrgames/tty1`. So a game can't be pinned again until its release repository has a release. It needs `curl`, `ssh-keygen` and `jq`. Nothing checks that a pin is the newest release, so until it is run the site shows the page of the release pinned before.

## The devlog

A note is a file in `plan/` named for its day and its title, like `2026-11-21-the-sign-is-up.txt`. Its first line is the title. The paragraphs follow, a blank line apart, and one that starts with `$ ` is shown as a command. A note is plain text: it holds no links.

`make site` writes the page and the feed again. A note's file name is its address in the feed, so do not rename one after it is published.

## The notices

`/privacy` says what the site and the relay keep, and `/terms` holds the house rules. Both are in `internal/sitepages/templates/pages.tmpl`. When what is kept changes, `/privacy` changes in the same pull request, with its date.

The one address the site gives is in `site/.well-known/security.txt` and, fenced so Cloudflare does not rewrite it, on the two notices. A test holds them to the same address, and fails a month before `security.txt` expires.

Cloudflare adds its Web Analytics script to each page of usr.games at the edge. No file here names it, and `/privacy` says so.

## Deploys

Cloudflare builds the site from this repository.

- **A pull request gets a preview.** Its address is on the build's page in Cloudflare's dashboard, through the check's Details link. It carries the account's name, so it stays out of issues and pull requests.
- **A merge to `main` publishes.** It deploys to usr.games, the Worker's custom domain in `wrangler.jsonc`. The Worker's own address stays off, and a test holds both.

The live site is checked by hand, once it answers at usr.games: `gh workflow run live.yml` runs `TestTheLiveSite` against what is served, every page's policy, the go command's answers, the not-found page and the other addresses, and then every command the pages print, on fresh Linux, macOS and Windows machines. `USRGAMES_LIVE=<an address> go test ./internal/sitecheck -run TestTheLiveSite -v` runs the test alone, against usr.games or a version's own preview.

## How `go install usr.games/<name>` finds its code

Only `usr.games/tty1` installs with Go: the games' and the arcade's source is private, so the site answers the `go` command for tty1 alone. Every page, the not-found page included, carries tty1's `go-import` tag, so whichever address the command asks, it reads where the code lives. tty1's page is a flat file (`site/tty1.html`), so that `usr.games/tty1?go-get=1` answers with the page itself and not with a redirect.

## License

This site's own code and pages are MIT: see [LICENSE](LICENSE). What it holds of others' is under their terms, not this repository's:

- what comes from a release is under that release's licence: a game's build in `site/play/<game>/`, its recording (`site/media/<game>/<game>.gif` and `.png`), the manual pages in `man/` and `site/man/`, and the copies of releases the tests read in `internal/sitecheck/testdata/releases/`;
- glonk's player in `site/play/glonk/` is glonk's, MIT;
- `wasm_exec.js`, beside each game, is Go's;
- the typeface in `site/media/fonts` is under the SIL Open Font License, its text beside it.
