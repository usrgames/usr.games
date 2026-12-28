# The usr.games brand

usr.games is an arcade in your terminal. Its look is one green tube: a single phosphor screen, the kind a terminal had.

This file owns the brand's facts. The drawings are made by `internal/brand`, and `make check` fails if a file, a colour here, or the stylesheet has drifted from that source.

## The sign

`#!/usr/games`

A shebang line that points at the Unix games directory. It is drawn in the studio's own letters: five cells wide, seven tall, built only from cells, so a terminal can print the same sign. Each cell trails a faint smear to its left, the way phosphor keeps glowing after the beam has moved on.

- Always this line, in these letters, in phosphor on the glass.
- No other colour, no tilt, no outline, no letters from a typeface standing in for it.
- The games are written the way the Unix manual writes them, with their section: `rustwake(6)`.

## The small mark

The letter `u` from the same letters, on the glass. It is what sits in a browser tab and on an avatar. At 16 pixels each of its cells is two whole pixels.

## Colours

One colour, and the four voices a terminal gives it.

| Voice | Hex | Used for |
|---|---|---|
| Glass | `#030a05` | The screen. |
| Plain | `#45ff86` | Words, the sign, borders. |
| Bright | `#d6ffe4` | Headings and numbers worth looking at. |
| Dim | `#2fd16a` | What can be read second: prompts, notes, captions. |
| Reversed | glass on plain | What is yours, and what you can press. |

A blink asks for a key: four blinks, then it holds still. A game's recording plays on its screen, over and over, and holds still for anyone who asks for less motion or ticks pause. Nothing else moves by itself.

Every voice is readable on the glass at 4.5 to 1 or better; a test holds that.

The page sits behind the glass of one tube. Its edges fall off into the dark, and a soft highlight lies on the glass. Its corners are square, as every corner the site draws is (a test holds that). The words stay flat and sharp: only the glass is drawn curved. An attract screen is a small tube of the same glass. A game plays flat inside the same tube, in its own colours. Nothing here moves by itself, and every voice still reads at 4.5 to 1 at the darkest edge a word can reach, the scan lines counted by their average; a test holds that.

## Type

Words are set in VT323, which redraws the letters of a DEC terminal. The file is `site/media/fonts/VT323-Regular.ttf`, served from the site, with its licence beside it (SIL Open Font License 1.1, Copyright 2011 The VT323 Project Authors).

## Voice

Playful and inviting, as an arcade is. The Unix words (`ls`, `who`, `/var`) are props on the stage. Never a manual's deadpan, and never jargon for its own sake.

Lines in use:

- Under the sign: "An arcade in your terminal. Free play." It carries no number, so it never changes when a game is added.
- "Play it here, or take it home."
- "See also"

## How a game is shown

- **A screen on the wall.** The front page is a wall of screens, as `tty1`'s floor is. Every game is a screen, A to Z, with the player's favourites first, showing the still of its recording in its own colours, with no tint over it; under it, its name and its tag: how many can play (`1p`, `2p`, `2p net`) and, for a game with a board, whether your one go or your best today counts (`1p, one go`, `2p net, best today`). The game's page carries the same tag under its name. The window's width sets the columns: two on a laptop's window, one below about 940 px.
- **The faced screen.** The screen you face, with the arrows or a mouse, is lit: a ring, a glow, its name reversed and its recording playing, and a little larger, except on a phone or for anyone who asks for less motion. Its words show what the game is, Play, and "or press return". Above phone width they hang from it over the row below, so no row moves; on a phone they sit under it and push the rows below down. The arrows walk the wall as tty1's floor does, stopping at its edges. Return or a click plays the faced screen, and a tap plays the screen tapped at once. The screen with the keyboard's focus is always the one lit, and where colours are forced it keeps a dashed ring. Without the script the first screen's recording plays, and its words show under the wall.
- **Favourites.** Each screen has a square button at its top right, a `*` on the glass, and F does the same for the faced screen: it marks the game a favourite, or unmarks it. Marked, the button is reversed and a `*` follows the name, as on tty1's floor. The browser keeps the names alone. Favourites come first at the next visit, A to Z among themselves; nothing moves while you choose. Without the script there are none.
- **Play.** On a game's page, Play runs the game itself in place of its screen, which widens to the whole page while it runs. The game keeps its own colours. Without a keyboard or room, a note says so and points home.
- **Full screen.** A button beside Stop, while a game plays and where the browser has full screen, gives the game the whole screen: its letters grow, its grid stays, and it sits in the middle of the same glass, under the same highlight and scan lines. Escape and Tab leave it, and the game plays on in the page. An iPad gets no button: its browser keeps letters and digits from a page in full screen.
- **Full window.** A button beside Stop, while a game plays, gives the game all of the browser's window but the line of buttons at its foot: its letters grow, its grid stays, and it sits in the middle of the page's own glass. The rest of the page is gone while it lasts, for the keyboard and a screen reader too, and nothing scrolls. Escape stays the game's, and Tab goes to Stop, as in the page. The same button, which then says Back to page, brings the page back as it was. Full screen entered from there comes back to it.
- **The day's board.** Under a game on its page stand the day's ten best, for everyone, once somebody is on it: the day, then each place, handle, mark and score, the score bright. On a phone it comes after the page's words.
- **Copy.** When a game that plays has a result or an invite to give, its words show under the game with a button, Copy or Copy invite. A result stays after the game is stopped; an invite goes with its room.

The wall grows downward and nothing is redesigned. The line under it counts the games. The three controls the listing was to gain from eight games up (A to Z, newest first, only games against someone) were never built, and went with the listing.

## Files

| File | What |
|---|---|
| `site/sign.svg` | The sign. |
| `site/media/<name>/name.svg` | A game's name, or a tool's, in the letters. |
| `site/favicon.svg`, `site/favicon.ico`, `site/apple-touch-icon.png`, `site/icon-512.png` | The small mark, for browsers, phones and avatars. |
| `site/card.png` | The picture beside a link to the front page: the sign and its line, 1280 by 640. |

Draw them again with `make site`.

| Pinned file | What |
|---|---|
| `site/media/<game>/<game>.gif`, `.png` | A game's recording and its still, from its release: the game playing itself, in its own colours, 1320 by 672, under 3,000,000 bytes, looping. The still is also the picture beside a link to the game's page. `scripts/pin.sh` brings them. |

**A game's screen shows its recording, and a game is listed only once one is pinned.** The sketches in cells that stood in before went with #10.
