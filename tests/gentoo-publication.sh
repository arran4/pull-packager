#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
set -euo pipefail
repo=$(cd "$(dirname "$0")/.." && pwd)
test_dir=$(mktemp -d)
trap 'rm -rf "$test_dir"' EXIT
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
git init -q --bare "$test_dir/remote.git"
git init -qb main "$test_dir/overlay"
mkdir "$test_dir/bin"
cat > "$test_dir/bin/gh" <<'GH'
#!/usr/bin/env bash
set -euo pipefail
case "$1 $2" in
  'repo view') echo main ;;
  'pr list') : ;;
  'pr create')
    printf '%s\n' "$@" > "$GENTOO_TEST_PR_CALL"
    while [[ "$#" -gt 0 ]]; do
      if [[ "$1" == --body-file ]]; then cp -- "$2" "$GENTOO_TEST_PR_CALL.body"; break; fi
      shift
    done
    ;;
  *) exit 1 ;;
esac
GH
chmod +x "$test_dir/bin/gh"
go build -o "$test_dir/bin/pull-packager" "$repo/cmd/pull-packager"
export PATH="$test_dir/bin:$PATH" PULL_PACKAGER_BIN="$test_dir/bin/pull-packager"
export GENTOO_TEST_PR_CALL="$test_dir/pr"
export GITHUB_REF=refs/heads/main TARGET=ebuild OUTPUT="$test_dir/candidate"
export GITHUB_REPOSITORY=example/overlay
export GITHUB_WORKFLOW_REF=example/overlay/.github/workflows/pull.yml@refs/heads/main
export GITHUB_WORKFLOW_SHA=1111111111111111111111111111111111111111
export PUBLICATION_MODE=create-pr PULL_PACKAGER_MODE=publish VERIFICATION_RESULT=success
cd "$test_dir/overlay"
pkg=app-misc/example-bin
mkdir -p "$pkg/files" "$OUTPUT/$pkg" metadata
printf 'cache-formats = md5-dict\n' > metadata/layout.conf
printf 'local patch\n' > "$pkg/files/local.patch"
printf 'old ebuild\n' > "$pkg/example-bin-1.0.ebuild"
printf 'DIST example-1.0.tar.gz 12 SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n' > "$pkg/Manifest"
policy="metadata/pull-packager/$pkg"
mkdir -p "$policy"
printf '<pkgmetadata><!-- human --></pkgmetadata>\n' > "$pkg/metadata.xml"
cp "$pkg/metadata.xml" "$policy/before.xml"
printf '<pkgmetadata><!-- approved --></pkgmetadata>\n' > "$policy/after.xml"
git add .
git -c user.name=test -c user.email=test@example.invalid commit -qm base
git remote add origin "$test_dir/remote.git"
git push -q origin main
export VERIFIED_BASE
VERIFIED_BASE=$(git rev-parse HEAD)
cp -R "$pkg/." "$OUTPUT/$pkg/"
printf 'new ebuild\n' > "$OUTPUT/$pkg/example-bin-1.1.ebuild"
mkdir -p "$OUTPUT/metadata/md5-cache/app-misc"
# The actual canonical bytes are tested against native egencache in the
# receiver test. Here only the publication's path and checksum gate is exercised.
cache_fixture() {
  local recipe=$1 name=$2 md5
  md5=$(md5sum "$recipe")
  printf 'DEFINED_PHASES=-\n_md5_=%s\n' "${md5%% *}" > "$OUTPUT/metadata/md5-cache/app-misc/$name"
}
cache_fixture "$OUTPUT/$pkg/example-bin-1.1.ebuild" example-bin-1.1
printf 'DIST example-1.1.tar.gz 12 SHA256 bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n' >> "$OUTPUT/$pkg/Manifest"

reject() {
  if "$@" bash "$repo/publish.sh"; then
    echo "Unexpected successful publication" >&2
    exit 1
  fi
  test -z "$(git status --porcelain)"
  test ! -e "$GENTOO_TEST_PR_CALL"
}
reject env VERIFICATION_RESULT=failure
reject env VERIFIED_BASE=0000000000000000000000000000000000000000
reject env PUBLICATION_MODE=commit
advanced=$(git -c user.name=test -c user.email=test@example.invalid commit-tree \
  "$VERIFIED_BASE^{tree}" -p "$VERIFIED_BASE" -m 'Advance default branch after verification')
