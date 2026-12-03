#!/usr/bin/env bash
# Records the README's GIF and every theme's screenshot from the demo
# room (cmd/demo), with VHS in Docker so nothing but Docker and Go is
# needed. Run from anywhere; outputs land in docs/media.
#
#   docs/media/record.sh            # everything
#   docs/media/record.sh demo       # only the GIF
#   docs/media/record.sh themes     # only the screenshots
set -euo pipefail

root=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
cd "$root"
what=${1:-all}
image=ghcr.io/charmbracelet/vhs:v0.12.1

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/bin" "$work/tapes"
# Static Linux builds, so they run in the image whatever the host is.
CGO_ENABLED=0 GOOS=linux go build -o "$work/bin/ngchat" ./cmd/ngchat
CGO_ENABLED=0 GOOS=linux go build -o "$work/bin/demo" ./cmd/demo

# tape NAME TEMPLATE THEME: writes a tape with the placeholders filled.
tape() {
  local json
  json=$(go run ./cmd/demo -vhs-theme "$3")
  sed -e "s|@NAME@|$1|g" -e "s|@THEME@|$json|" "$2" >"$work/tapes/$1.tape"
}

vhs() {
  docker run --rm --user "$(id -u):$(id -g)" -e HOME=/tmp \
    -v "$root:/vhs" -v "$work/bin:/opt/bin:ro" -v "$work/tapes:/tapes:ro" \
    "$image" "/tapes/$1.tape" >/dev/null
  echo "recorded $1"
}

if [[ $what == all || $what == demo ]]; then
  tape demo docs/media/demo.tape ngchat
  vhs demo
fi
if [[ $what == all || $what == themes ]]; then
  for name in ${THEMES:-$(go run ./cmd/demo -themes)}; do
    tape "$name" docs/media/theme.tape "$name"
    vhs "$name"
  done
fi
