#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
set -euo pipefail
script=$(realpath defaults/repository/arch-repository.sh)
dir=$(mktemp -d)
trap 'rm -rf -- "$dir"' EXIT
cd "$dir"
git init -q
git config user.name test
git config user.email test@example.invalid
mkdir -p packages/{changed,unchanged,deleted} scripts
for recipe in packages/*; do printf '%s\n' fixture > "$recipe/PKGBUILD"; done
touch README scripts/arch-repository.sh
git add .
git commit -qm base
base=$(git rev-parse HEAD)
echo update >> README
git commit -qam docs
bash "$script" select docs-only false "$base" | grep -F 'No Arch recipes to build'
[[ -z "$(find docs-only -mindepth 1 -print)" ]]
echo update >> packages/changed/PKGBUILD
git rm -q packages/deleted/PKGBUILD
git commit -qam recipes
bash "$script" select changed-only false "$base" | grep -F '1 build(s), 1 deletion(s)'
[[ "$(find changed-only -mindepth 1 -maxdepth 1 -printf '%f\n')" == changed ]]
echo update >> scripts/arch-repository.sh
git commit -qam verifier
bash "$script" select verifier-changed false "$base" | grep -F '2 build(s), 1 deletion(s)'
if bash "$script" select invalid-base false not-a-commit; then exit 1; fi
mkdir -p candidate/packages/unchanged
cp packages/unchanged/PKGBUILD candidate/packages/unchanged/
if bash "$script" select stale-candidate true ''; then exit 1; fi
echo update >> candidate/packages/unchanged/PKGBUILD
bash "$script" select new-candidate true '' | grep -F '1 build(s), 0 deletion(s)'
mkdir -p candidate/packages/malformed
if bash "$script" select malformed-candidate true ''; then exit 1; fi
bash "$script" build docs-only no-op-build | grep -F 'skipping build and runtime install'
# Exercise host orchestration without Docker or executing fixture PKGBUILDs.
mkdir -p fake-bin build-input/{alpha,beta}
touch build-input/{alpha,beta}/PKGBUILD
export MOCK_ARCH_TRACE="$PWD/trace"
cat > fake-bin/docker <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
[[ "$1 $2 $3" == "run --rm -v" ]]
if [[ "$4" == *:/recipe:ro ]]; then
    [[ "$5" == -v && "$6" == *:/out && "$7" == archlinux:base-devel ]]
    [[ "${12}" == *'makepkg --packagelist'* && "${12}" == *'Stale package archives'* ]]
    dir=${6%:/out}
    name=${dir##*/}
    touch "$dir/$name-1-1-any.pkg.tar.zst" "$dir/$name-split-1-1-any.pkg.tar.zst"
    printf 'build %s\n' "$name" >> "$MOCK_ARCH_TRACE"
else
    [[ "$4" == *:/input:ro && "$5" == archlinux:base ]]
    [[ "${10}" == *'pacman -U --noconfirm "${packages[@]}"'* && "${10}" == *'pacman -Qk'* ]]
    dir=${4%:/input:ro}
    name=${dir##*/}
    [[ -f "$dir/$name-1-1-any.pkg.tar.zst" && -f "$dir/$name-split-1-1-any.pkg.tar.zst" ]]
    printf 'install %s\n' "$name" >> "$MOCK_ARCH_TRACE"
fi
MOCK
chmod +x fake-bin/docker
PATH="$PWD/fake-bin:$PATH" bash "$script" build build-input built
diff -u <(printf 'build alpha\ninstall alpha\nbuild beta\ninstall beta\n') trace
[[ "$(find built -name '*.pkg.tar.zst' | wc -l)" == 4 ]]
