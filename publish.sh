#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
set -euo pipefail

case "$PUBLICATION_MODE" in
  commit|create-pr|create-tag|create-release) ;;
  *) echo "Unsupported publication mode: $PUBLICATION_MODE" >&2; exit 1 ;;
esac
case "$TARGET" in
  homebrew|scoop|arch|nix|winget|chocolatey) ;;
  *) echo "Target $TARGET requires its own publication pipeline" >&2; exit 1 ;;
esac
# Never publish from an arbitrary PR or tag checkout.
base=$(gh repo view --json defaultBranchRef --jq .defaultBranchRef.name)
[[ "$GITHUB_REF" == "refs/heads/$base" ]]
git diff --quiet
git diff --cached --quiet
[[ -d "$OUTPUT" && ! -L "$OUTPUT" ]]
if [[ -n "$(find "$OUTPUT" -type l -print -quit)" ]]; then
  echo "Candidate contains a symlink" >&2
  exit 1
fi
# Do not overwrite local symlinks, even in a trusted checkout.
candidate=$(cd "$OUTPUT" && pwd -P)
root=$(git rev-parse --show-toplevel)
[[ "$candidate" != "$root" ]]
cd "$root"
while IFS= read -r -d '' source; do
  p=${source#"$candidate/"}
  safe_path="$p"
  if [[ "$TARGET:$p" == arch:packages/*/.SRCINFO ]]; then safe_path="${p%/.SRCINFO}/SRCINFO"; fi
  [[ "$safe_path" =~ ^[A-Za-z0-9_.+-]+(/[A-Za-z0-9_.+-]+)*$ && "$safe_path" != .* && "$safe_path" != */.* ]]
  case "$TARGET:$p" in
    homebrew:Formula/*.rb|homebrew:Casks/*.rb|scoop:bucket/*.json|arch:packages/*/PKGBUILD|arch:packages/*/.SRCINFO|nix:packages/*/default.nix|winget:manifests/*.yaml|chocolatey:packages/*.nuspec|chocolatey:packages/*/tools/*.ps1) ;;
    *) echo "Disallowed package path: $p" >&2; exit 1 ;;
  esac
  check="$p"
  while [[ "$check" != "." ]]; do
    if [[ -L "$check" ]]; then echo "Destination symlink: $check" >&2; exit 1; fi
    check=$(dirname "$check")
  done
  mkdir -p "$(dirname "$p")"
  cp -- "$source" "$p"
  git add -- "$p"
done < <(find "$candidate" -type f -print0)
if git diff --cached --quiet; then
  echo "No package changes."
  exit 0
fi
notes=$(mktemp)
trap 'rm -f "$notes"' EXIT
{
  printf '# Package updates\n\n'
  git diff --cached --stat
  printf '\n## Changed files\n\n'
  git diff --cached --name-status
  printf '\n## Package differences\n\n'
  printf '~~~diff\n'
  git diff --cached --no-ext-diff --unified=1
  printf '~~~\n'
} > "$notes"
git config user.name 'github-actions[bot]'
git config user.email '41898282+github-actions[bot]@users.noreply.github.com'
if [[ "$PUBLICATION_MODE" == create-pr ]]; then
  tree=$(git write-tree)
  branch="pull-packager/$TARGET-${tree:0:12}"
  existing=$(gh pr list --state open --head "$branch" --base "$base" --json url --jq '.[0].url // ""')
  if [[ -n "$existing" ]]; then echo "$existing"; exit 0; fi
  git switch -c "$branch"
  git commit -m "Update $TARGET packages"
  git push origin "HEAD:refs/heads/$branch"
  gh pr create --head "$branch" --base "$base" --title "Update $TARGET packages" --body-file "$notes"
  exit 0
fi
git commit -m "Update $TARGET packages"
git push origin "HEAD:refs/heads/$base"
if [[ "$PUBLICATION_MODE" == create-tag || "$PUBLICATION_MODE" == create-release ]]; then
  tag="packages-$(git rev-parse --short=12 HEAD)"
  if [[ "$PUBLICATION_MODE" == create-tag ]]; then
    git tag "$tag"
    git push origin "refs/tags/$tag"
  else
    gh release create "$tag" --target "$(git rev-parse HEAD)" --title "Package updates $tag" --notes-file "$notes"
  fi
fi
