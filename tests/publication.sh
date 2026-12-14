#!/usr/bin/env bash
# Exercise publication against a local Git remote; mock only GitHub API operations.
set -euo pipefail
script="$(cd "$(dirname "$0")/.." && pwd)/publish.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export PATH="$tmp/bin:$PATH"
: "${PULL_PACKAGER_BIN:?set path to built CLI}"
mkdir -p "$tmp/bin"
cat > "$tmp/bin/gh" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "$GH_TEST_LOG"
case "$1 $2" in
  'repo view') echo main;;
  'pr list')
    if [[ "${GH_TEST_LIST_FAIL_AFTER_CREATE:-false}" == true ]] && grep -q '^pr create ' "$GH_TEST_LOG"; then exit 1; fi
    if [[ -f "$GH_TEST_NOTES" ]]; then echo https://example.invalid/pr/1; fi;;
  'pr create'|'pr edit'|'release create')
    if [[ "$1 $2" == 'pr create' && "${GH_TEST_CREATE_FAIL:-false}" == true ]]; then exit 17; fi
    while (($#)); do
      case "$1" in
        --body-file|--notes-file) cp "$2" "$GH_TEST_NOTES"; exit 0;;
      esac
      shift
    done
    exit 1;;
  *) exit 1;;
esac
MOCK
chmod +x "$tmp/bin/gh"
git init -q -b main "$tmp/seed"
git -C "$tmp/seed" -c user.name=test -c user.email=test@example.invalid commit -q --allow-empty -m initial
for mode in commit create-pr create-tag create-release; do
  git clone -q --bare "$tmp/seed" "$tmp/$mode.git"
  git clone -q "$tmp/$mode.git" "$tmp/$mode"
  (
    cd "$tmp/$mode"
    export GH_TEST_LOG="$tmp/$mode.log" GH_TEST_NOTES="$tmp/$mode.notes"
    export GITHUB_REF=refs/heads/main TARGET=scoop OUTPUT=candidate PUBLICATION_MODE="$mode"
    mkdir -p candidate/bucket
    printf '{"version":"1.0.0"}\n' > candidate/bucket/example.json
    bash "$script"
    case "$mode" in
      create-pr)
        ! git --git-dir="$tmp/$mode.git" cat-file -e main:bucket/example.json 2>/dev/null
        git --git-dir="$tmp/$mode.git" for-each-ref --format='%(refname)' refs/heads/pull-packager/ | grep -q .
        grep -q '^pr create ' "$GH_TEST_LOG"
        git switch main
        printf '{"version":"1.1.0"}\n' > candidate/bucket/example.json
        bash "$script"
        grep -q '^pr edit ' "$GH_TEST_LOG"
        git --git-dir="$tmp/$mode.git" show pull-packager/scoop:bucket/example.json | grep -q '1.1.0'
        # Restore first notes for the common-renderer comparison.
        printf '# Package updates\n\n| Package | Previous version | New version | Change |\n| --- | --- | --- | --- |\n| example | — | 1.0.0 | Added |\n' > "$GH_TEST_NOTES"
        ;;
      *)
        git --git-dir="$tmp/$mode.git" show main:bucket/example.json | grep -q '1.0.0'
        if [[ "$mode" == create-tag ]]; then
          git --git-dir="$tmp/$mode.git" tag --list | grep -q .
        elif [[ "$mode" == create-release ]]; then
          grep -q '^release create ' "$GH_TEST_LOG"
        fi
        head=$(git rev-parse HEAD)
        bash "$script"
        [[ "$(git rev-parse HEAD)" == "$head" ]]
        [[ "$(grep -c '^release create ' "$GH_TEST_LOG" || true)" -le 1 ]]
        ;;
    esac
  )
done
cmp "$tmp/create-pr.notes" "$tmp/create-release.notes"
grep -q '| example | — | 1.0.0 | Added |' "$tmp/create-pr.notes"
echo 'Publication modes and identical PR/release notes verified'