git push -q origin "$advanced:refs/heads/main"
reject env
test "$(git --git-dir="$test_dir/remote.git" rev-parse main)" = "$advanced"
git --git-dir="$test_dir/remote.git" update-ref refs/heads/main "$VERIFIED_BASE" "$advanced"
printf 'changed auxiliary\n' > "$OUTPUT/$pkg/files/local.patch"
reject env
cp "$pkg/files/local.patch" "$OUTPUT/$pkg/files/local.patch"
printf 'changed ebuild\n' > "$OUTPUT/$pkg/example-bin-1.0.ebuild"
reject env
cp "$pkg/example-bin-1.0.ebuild" "$OUTPUT/$pkg/example-bin-1.0.ebuild"
printf '<pkgmetadata/>\n' > "$OUTPUT/$pkg/metadata.xml"
reject env
cp "$policy/after.xml" "$OUTPUT/$pkg/metadata.xml"
newpkg=app-misc/new-tool
mkdir -p "$OUTPUT/$newpkg"
printf '<pkgmetadata><!-- maintainer-needed --></pkgmetadata>\n' > "$OUTPUT/$newpkg/metadata.xml"
reject env
printf 'new manifest\n' > "$OUTPUT/$newpkg/Manifest"
reject env
printf 'new ebuild\n' > "$OUTPUT/$newpkg/new-tool-1.0.ebuild"
reject env
cache_fixture "$OUTPUT/$newpkg/new-tool-1.0.ebuild" new-tool-1.0
cache_fixture "$OUTPUT/$newpkg/new-tool-1.0.ebuild" unrelated-1.0
reject env
rm "$OUTPUT/metadata/md5-cache/app-misc/unrelated-1.0"
printf 'DEFINED_PHASES=-\n_md5_=stale\n' > "$OUTPUT/metadata/md5-cache/app-misc/new-tool-1.0"
reject env
cache_fixture "$OUTPUT/$newpkg/new-tool-1.0.ebuild" new-tool-1.0
bash "$repo/publish.sh"
test "$(git --git-dir="$test_dir/remote.git" show "pull-packager/ebuild:metadata/md5-cache/app-misc/new-tool-1.0")" = "$(cat "$OUTPUT/metadata/md5-cache/app-misc/new-tool-1.0")"
test "$(git --git-dir="$test_dir/remote.git" show "pull-packager/ebuild:$newpkg/metadata.xml")" = '<pkgmetadata><!-- maintainer-needed --></pkgmetadata>'
test "$(git --git-dir="$test_dir/remote.git" rev-parse main)" = "$VERIFIED_BASE"
test "$(git --git-dir="$test_dir/remote.git" show "pull-packager/ebuild:$pkg/example-bin-1.1.ebuild")" = 'new ebuild'
test "$(git --git-dir="$test_dir/remote.git" show "pull-packager/ebuild:$pkg/files/local.patch")" = 'local patch'
test "$(git --git-dir="$test_dir/remote.git" show "pull-packager/ebuild:$pkg/metadata.xml")" = '<pkgmetadata><!-- approved --></pkgmetadata>'
test -s "$GENTOO_TEST_PR_CALL"
{ cat <<'SUMMARY'
# Package updates

| Package | Versions | Manifest | Metadata | Notes |
| --- | --- | --- | --- | --- |
| app-misc/example-bin | 1.0, +1.1 | Modified | Modified; metadata.xml updated (no tracked semantic changes) | — |
| app-misc/new-tool | +1.0 | Added; Manifest DIST record evidence invalid | Added | — |
SUMMARY
  printf '\n## Receiver lineage\n\n```text\nVerified overlay base: %s\nReceiver repository: https://github.com/example/overlay\nReceiver workflow: example/overlay/.github/workflows/pull.yml@%s\n```\n' "$VERIFIED_BASE" "$GITHUB_WORKFLOW_SHA"
} | diff -u - "$GENTOO_TEST_PR_CALL.body"
git --git-dir="$test_dir/remote.git" log -1 --format=%B pull-packager/ebuild | grep -Fx "Receiver workflow: example/overlay/.github/workflows/pull.yml@$GITHUB_WORKFLOW_SHA"
git --git-dir="$test_dir/remote.git" log -1 --format=%B pull-packager/ebuild | grep -Fx "Verified overlay base: $VERIFIED_BASE"


# An existing recipe whose cache alone is repaired should still resolve to
# the tracked package and display the retained version, not a cache filename.
git switch main
export OUTPUT="$test_dir/cache-only" PR_BRANCH=pull-packager/cache-repair
mkdir -p "$OUTPUT/$pkg" "$OUTPUT/metadata/md5-cache/app-misc"
cp -R "$pkg/." "$OUTPUT/$pkg/"
cache_fixture "$OUTPUT/$pkg/example-bin-1.0.ebuild" example-bin-1.0
GITHUB_WORKFLOW_REF=$'bad\nTOKEN=secret' bash "$repo/publish.sh"
{ cat <<'SUMMARY'
# Package updates

| Package | Versions | Manifest | Metadata | Notes |
| --- | --- | --- | --- | --- |
| app-misc/example-bin | 1.0 | — | — | md5-cache 1.0 added |
SUMMARY
  printf '\n## Receiver lineage\n\n```text\nVerified overlay base: %s\nReceiver repository: https://github.com/example/overlay\n```\n' "$VERIFIED_BASE"
} | diff -u - "$GENTOO_TEST_PR_CALL.body"
