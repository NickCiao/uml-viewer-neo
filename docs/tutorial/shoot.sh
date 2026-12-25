#!/bin/sh
# Re-shoot the tutorial's screenshots from examples/bakery. Run from the repo root.
# It drives macOS Chrome; elsewhere, name the browser, and what it needs if
# anything: as root or in a container, Chromium needs --no-sandbox, as in
#   CHROME=chromium CHROME_FLAGS=--no-sandbox docs/tutorial/shoot.sh
# The pictures take the machine's own monospaced font, so shoot all of them
# on one machine.
set -e
CHROME=${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}
command -v "$CHROME" >/dev/null || { echo "shoot.sh: no browser at $CHROME; set CHROME to one" >&2; exit 1; }
OUT=docs/tutorial
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# Everything is shot from a copy that starts with no policy and no report.
# What is lying about in examples/bakery/.umlv, a policy edited while
# following the tutorial say, then changes no picture.
cp -R examples/bakery "$TMP/bakery"
rm -rf "$TMP/bakery/.umlv"
PAGE="file://$TMP/bakery/.umlv/index.html"

# shot NAME URL HEIGHT: a 1200px-wide window at 2x. The page centres the
# diagram at full size when it fits, so HEIGHT just trims the empty space.
# The browser says a good deal as it works; that is shown only when it
# fails, and a picture is replaced only by one that was shot.
shot() {
  "$CHROME" $CHROME_FLAGS --headless=new --disable-gpu --hide-scrollbars --force-device-scale-factor=2 \
    --window-size=1200,"$3" --virtual-time-budget=10000 --screenshot="$TMP/$1.png" "$2" 2>"$TMP/said" &&
    [ -s "$TMP/$1.png" ] && mv "$TMP/$1.png" "$OUT/$1.png" ||
    { cat "$TMP/said" >&2; echo "shoot.sh: the browser did not shoot $1.png" >&2; exit 1; }
}

# First with no tests run, then with them.
go run ./cmd/umlv --no-open "$TMP/bakery"
shot unmeasured "$PAGE" 600
go run ./cmd/umlv --metrics --no-open "$TMP/bakery" >/dev/null
shot measured "$PAGE" 600
shot orders "$PAGE#f=orders" 340
shot card "$PAGE#s=report" 600
shot orders-card "$PAGE#s=orders" 600

# Last, with the mutation tool run as well: every picture above has one lamp
# a box, and this one two. It needs gremlins, which is not part of Go; with
# none on PATH the picture is left as it is.
if command -v gremlins >/dev/null; then
  go run ./cmd/umlv --mutate --no-open "$TMP/bakery" >/dev/null
  shot mutants "$PAGE#f=orders&s=orders/checkout" 600
else
  echo "shoot.sh: no gremlins on PATH, so mutants.png was not shot again" >&2
fi
