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

A blink asks for a key: four blinks, then it holds still. A game's recording plays on its screen, over and over, and holds still for anyone who asks for less motion or ticks pause under it. Nothing else moves by itself.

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

- **A row of the listing.** The front page is `ls -l /usr/games`. Each game is a row; the row you are on is reversed. A column says how many can play: `1p`, `2p`, `2p net`.
- **An attract screen.** Beside the listing, one screen shows the game you are on: its recording, its name, what it is, and an invitation to play.
- **Play.** On a game's page, Play runs the game itself in place of its screen, which widens to the whole page while it runs. The game keeps its own colours. Without a keyboard or room, a note says so and points home.

The listing grows downward and nothing is redesigned. The line under it counts the games. From eight games up it gains three controls that rewrite the command (A to Z, newest first, only games against someone). The listing has reached eight, so they are due; they are not built yet.

## Files

| File | What |
|---|---|
| `site/sign.svg` | The sign. |
| `site/media/<name>/name.svg` | A game's name, or a tool's, in the letters. |
| `site/favicon.svg`, `site/favicon.ico`, `site/apple-touch-icon.png`, `site/icon-512.png` | The small mark, for browsers, phones and avatars. |
| `site/card.png` | The picture beside a link to usr.games: the sign and its line, 1280 by 640. |

Draw them again with `make site`.

| Pinned file | What |
|---|---|
| `site/media/<game>/<game>.gif`, `.png` | A game's recording and its still, from its release: the game playing itself, in its own colours, 1320 by 672, under 3,000,000 bytes, looping. `scripts/pin.sh` brings them. |

**A game's screen shows its recording, and a game is listed only once one is pinned.** The sketches in cells that stood in before went with #10.
