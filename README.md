# Pull Packager

[Documentation](https://arran4.github.io/pull-packager/) · [Releases](https://github.com/arran4/pull-packager/releases) · [Package reference](https://pkg.go.dev/github.com/arran4/pull-packager)

Distribute package definitions through GitHub Releases without giving application repositories write access to distribution repositories. Pull Packager is a GitHub Action and optional CLI. It consumes existing release assets, including those created by GoReleaser or Fastforge, without requiring either build tool.

## Produce

Create `.pull-packaging.txtar` in an application repository. Its first section is a human-readable description; `config.json` overrides embedded defaults.

~~~text
Application packaging configuration.
-- config.json --
{
  "targets": {"cask-binary": {}, "scoop-binary": {}}
}
~~~

Omit targets for automatic binary target selection. Flatpak is always explicit opt-in; see below. The repository name, description, homepage and license are inferred from GitHub metadata where available. Override ambiguous assets and unknown licenses. Starter templates assume compatible binary archives; validate them before distribution.

After uploading binaries to a draft GitHub Release:

~~~yaml
- uses: arran4/pull-packager@main
  with:
    mode: release
    upload: 'true'
~~~

Pin a tested release of the Action for production. Grant contents: write to the publishing job. Publish the draft after the completion index is attached.

## Receive

~~~text
Trusted producer repositories.
-- sources.txt --
arran4/pull-packager
~~~

~~~yaml
- uses: arran4/pull-packager@main
  with:
    mode: pull
    target: homebrew
    publish-mode: create-pr
~~~

The default opens a PR when package files change. Give the publishing job contents: write and pull-requests: write and enable Actions PR creation in repository settings. Use publish-mode: stage for read-only retrieval and separate native validation. Other choices are commit, create-tag and create-release. No change means no publication. See the documentation for permissions and separating validation from publishing.

## Flatpak with AetherPak

Flatpak is opt-in even for Flutter applications. The app ID, runtime, permissions and architecture must be deliberate. For existing public GitHub release bundles:

~~~text
-- config.json --
{
  "targets": {
    "flatpak": {
      "id": "io.github.example.App",
      "branch": "stable",
      "assets": ["app_x86_64.flatpak", "app_aarch64.flatpak"]
    }
  }
}
~~~

The release index references small JSON records containing the original bundle URLs and SHA-256 checksums. For binary archives instead, add the TXTAR member `flatpak-binary/manifest.json.tmpl` (use the normal Go template data, including asset URLs and checksums). If assets are omitted, conventional Linux tar.gz assets are selected; unknown or duplicate architectures fail. For archives that omit an architecture in the filename, use explicit unique per-architecture globs, for example `"flatpak-assets": {"x86_64": "flutter_google_datastore-*-linux.zip"}`. This is an explicit architecture declaration, not an inference; native build and install tests must verify it. This is mutually exclusive with `asset` and `assets`. Use `.Version` and `.ReleaseDate` in AppStream release metadata; `.ReleaseDate` is the upstream published (or draft creation) UTC date. The rendered manifest must declare app-id, runtime, runtime-version, SDK and modules. AetherPak performs the native build or downloads the bundles itself.

Use the Flatpak receiver template with `pull-packager hydrate package --target flatpak-receiver`. In the receiver, keep `aetherpak.yaml` in JSON syntax (valid YAML) so Pull Packager can preserve unowned applications and branding without a YAML dependency. `flatpak/apps/<id>.json` records the trusted producer ownership; `manifests/<id>.json` holds a rendered manifest. Never commit bundles. Existing manually configured application IDs are not adopted automatically. Existing legacy bundle indices must be replaced with a new producer release before use.

Stage and review the package PR before the native AetherPak workflow publishes GHCR and GitHub Pages. Enable Pages with GitHub Actions as the source, configure repository signing secrets, and set `PULL_PACKAGER_ENABLED=true`, `PULL_PACKAGER_VERSION` to a compatible release and `AETHERPAK_ENABLED=true` after testing. The hydrated workflow supports manual pull or publication and targets the receiver's GitHub Pages URL. The receiver refuses direct commit/tag/release publication for this target.

## Install the CLI

Download the archive for your operating system and architecture from [GitHub Releases](https://github.com/arran4/pull-packager/releases) and verify its SHA-256 checksum before extracting the executable.

### Homebrew (Linux and macOS)

~~~sh
brew install --cask arran4/tap/pull-packager
~~~

### Scoop (Windows)

~~~powershell
scoop bucket add scoop-bucket https://github.com/arran4/scoop-bucket
scoop install scoop-bucket/pull-packager
~~~

### Arch Linux

~~~sh
git clone https://github.com/arran4/arch-packages.git
cd arch-packages/packages/pull-packager
makepkg -si
~~~

Review the PKGBUILD before building and run makepkg as an unprivileged user. This is a recipe repository, not a pacman binary repository.

### Nix (Linux)

~~~sh
git clone https://github.com/arran4/nix-packages.git
cd nix-packages
nix profile install --impure --expr 'let pkgs = import (builtins.getFlake "github:NixOS/nixpkgs/nixos-unstable") {}; in pkgs.callPackage ./packages/pull-packager/default.nix {}'
~~~

This uses the Nix CLI with flakes and nix-command enabled. The repository contains expressions, not a binary cache.

### WinGet (Windows)

Install using the [local manifest instructions](https://github.com/arran4/winget-pkgs#readme). Native installation has been verified, but an online WinGet source is not yet configured.

### Build from source

Use Go 1.26 or later. The generated Go Subcommand CLI is tracked, so you can install directly: 

~~~sh
go install github.com/arran4/pull-packager/cmd/pull-packager@latest
~~~

To build from a checkout:

~~~sh
git clone https://github.com/arran4/pull-packager.git
cd pull-packager
go build -o pull-packager ./cmd/pull-packager
~~~

Run `go generate ./...` when changing command definitions. CI checks that regeneration leaves the committed CLI unchanged. Prebuilt releases do not require Go or the generator.

Use `pull-packager hydrate config --kind producer` or `--kind receiver` to print example TXTAR configurations. Templates are also [available directly](https://github.com/arran4/pull-packager/tree/main/defaults).

## License

AGPL-3.0-only. Early 0.x releases may change interfaces; consult the documentation and pin the release you test.
