#!/usr/bin/env bash
# Exercise publication against a local Git remote; mock only GitHub API operations.
set -euo pipefail
script="$(cd "$(dirname "$0")/.." && pwd)/publish.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export PATH="$tmp/bin:$PATH"
mkdir -p "$tmp/bin"
cat > "$tmp/bin/gh" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "$GH_TEST_LOG"
case "$1 $2" in
  'repo view') echo main;;
  'pr list') echo '';;
  'pr create'|'release create')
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
        ;;
      *)
        git --git-dir="$tmp/$mode.git" show main:bucket/example.json | grep -q '1.0.0'
        if [[ "$mode" == create-tag ]]; then
          git --git-dir="$tmp/$mode.git" tag --list 'packages-*' | grep -q .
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
(
  cd "$tmp/create-release"
  printf '{"version":"1.1.0"}\n' > candidate/bucket/example.json
  export GH_TEST_LOG="$tmp/update.log" GH_TEST_NOTES="$tmp/update.notes"
  export GITHUB_REF=refs/heads/main TARGET=scoop OUTPUT=candidate PUBLICATION_MODE=create-release
  bash "$script"
  grep -q '| example | 1.0.0 | 1.1.0 | Version changed |' "$GH_TEST_NOTES"
  ! grep -q 'diff --git' "$GH_TEST_NOTES"
)
echo 'Publication modes and identical PR/release notes verified'
