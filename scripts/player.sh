#!/bin/sh
# Keeps glonk's player on the site, as glonk's tag VERSION has it: glonk.js, the page's half of
# glonk, which starts a game, hands it the keys and draws its frames on a canvas of its own. A
# game's page plays with it. Run it from anywhere in the repository:
#
#   scripts/player.sh v0.17.0
#
# The file goes in site/play/glonk/VERSION/, in place of any other version, and is downloaded
# from GitHub over https at that tag. glonk.js and the game talk to each other, so a game built
# with a glonk whose page protocol changed needs the player of that glonk: move both together.
#
# PLAYER_SOURCE points it elsewhere, for its test.

set -eu

fail() {
	printf '%s\n' "$@" >&2
	exit 1
}

[ $# -eq 1 ] || fail "Usage: scripts/player.sh VERSION, such as: scripts/player.sh v0.17.0"
version=$1
case $version in
'' | *[!v0-9.]*) fail "\"$version\" is not a version such as v0.17.0." ;;
esac
printf '%s\n' "$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' ||
	fail "\"$version\" is not a version such as v0.17.0."
command -v curl > /dev/null 2>&1 || fail "Keeping the player takes curl, and this machine has none."

cd "$(dirname "$0")/.."
[ -f games.lock.json ] && [ -d site ] || fail "$(pwd) is not the site's repository."

from=${PLAYER_SOURCE:-https://raw.githubusercontent.com/usrgames/glonk}
at="${from%/}/$version"

tmp=$(mktemp -d "${TMPDIR:-/tmp}/player.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM

curl -fsSL --proto '=https,file' --proto-redir '=https' -o "$tmp/glonk.js" "$at/web/glonk.js" ||
	fail "$at/web/glonk.js could not be downloaded, so the player was left as it was."
[ -s "$tmp/glonk.js" ] || fail "$at/web/glonk.js is empty, so the player was left as it was."

rm -rf site/play/glonk
mkdir -p "site/play/glonk/$version"
cp "$tmp"/* "site/play/glonk/$version/"
printf '%s\n' "Kept glonk's player at $version: site/play/glonk/$version/." "Now run make site, and commit what it wrote."
