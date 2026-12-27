#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
set -euo pipefail

case "$PUBLICATION_MODE" in
  commit|create-pr|create-tag|create-release) ;;
  *) echo "Unsupported publication mode: $PUBLICATION_MODE" >&2; exit 1 ;;
esac
case "$TARGET" in
  homebrew|scoop|arch|nix|winget|chocolatey) ;;
  ebuild)
    [[ "$PUBLICATION_MODE" == create-pr && "${PULL_PACKAGER_MODE:-}" == publish &&
       "${VERIFICATION_RESULT:-}" == success && "${VERIFIED_BASE:-}" =~ ^[0-9a-f]{40}$ ]] ||
      { echo 'Gentoo publication requires create-pr mode and an independently verified candidate and base SHA' >&2; exit 1; }
    [[ "$(git rev-parse HEAD)" == "$VERIFIED_BASE" ]] ||
      { echo 'Verified Gentoo candidate base has changed' >&2; exit 1; }
    ;;
  flatpak)
    case "$PUBLICATION_MODE" in
      create-pr) ;;
      commit)
        [[ "${PULL_PACKAGER_MODE:-}" == publish && "${VERIFICATION_RESULT:-}" == success && "${VERIFIED_BASE:-}" =~ ^[0-9a-f]{40}$ ]] ||
          { echo 'Flatpak commit requires an independently verified staged candidate and its base SHA' >&2; exit 1; }
        [[ "$(git rev-parse HEAD)" == "$VERIFIED_BASE" ]] ||
          { echo 'Verified Flatpak candidate base has changed' >&2; exit 1; }
        ;;
      *) echo 'Flatpak supports review PR or verified commit before AetherPak publication' >&2; exit 1;;
    esac
    ;;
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
gentoo_updates=()
gentoo_removals=()
if [[ "$TARGET" == ebuild ]]; then
  remote_base=$(git ls-remote --exit-code origin "refs/heads/$base" | cut -f1)
  [[ "$remote_base" == "$VERIFIED_BASE" ]] ||
    { echo 'Overlay default branch advanced since Gentoo verification' >&2; exit 1; }
  # Retirement transport is deliberately opt-in and not exposed by the
  # Action or ordinary producer/receiver yet. Only an independently verified
  # artifact can reach the writer, using the exact base and receiver config.
  if [[ -e "$candidate/retirement-plans" ]]; then
    [[ "${PULL_PACKAGER_RETIREMENT_VERIFIED:-}" == true && -n "${PULL_PACKAGER_RETIREMENT_CONFIG:-}" ]] ||
      { echo "Gentoo retirement requires explicit independent verification" >&2; exit 1; }
    retirement_list=$(mktemp)
    if ! "${PULL_PACKAGER_BIN:-$RUNNER_TEMP/pull-packager}" gentoo-retirement --mode writer-plan \
        --config "$PULL_PACKAGER_RETIREMENT_CONFIG" --candidate "$candidate" --verified-base "$VERIFIED_BASE" > "$retirement_list"; then
      rm -f -- "$retirement_list"
      exit 1
    fi
    mapfile -d '' -t gentoo_removals < "$retirement_list"
    rm -f -- "$retirement_list"
    (( ${#gentoo_removals[@]} > 0 )) || exit 1
    for p in "${gentoo_removals[@]}"; do
      mode=$(git ls-tree "$VERIFIED_BASE" -- "$p")
      [[ "$mode" == 100644\ blob\ * || "$mode" == 100755\ blob\ * ]] ||
        { echo "Retirement target not a tracked regular file: $p" >&2; exit 1; }
    done
  fi
  managed_cache=false
  if [[ -f metadata/layout.conf ]] && awk '
    /^[[:space:]]*cache-formats[[:space:]]*=/ {
      sub(/^[^=]*=/, "")
      for (i=1; i<=NF; i++) if ($i=="md5-dict") found=1
      exit
    }
    END { exit !found }' metadata/layout.conf; then
    managed_cache=true
  fi
  while IFS= read -r -d '' source; do
    p=${source#"$candidate/"}
    if [[ "$p" == retirement-plans/* ]]; then
      (( ${#gentoo_removals[@]} > 0 )) || exit 1
      continue
    fi
    check="$p"
    while [[ "$check" != "." ]]; do
      [[ ! -L "$check" ]] || { echo "Destination symlink: $check" >&2; exit 1; }
      check=$(dirname "$check")
    done
    # Cache sidecars must belong to an exact staged ebuild. This write job
    # checks path, byte integrity and policy only; native evaluation belongs
    # to the independently verified credential-free candidate.
    if [[ "$p" == metadata/md5-cache/* ]]; then
      [[ "$managed_cache" == true && "$p" =~ ^metadata/md5-cache/([A-Za-z0-9][A-Za-z0-9_.+-]*)/([A-Za-z0-9][A-Za-z0-9_.+-]*)$ ]] ||
        { echo "Disallowed Gentoo cache path: $p" >&2; exit 1; }
      category=${BASH_REMATCH[1]}
      pf=${BASH_REMATCH[2]}
      recipes=("$candidate/$category/"*/"$pf.ebuild")
      [[ ${#recipes[@]} == 1 && -f "${recipes[0]}" && -f "${recipes[0]%/*}/Manifest" ]] ||
        { echo "Gentoo cache has no exact staged package: $p" >&2; exit 1; }
      recipe_dir=${recipes[0]%/*}
      [[ "$pf" == "${recipe_dir##*/}-"* ]] ||
        { echo "Gentoo cache package mismatch: $p" >&2; exit 1; }
      md5=$(md5sum "${recipes[0]}")
      md5=${md5%% *}
      awk -v md5="$md5" '
        /^_md5_=/ { checksums++; if ($0 != "_md5_=" md5) bad=1 }
        /^DEFINED_PHASES=/ { phases++; if (length($0)==15) bad=1 }
        END { exit bad || checksums != 1 || phases != 1 }' "$source" ||
        { echo "Gentoo cache does not match staged ebuild: $p" >&2; exit 1; }
      [[ ! -d "$p" ]] ||
        { echo "Destination is a directory: $p" >&2; exit 1; }
      if [[ -f "$p" ]] && cmp -s -- "$source" "$p"; then continue; fi
      gentoo_updates+=("$p")
      continue
    fi
    [[ "$p" =~ ^([A-Za-z0-9][A-Za-z0-9_.+-]*)/([A-Za-z0-9][A-Za-z0-9_.+-]*)/(.+)$ ]] ||
      { echo "Invalid Gentoo package path: $p" >&2; exit 1; }
    category=${BASH_REMATCH[1]}
    package=${BASH_REMATCH[2]}
    filename=${BASH_REMATCH[3]}
    if [[ -f "$p" ]] && cmp -s -- "$source" "$p"; then continue; fi
    if [[ "$filename" == metadata.xml ]]; then
      # Existing metadata is human-owned unless the verified base explicitly
      # authorizes this exact before/after pair for the package.
      if [[ -e "${p%/*}" ]]; then
        policy="metadata/pull-packager/${p%/*}"
        for member in before after; do
          entry="$policy/$member.xml"
          mode="$(git ls-tree "$VERIFIED_BASE" -- "$entry")"
          [[ "$mode" == 100644\ blob\ * || "$mode" == 100755\ blob\ * ]] ||
            { echo "Disallowed Gentoo metadata change: $p" >&2; exit 1; }
        done
        [[ -f "$p" ]] &&
          git show "$VERIFIED_BASE:$policy/before.xml" | cmp -s -- "$p" - &&
          git show "$VERIFIED_BASE:$policy/after.xml" | cmp -s -- "$source" - ||
          { echo "Disallowed Gentoo metadata change: $p" >&2; exit 1; }
      fi
      [[ -f "$candidate/${p%/*}/Manifest" ]] ||
        { echo "Gentoo metadata requires a staged Manifest: $p" >&2; exit 1; }
      compgen -G "$candidate/${p%/*}/$package-*.ebuild" >/dev/null ||
        { echo "Gentoo metadata requires a staged ebuild: $p" >&2; exit 1; }
    elif [[ "$filename" != Manifest ]]; then
      [[ ! -e "$p" && "$filename" == "$package-"* && "$filename" =~ ^[A-Za-z0-9_.+-]+\.ebuild$ ]] ||
        { echo "Disallowed Gentoo package change: $p" >&2; exit 1; }
      if [[ "$managed_cache" == true && ! -f "$candidate/metadata/md5-cache/$category/${filename%.ebuild}" ]]; then
        echo "Gentoo ebuild requires a staged cache entry: $p" >&2
        exit 1
      fi
    fi
    [[ ! -d "$p" ]] ||
      { echo "Destination is a directory: $p" >&2; exit 1; }
    gentoo_updates+=("$p")
  done < <(find "$candidate" -type f -print0)
  # All addition and removal paths have been preflighted before mutation.
  for p in "${gentoo_removals[@]}"; do git rm -- "$p"; done
  for p in "${gentoo_updates[@]}"; do
    mkdir -p "$(dirname "$p")"
    cp -- "$candidate/$p" "$p"
    git add -- "$p"
  done
else
  while IFS= read -r -d '' source; do
    p=${source#"$candidate/"}
    safe_path="$p"
    if [[ "$TARGET:$p" == arch:packages/*/.SRCINFO ]]; then safe_path="${p%/.SRCINFO}/SRCINFO"; fi
    [[ "$safe_path" =~ ^[A-Za-z0-9_.+-]+(/[A-Za-z0-9_.+-]+)*$ && "$safe_path" != .* && "$safe_path" != */.* ]]
    case "$TARGET:$p" in
      homebrew:Formula/*.rb|homebrew:Casks/*.rb|scoop:bucket/*.json|arch:packages/*/PKGBUILD|arch:packages/*/.SRCINFO|nix:packages/*/default.nix|winget:manifests/*.yaml|chocolatey:packages/*.nuspec|chocolatey:packages/*/tools/*.ps1|flatpak:aetherpak.yaml|flatpak:flatpak/apps/*.json|flatpak:manifests/*.json) ;;
      arch:packages/*/upstream-license-*.txt)
        [[ "$p" =~ ^packages/[A-Za-z0-9][A-Za-z0-9_.+-]*/upstream-license-[1-9][0-9]*\.txt$ ]] ||
          { echo "Disallowed Arch license path: $p" >&2; exit 1; }
        ;;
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
fi
if git diff --cached --quiet; then
  echo "No package changes."
  exit 0
fi
summary_dir=$(mktemp -d)
trap 'rm -rf "$summary_dir"' EXIT
mkdir -p "$summary_dir/before" "$summary_dir/after"
git diff --cached --name-only --no-renames -z > "$summary_dir/paths"
if [[ "$TARGET" == ebuild ]]; then
  # Include the full tracked package snapshots, so unchanged versions and
  # existing Manifest records are available as evidence.
  declare -A summary_packages=()
  while IFS= read -r -d '' file; do
    if [[ "$file" =~ ^metadata/md5-cache/([^/]+)/([^/]+)$ ]]; then
      category=${BASH_REMATCH[1]}
      pf=${BASH_REMATCH[2]}
      # Cache-only repairs and retired cache entries belong to the exact
      # tracked ebuild in HEAD or the staged tree, not metadata/md5-cache.
      declare -A cache_packages=()
      while IFS= read -r -d '' recipe; do
        [[ "$recipe" == "$category/"*"/$pf.ebuild" ]] || continue
        package=${recipe%/*}
        [[ "${package#"$category/"}" != */* && "$pf" == "${package##*/}-"* ]] || continue
        cache_packages["$package"]=1
      done < <(git ls-tree -r --name-only -z HEAD -- "$category"; git ls-files -z -- "$category")
      [[ ${#cache_packages[@]} == 1 ]] ||
        { echo "Gentoo cache summary has no unique tracked recipe: $file" >&2; exit 1; }
      for pkg in "${!cache_packages[@]}"; do summary_packages["$pkg"]=1; done
    else
      [[ "$file" =~ ^([^/]+/[^/]+)/.+$ ]] || exit 1
      summary_packages["${BASH_REMATCH[1]}"]=1
    fi
  done < "$summary_dir/paths"
  for pkg in "${!summary_packages[@]}"; do
    git ls-tree -r --name-only -z HEAD -- "$pkg" >> "$summary_dir/paths"
    git ls-files -z -- "$pkg" >> "$summary_dir/paths"
  done
fi
while IFS= read -r -d '' file; do
  for side in before after; do
    ref="HEAD:$file"
    if [[ "$side" == after ]]; then ref=":$file"; fi
    if git cat-file -e "$ref" 2>/dev/null; then
      mkdir -p "$summary_dir/$side/$(dirname "$file")"
      git show "$ref" > "$summary_dir/$side/$file"
    fi
  done
done < "$summary_dir/paths"
notes="$summary_dir/notes.md"
args=(summarize --before "$summary_dir/before" --after "$summary_dir/after" --output "$notes")
if [[ -n "${SUMMARY_TEMPLATE:-}" ]]; then args+=(--template-file "$SUMMARY_TEMPLATE"); fi
"${PULL_PACKAGER_BIN:-$RUNNER_TEMP/pull-packager}" "${args[@]}"
if [[ "${VERIFICATION_RESULT:-success}" == failure ]]; then
  [[ "$PUBLICATION_MODE" == create-pr ]] || { echo "Failed verification requires PR publication" >&2; exit 1; }
  printf '\n**Verification failed. Do not merge until the failures are resolved.**\n' >> "$notes"
fi
git config user.name 'github-actions[bot]'
git config user.email '41898282+github-actions[bot]@users.noreply.github.com'
if [[ "$PUBLICATION_MODE" == create-pr ]]; then
  branch="${PR_BRANCH:-pull-packager/$TARGET}"
  git check-ref-format --branch "$branch" >/dev/null
  [[ "$branch" != "$base" && "$branch" != -* ]]
  existing=$(gh pr list --state open --head "$branch" --base "$base" --json url --jq '.[0].url // ""')
  remote_sha=$(git ls-remote --heads origin "refs/heads/$branch" | cut -f1)
  if [[ -n "$remote_sha" && -z "$existing" ]]; then
    # A closed PR may leave its branch behind; only replace a known bot branch.
    known=$(gh pr list --state all --head "$branch" --base "$base" --json url --jq '.[0].url // ""')
    [[ -n "$known" ]] || { echo "Refusing to replace unrelated branch $branch" >&2; exit 1; }
  fi
  git switch -C "$branch"
  git commit -m "Update $TARGET packages"
  git push --force-with-lease="refs/heads/$branch:$remote_sha" origin "HEAD:refs/heads/$branch"
  if [[ -n "$existing" ]]; then
    gh pr edit "$existing" --title "Update $TARGET packages" --body-file "$notes"
  else
    if gh pr create --head "$branch" --base "$base" --title "Update $TARGET packages" --body-file "$notes"; then
      exit 0
    else
      status=$?
      # Only undo a branch created by this attempt, and only if GitHub can
      # confirm that no PR was created despite the failed command.
      if [[ -z "$remote_sha" ]]; then
        if known=$(gh pr list --state all --head "$branch" --base "$base" --json url --jq '.[0].url // ""'); then
          if [[ -z "$known" ]]; then
            pushed_sha=$(git rev-parse HEAD)
            if git push --force-with-lease="refs/heads/$branch:$pushed_sha" origin ":refs/heads/$branch"; then
              echo "Removed newly created review branch after PR creation failed." >&2
            else
              echo "Review branch changed; leaving it untouched for manual recovery." >&2
            fi
          fi
        fi
      fi
      echo "Could not create package review PR; check Actions PR permissions and the review branch." >&2
      exit "$status"
    fi
  fi
  exit 0
fi
git commit -m "Update $TARGET packages"
git push origin "HEAD:refs/heads/$base"
if [[ "$PUBLICATION_MODE" == create-tag || "$PUBLICATION_MODE" == create-release ]]; then
  # Calendar version using UTC, with unique SemVer build metadata for same-day updates.
  date_tag=$(date -u +%Y.%-m.%-d)
  tag="$date_tag"
  n=1
  while [[ -n "$(git ls-remote --tags origin "refs/tags/$tag")" ]]; do
    n=$((n+1))
    tag="$date_tag+$n"
  done
  if [[ "$PUBLICATION_MODE" == create-tag ]]; then
    git tag "$tag"
    git push origin "refs/tags/$tag"
  else
    gh release create "$tag" --target "$(git rev-parse HEAD)" --title "$tag" --notes-file "$notes"
  fi
fi
