#!/usr/bin/env bash
# Copies the NUC's addon file into the AHC addon folder, replacing Data.lua only with a complete
# download (a half-written file would break the addon at the next /reload).
#   AHC_URL        the ahc web server (default http://nuc:4653)
#   AHC_ADDON_DIR  the addon folder (default: WoW Forever's AddOns/AHC on macOS)
set -euo pipefail
url="${AHC_URL:-http://nuc:4653}/api/addon/data.lua"
dir="${AHC_ADDON_DIR:-/Applications/World of Warcraft/_forever_/Interface/AddOns/AHC}"
tmp=$(mktemp "$dir/.Data.lua.XXXXXX")
trap 'rm -f "$tmp"' EXIT

if ! curl -fsS --max-time 30 -o "$tmp" "$url"; then
  echo "addon-sync: download from $url failed; kept the old Data.lua" >&2
  exit 1
fi
first=$(grep -m1 -v '^[[:space:]]*$' "$tmp" || true)
last=$(grep -v '^[[:space:]]*$' "$tmp" | tail -1 || true)
if [ "$first" != "AHC_DATA = {" ] || [ "$last" != "}" ]; then
  echo "addon-sync: incomplete file from $url; kept the old Data.lua" >&2
  exit 1
fi
if command -v luac >/dev/null && ! luac -p "$tmp" 2>/dev/null; then
  echo "addon-sync: file from $url doesn't parse; kept the old Data.lua" >&2
  exit 1
fi
chmod 644 "$tmp"
mv -f "$tmp" "$dir/Data.lua"
echo "addon-sync: updated $dir/Data.lua ($(wc -c <"$dir/Data.lua" | tr -d ' ') bytes); /reload in game to use it"
