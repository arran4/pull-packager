# Pull Packager

[Documentation](https://arran4.github.io/pull-packager/) · [Releases](https://github.com/arran4/pull-packager/releases)

**Early development: initial release not yet compiled or integration-tested.** CI is gated while private; no production publishing verified. Standalone Action for existing GitHub Releases; no GoReleaser or Fastforge dependency. AGPL-3.0-only. Starter templates are intentionally small and must be reviewed/replaced per application.

## Producer

Omit targets to automatically generate compatible binary package definitions (cask, Scoop, Arch, Nix, WinGet, existing Flatpak bundle). An explicit targets map or Action `targets: cask,scoop` selects targets instead. Binary is the default type; Formula is opt-in to avoid duplicating the same Homebrew name. Missing metadata is read from GitHub, including a recognized SPDX license; unknown licenses are never guessed. Templates assume compatible prebuilt archives and are starter recipes requiring verification. Chocolatey and Gentoo are not generated automatically yet.

Create .pull-packaging.txtar (description optional). Select actual release assets explicitly if automatic selection is ambiguous:

```text
Example application packaging.
-- config.json --
{
  "name": "example",
  "description": "Example CLI",
  "license": "MIT",
  "targets": {
    "scoop": {"asset": "example-windows-amd64.zip"},
    "homebrew": {"asset": "example-darwin-arm64.tar.gz"}
  }
}
-- scoop.tmpl --
{
  "version": {{ json .Version }},
  "url": {{ json .Asset.URL }},
  "hash": {{ json .Asset.SHA256 }},
  "bin": "example.exe"
}
```

Available starter targets: homebrew (formula), cask, scoop, arch, nix, winget (singleton portable starter). flatpak accepts an existing native .flatpak asset. Chocolatey, multi-file templates, ebuild/binary Gentoo reconciliation, richer automatic asset selection and extension transforms are tracked follow-ups. Do not treat generic defaults as complete valid packages. Explicit asset names are optional when exactly one platform-specific candidate matches. Binary casks (type: binary) accept multiple Linux/macOS archives and generate platform-specific URL/checksum blocks. Package IDs (WinGet needs Publisher.Package), filenames and custom templates can be specified; .Asset is the selected hashed asset, .Assets contains the selected hashed assets. No functional template library, shell hooks or arbitrary environment access. Version is release tag without leading v. Use `target.tmpl` for overrides. Ordinary GitHub assets retain their own filenames; only the transport index is named pull-packager-index.json.

After uploading application assets into an existing draft, run:
```yaml
- uses: arran4/pull-packager@main
  with:
    mode: release
    upload: 'true'
```
Requires contents: write. The default upload=false stages a candidate only. Publish the draft after the index is uploaded last. Existing assets are not overwritten; partial upload recovery and repeated release support are pending. No cross-repo credentials. Use public releases for receivers.

## Receiver

```text
Trusted producers.
-- sources.txt --
arran4/gocdm
arran4/flutter_google_datastore
```
```yaml
- uses: arran4/pull-packager@main
  with:
    mode: pull
    target: scoop
```
The target belongs in the Action, not sources.txt. Pull stages files into a new candidate/ directory; review before commit, import or publish. It reads latest stable release, skips missing index, checks index identity and SHA256, rejects path traversal and collisions. It does not execute package recipes or alter the destination Git repository. Homebrew includes casks. Flatpak bundles are streamed to disk for separate signed OSTree import. No automatic deletion or PRs yet.

## Hydration and defaults

The embedded defaults/config.json supplies schema version 1 and an empty targets map. User config.json is overlaid on it; unsupported versions fail. Embedded starter files are directly downloadable from defaults/ in the repository.

```sh
pull-packager hydrate config --kind defaults # show default JSON
pull-packager hydrate config --kind producer > .pull-packaging.txtar
pull-packager hydrate config --kind receiver > .pull-packaging.txtar
pull-packager hydrate package --target cask-binary > cask.tmpl
```

Choose one configuration example; these shell redirections overwrite the output file. The template output is intended for inclusion as a target override in TXTAR. The configuration for this repository itself demonstrates a multi-platform binary cask and Scoop manifest.

## Homebrew pilot

After the first stable public release, the tap can list `arran4/pull-packager` in `sources.txt` and use the manual [Homebrew pilot workflow](examples/homebrew-pull.yml). The receiver examples run daily at 19:00 UTC (05:00 AEST / 06:00 AEDT) after activation via the destination repository Actions variable `PULL_PACKAGER_ENABLED=true`. Manual dispatch is available after the first release. They stage only; review the resulting Casks/pull-packager.rb, test it on Linux and macOS, and commit to the tap separately with owner approval. Existing casks and publishing workflows remain untouched. Scoop uses the existing arran4/scoop-bucket; its first manifest is bucket/pull-packager.json. Binary Scoop supports Windows AMD64 and ARM64 via architecture-specific URLs and hashes.

## Development

Go 1.26; gh CLI installed and authenticated using GH_TOKEN. `go generate ./...` invokes pinned go-subcommand v0.0.36. `go build ./cmd/pull-packager`, `go test ./...`. Generated CLI and binary not committed in this bootstrap; verify generation and commit policy with coding agent. The Action downloads a released executable for Linux/macOS x64/arm64, verifies checksums.txt, and supports version: latest or an explicit tag. It does not compile on consumer runners by default. Set `build-from-source: 'true'` to compile the checked-out Action ref instead; `cache: 'true'` (default) caches Go modules/build outputs. The `version` input selects the binary release only. Windows executable archives are produced, but the composite Action currently requires a Unix runner. The standard upstream TXTAR reader is sufficient; no fork or replace needed unless benefits become concrete.

The single CI/CD workflow follows the canonical blog baseline with push/PR/monthly/manual routing, verification before publication, and GoReleaser as the sole release creator. All jobs are gated off while private. After public activation use manual build, then dispatch `release-patch`, `release-minor` or `release-major`; the version is calculated using git-tag-inc unless release_version_override is supplied. The first release was v0.0.1. This validates main, creates the immutable tag and publishes in the same run. Alternatively push an existing valid tag or use `publish-tag` to recover a previously created tag. GoReleaser creates a draft; the released executable attaches its own binary cask, Scoop manifest and index before final publication. Robust partial-release recovery remains a follow-up. GoReleaser Action v7 is a release-only dependency. Do not modify gocdm, flutter_google_datastore, existing Gentoo overlay, Homebrew tap without separate permission. Native package validation and official distribution registration are separate issues. Debian/RPM source and binary repository tooling deferred; no universal source builds.
