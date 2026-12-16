#!/usr/bin/env bash
# Works out the version of the build at HEAD from its Conventional Commits.
#
#   scripts/next-version.sh [notes-file]
#
# Prints two key=value lines for $GITHUB_OUTPUT:
#   release=v1.3.0   the release to publish, empty when there is nothing to release
#   version=v1.3.0   what to stamp on the image: the release, else `git describe`
# and writes the release notes to notes-file when there is a release.
#
# It reads every commit in last-tag..HEAD, by ancestry. Never walk commits by date instead: a
# branch's commits are usually older than the release that merged just before it.
set -euo pipefail

notes_file=${1:-/dev/null}

tags=$(git tag --merged HEAD --sort=-v:refname --list 'v[0-9]*')
last=
while IFS= read -r t; do
  if [[ $t =~ ^v([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
    last=$t major=${BASH_REMATCH[1]} minor=${BASH_REMATCH[2]} patch=${BASH_REMATCH[3]}
    break
  fi
done <<<"$tags"
if [ -z "$last" ]; then
  echo "no vX.Y.Z tag is an ancestor of HEAD (shallow clone, or tags not fetched?)" >&2
  exit 1
fi

subject_re='^([a-z]+)(\(([^)]*)\))?(!)?: (.+)$'
footer_re=$'(^|\n)BREAKING[ -]CHANGE: '
bump=none breaking= feats= fixes= others=
log=$(git log --format='%h%x1f%s%x1f%b%x1e' "$last..HEAD")
while IFS= read -r -d $'\x1e' entry; do
  entry=${entry#$'\n'}
  hash=${entry%%$'\x1f'*} rest=${entry#*$'\x1f'}
  subject=${rest%%$'\x1f'*} body=${rest#*$'\x1f'}
  [[ $subject =~ $subject_re ]] || continue
  type=${BASH_REMATCH[1]} scope=${BASH_REMATCH[3]} bang=${BASH_REMATCH[4]} text=${BASH_REMATCH[5]}
  line="* ${scope:+**$scope:** }$text ($hash)"$'\n'
  if [ -n "$bang" ] || [[ $body =~ $footer_re ]]; then
    bump=major breaking+=$line
  fi
  case $type in
    feat) feats+=$line; [ "$bump" = major ] || bump=minor ;;
    fix) fixes+=$line; [ "$bump" != none ] || bump=patch ;;
    *) others+="* **$type${scope:+($scope)}:** $text ($hash)"$'\n' ;;
  esac
done <<<"$log"

case $bump in
  major) release=v$((major + 1)).0.0 ;;
  minor) release=v$major.$((minor + 1)).0 ;;
  patch) release=v$major.$minor.$((patch + 1)) ;;
  none) release= ;;
esac
# Re-running the build of an old commit must not rebuild a release that later commits got.
if [ -n "$release" ] && git rev-parse -q --verify "refs/tags/$release" >/dev/null; then
  echo "$release already exists on another commit: not releasing this one" >&2
  release=
fi

if [ -n "$release" ]; then
  {
    echo "## ${release#v} ($(date -u +%F))"
    if [ -n "$breaking" ]; then printf '\n#### Breaking Changes\n\n%s' "$breaking"; fi
    if [ -n "$feats" ]; then printf '\n#### Feature\n\n%s' "$feats"; fi
    if [ -n "$fixes" ]; then printf '\n#### Bug Fixes\n\n%s' "$fixes"; fi
    if [ -n "$others" ]; then printf '\n#### Other\n\n%s' "$others"; fi
  } >"$notes_file"
fi

echo "release=$release"
echo "version=${release:-$(git describe --tags --match 'v[0-9]*' HEAD)}"