# Flatpak commit is explicitly restricted to a verified staged candidate.
git clone -q --bare "$tmp/seed" "$tmp/flatpak.git"
git clone -q "$tmp/flatpak.git" "$tmp/flatpak"
(
  cd "$tmp/flatpak"
  export GH_TEST_LOG="$tmp/flatpak.log" GH_TEST_NOTES="$tmp/flatpak.notes"
  export GITHUB_REF=refs/heads/main TARGET=flatpak OUTPUT=candidate PUBLICATION_MODE=commit
  export PULL_PACKAGER_MODE=publish
  mkdir -p candidate
  printf '{"apps":[]}\n' > candidate/aetherpak.yaml
  head=$(git rev-parse HEAD)
  export VERIFIED_BASE="$head"
  for result in '' failure skipped; do
    if VERIFICATION_RESULT="$result" bash "$script"; then exit 1; fi
    [[ "$(git rev-parse HEAD)" == "$head" ]]
    git diff --cached --quiet
  done
  if VERIFICATION_RESULT=success VERIFIED_BASE=0000000000000000000000000000000000000000 bash "$script"; then exit 1; fi
  if VERIFICATION_RESULT=success PULL_PACKAGER_MODE=pull bash "$script"; then exit 1; fi
  VERIFICATION_RESULT=failure PUBLICATION_MODE=create-pr bash "$script"
  [[ "$(git --git-dir="$tmp/flatpak.git" rev-parse main)" == "$head" ]]
  grep -Fq 'Verification failed' "$GH_TEST_NOTES"
  git switch main
  VERIFICATION_RESULT=success bash "$script"
  git --git-dir="$tmp/flatpak.git" show main:aetherpak.yaml | grep -Fq '"apps":[]'
  export VERIFIED_BASE="$(git rev-parse HEAD)"
  VERIFICATION_RESULT=success bash "$script"
  [[ "$(git rev-parse HEAD)" == "$VERIFIED_BASE" ]]
)

# Failure to create a review PR must not strand a newly-created branch
# when GitHub confirms no PR exists. Unknown outcomes stay fail-closed.
for outcome in rollback unknown unrelated; do
  git clone -q --bare "$tmp/seed" "$tmp/$outcome.git"
  git clone -q "$tmp/$outcome.git" "$tmp/$outcome"
  (
    cd "$tmp/$outcome"
    export GH_TEST_LOG="$tmp/$outcome.log" GH_TEST_NOTES="$tmp/$outcome.notes"
    export GITHUB_REF=refs/heads/main TARGET=scoop OUTPUT=candidate PUBLICATION_MODE=create-pr
    export GH_TEST_CREATE_FAIL=true
    if [[ "$outcome" == unknown ]]; then export GH_TEST_LIST_FAIL_AFTER_CREATE=true; fi
    if [[ "$outcome" == unrelated ]]; then git push origin HEAD:refs/heads/pull-packager/scoop; fi
    mkdir -p candidate/bucket
    printf '{"version":"1.0.0"}\n' > candidate/bucket/example.json
    head=$(git rev-parse HEAD)
    if bash "$script"; then exit 1; fi
    [[ "$(git --git-dir="$tmp/$outcome.git" rev-parse main)" == "$head" ]]
    branch=$(git ls-remote --heads origin refs/heads/pull-packager/scoop)
    case "$outcome" in
      rollback) [[ -z "$branch" ]];;
      unknown) [[ -n "$branch" ]];;
      unrelated) [[ "$branch" == "$head"$'\t'refs/heads/pull-packager/scoop ]];;
    esac
  )
done

# Verified Arch licence resources are published with their owning PKGBUILD.
git clone -q --bare "$tmp/seed" "$tmp/arch-license.git"
git clone -q "$tmp/arch-license.git" "$tmp/arch-license"
(
  cd "$tmp/arch-license"
  export GH_TEST_LOG="$tmp/arch-license.log" GH_TEST_NOTES="$tmp/arch-license.notes"
  export GITHUB_REF=refs/heads/main TARGET=arch OUTPUT=candidate PUBLICATION_MODE=commit
  export PULL_PACKAGER_MODE=publish VERIFICATION_RESULT=success
  mkdir -p candidate/packages/example
  printf 'pkgname=example\npkgver=1.0.0\npkgrel=1\n' > candidate/packages/example/PKGBUILD
  printf 'Example verified license text\n' > candidate/packages/example/upstream-license-1.txt
  bash "$script"
  git --git-dir="$tmp/arch-license.git" show main:packages/example/upstream-license-1.txt | grep -Fx 'Example verified license text'
  git --git-dir="$tmp/arch-license.git" show main:packages/example/PKGBUILD | grep -Fx 'pkgver=1.0.0'
  head=$(git rev-parse HEAD)
  for path in packages/example/upstream-license-zero.txt packages/example/upstream-license-0.txt packages/example/nested/upstream-license-1.txt packages/example/other.txt; do
    mkdir -p "candidate/$(dirname "$path")"
    printf 'not allowed\n' > "candidate/$path"
    if bash "$script"; then exit 1; fi
    [[ "$(git --git-dir="$tmp/arch-license.git" rev-parse main)" == "$head" ]]
    rm "candidate/$path"
  done
)
