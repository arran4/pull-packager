#!/usr/bin/env bash
# Verify the exact release assets before making the draft visible.
set -euo pipefail
dir=$(realpath "${1:?release asset directory}")
tag=${2:?numbered stable release tag}
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]
version=${tag#v}
index="$dir/pull-packager-index.json"
# Check the index identity, uniqueness, and every referenced asset's actual bytes.
jq -e --arg tag "$tag" --arg repo arran4/pull-packager '
  .version == 1 and .tag == $tag and .repository == $repo and
  (.files | length > 0) and
  (.files | map(.asset) | length == (unique | length)) and
  (.files | all(.asset | test("^[A-Za-z0-9][A-Za-z0-9_.+-]*$"))) and
  (.files | all(.sha256 | test("^[a-f0-9]{64}$")))
' "$index" >/dev/null
while IFS=$'\t' read -r hash asset; do
  (cd "$dir"; printf '%s  %s\n' "$hash" "$asset" | sha256sum --check --strict)
done < <(jq -r '.files[] | [.sha256, .asset] | @tsv' "$index")
ebuild="pull-packager-bin-$version.ebuild"
jq -e --arg asset "$ebuild" --arg path "app-misc/pull-packager-bin/$ebuild" '
  [.files[] | select(.target == "ebuild" and .asset == $asset and .path == $path)] | length == 1
' "$index" >/dev/null
bash -n "$dir/$ebuild"
grep -Eq '^RDEPEND=.*dev-util/github-cli' "$dir/$ebuild"
for arch in amd64 arm64; do
  archive="pull-packager_${version}_linux_${arch}.tar.gz"
  grep -F "$arch? ( https://github.com/arran4/pull-packager/releases/download/$tag/$archive -> " "$dir/$ebuild"
  for asset in "$archive" "pull-packager_${version}_linux_${arch}.deb" "pull-packager_${version}_linux_${arch}.rpm" "pull-packager_${version}_linux_${arch}.apk" "pull-packager_${version}_linux_${arch}.pkg.tar.zst"; do
    (cd "$dir"; awk -v name="$asset" '$2 == name {print}' checksums.txt | sha256sum --check --strict)
  done
done
# Native installation is AMD64; ARM64 assets are checked above and on the PR snapshot matrix.
bash tests/native-packages.sh "$dir" amd64
bash tests/gentoo-portage.sh "$version" "$dir"
