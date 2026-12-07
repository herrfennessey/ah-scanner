#!/usr/bin/env bash
# Tests deploy/addon-sync.sh against a local web server: bash deploy/addon-sync_test.sh
set -u
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d); trap 'kill $srv 2>/dev/null; rm -rf "$tmp"' EXIT
mkdir -p "$tmp/www/api/addon" "$tmp/addon"
port=$((20000 + RANDOM % 20000))
(cd "$tmp/www" && exec python3 -m http.server "$port" --bind 127.0.0.1 >/dev/null 2>&1) & srv=$!
for _ in $(seq 50); do curl -s "http://127.0.0.1:$port/" >/dev/null && break; sleep 0.1; done
fails=0
check() { if [ "$1" != "$2" ]; then echo "FAIL $3: got [$1], want [$2]"; fails=$((fails + 1)); fi; }
sync() { AHC_URL="http://127.0.0.1:$port" AHC_ADDON_DIR="$tmp/addon" bash "$here/addon-sync.sh" >/dev/null 2>&1; echo $?; }

printf 'AHC_DATA = {\nv=1,\n}\n' > "$tmp/www/api/addon/data.lua"
check "$(sync)" 0 "good file exits 0"
check "$(head -1 "$tmp/addon/Data.lua")" "AHC_DATA = {" "good file installed"

printf 'AHC_DATA = {\nv=1,\n' > "$tmp/www/api/addon/data.lua"   # truncated
check "$(sync)" 1 "truncated file exits 1"
check "$(tail -1 "$tmp/addon/Data.lua")" "}" "truncated file kept the old one"

: > "$tmp/www/api/addon/data.lua"                                  # empty
check "$(sync)" 1 "empty file exits 1"
check "$(tail -1 "$tmp/addon/Data.lua")" "}" "empty file kept the old one"

kill $srv; wait $srv 2>/dev/null
check "$(sync)" 1 "server down exits 1"
check "$(tail -1 "$tmp/addon/Data.lua")" "}" "server down kept the old one"
check "$(ls "$tmp/addon" | wc -l | tr -d ' ')" 1 "no temp files left behind"

[ "$fails" -eq 0 ] && echo ok || { echo "$fails failed"; exit 1; }
