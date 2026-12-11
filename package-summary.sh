#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
# Read staged Git blobs, not executable package recipes.
set -euo pipefail
version() {
  case "$1" in
    bucket/*.json) jq -er '.version | select(type == "string" or type == "number")' ;;
    Casks/*.rb|Formula/*.rb) sed -nE 's/^[[:space:]]*version[[:space:]]+["\x27]([^"\x27]+)["\x27].*$/\1/p' | head -n 1 ;;
    packages/*/PKGBUILD) sed -nE 's/^[[:space:]]*pkgver=["\x27]?([^"\x27[:space:]]+).*/\1/p' | head -n 1 ;;
    packages/*/*.nix) sed -nE 's/^[[:space:]]*version[[:space:]]*=[[:space:]]*"([^"]+)".*/\1/p' | head -n 1 ;;
    manifests/*.yaml) sed -nE 's/^[[:space:]]*PackageVersion:[[:space:]]*"?([^"[:space:]]+).*/\1/p' | head -n 1 ;;
    *) cat >/dev/null; return 1 ;;
  esac
}
cell() {
  local s="$1"
  s=$(printf '%s' "$s" | tr '\r\n\t' '   ')
  printf '%s' "$s" | sed -e 's/\&/\&amp;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g' -e 's/|/\&#124;/g' -e 's/`/\&#96;/g'
}
printf '# Package updates\n\n'
printf '| Package | Previous version | New version | Change |\n'
printf '| --- | --- | --- | --- |\n'
while IFS= read -r -d '' file; do
  before=; after=
  if git cat-file -e "HEAD:$file" 2>/dev/null; then
    before=$(git show "HEAD:$file" | version "$file") || before=
  fi
  if git cat-file -e ":$file" 2>/dev/null; then
    after=$(git show ":$file" | version "$file") || after=
  fi
  name=$(basename "$file")
  case "$file" in
    Casks/*|Formula/*) name=${name%.rb} ;;
    bucket/*) name=${name%.json} ;;
    packages/*/*) name=${file#packages/}; name=${name%%/*} ;;
  esac
  if ! git cat-file -e "HEAD:$file" 2>/dev/null; then change=Added
  elif ! git cat-file -e ":$file" 2>/dev/null; then change=Removed
  elif [[ -n "$before" && -n "$after" && "$before" != "$after" ]]; then change='Version changed'
  else change='Package metadata changed'
  fi
  printf '| %s | %s | %s | %s |\n' "$(cell "$name")" "$(cell "${before:-—}")" "$(cell "${after:-—}")" "$change"
done < <(git diff --cached --name-only --no-renames -z)
printf '\n[View the package repository](%s)\n' "${GITHUB_SERVER_URL:-https://github.com}/${GITHUB_REPOSITORY:-}"
