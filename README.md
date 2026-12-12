# Pull Packager

[Documentation](https://arran4.github.io/pull-packager/) · [Releases](https://github.com/arran4/pull-packager/releases) · [Agent skill](skills/pull-packager/SKILL.md) · [Package reference](https://pkg.go.dev/github.com/arran4/pull-packager)

**Release once. Distribute through multiple package managers.**

Pull Packager turns existing GitHub Release assets into package definitions that independent distribution repositories can pull, review and publish. It is a GitHub Action and optional CLI that works with GoReleaser, Fastforge or your own build pipeline. Your application does not need write access to every package repository.

## Why Pull Packager?

- **Reuse what you already build.** Generate package-manager metadata from existing release archives rather than rebuilding your application for each distribution repository.
- **Start small.** For compatible binary archives, built-in templates, automatic target selection and inferred GitHub metadata reduce producer configuration to a small TXTAR file and an Action step. Override only what your application needs.
- **Keep credentials local.** Public producers and receivers can use their own repository's GitHub token; no shared cross-repository write token or central publishing service is required.
- **Put distribution maintainers in control.** Pull updates from trusted producers on your own schedule. Stage candidates for native tests, review changes in a PR, or choose another supported publication mode. Unchanged files do not trigger publication.
- **Bootstrap a new package repository.** The CLI can generate starter repositories with a README, source list, package layout and retrieval/verification workflows. Selected ecosystems also get a searchable GitHub Pages catalogue.

The producer publishes package definitions and a completion index alongside its binaries. Receivers select their ecosystem, check the indexed files against their SHA-256 checksums and stage them for review or publication. Checksums detect mismatched content; they do not replace trust in the producer or native validation.

### Supported packaging targets

| Ecosystem | What Pull Packager provides |
| --- | --- |
| Homebrew, Scoop | Binary formula/cask and bucket manifest templates |
| Arch Linux, Nix | Binary-based PKGBUILD and Nix expressions |
| WinGet, Chocolatey | Windows installer manifests and package recipe files |
| Gentoo | Explicit source or binary ebuild generation and staging; overlay publication is separate |
| Flatpak | Explicit bundle or manifest integration with AetherPak; native build, signing and publication are separate |

See [target support and configuration](https://arran4.github.io/pull-packager/docs/reference/) for details. These are package definitions, not automatic submissions to official stores or a guarantee of a ready-to-use native feed. Archive layouts, runtime dependencies and native installation must be validated.

**Try it without publishing anything:** the [read-only quick start](https://arran4.github.io/pull-packager/docs/getting-started/) pulls Pull Packager's own Homebrew cask into a staging directory. It requires no Go compiler or personal access token on a supported GitHub-hosted runner.

## Producer: release package definitions

Use Pull Packager in the application repository that already builds and releases binaries. You do not need to manage the receiving repositories or their credentials. See the [producer guide](https://arran4.github.io/pull-packager/docs/producer/) and [producer Action inputs](https://arran4.github.io/pull-packager/docs/reference/#producer-action-release).

Create `.pull-packaging.txtar` in an application repository. Its first section is a human-readable description; `config.json` overrides embedded defaults.

~~~text
Application packaging configuration.
-- config.json --
{
  "targets": {"cask-binary": {}, "scoop-binary": {}}
}
~~~

Omit targets for automatic binary target selection. Flatpak is always explicit opt-in; see below. The repository name, description, homepage and license are inferred from GitHub metadata where available. Override ambiguous assets and unknown licenses. Starter templates assume compatible binary archives; validate them before distribution.

After uploading binaries to a draft GitHub Release from a tag-triggered workflow:

~~~yaml
- uses: arran4/pull-packager@latest
  with:
    mode: release
    upload: 'true'
~~~

The Action follows the latest stable release by default. If reproducibility or a compatibility workaround requires an exact release, set both the Action ref and `version` to that release. For branch-triggered release workflows, pass the actual release tag via `tag` (for example, from the release step's output). Grant contents: write to the publishing job. Publish the draft after the completion index is attached.

## Consumer: retrieve and publish package definitions

Use Pull Packager in a package repository (receiver). It pulls from trusted producers and lets the maintainer choose how to verify and publish updates. See the [receiver guide](https://arran4.github.io/pull-packager/docs/receiver/) and [consumer Action inputs](https://arran4.github.io/pull-packager/docs/reference/#consumer-action-pull-and-publish).

~~~text
Trusted producer repositories.
-- sources.txt --
https://github.com/arran4/pull-packager
~~~

~~~yaml
- uses: arran4/pull-packager@latest
  with:
    mode: pull
    target: homebrew
    publish-mode: create-pr
~~~

The default opens a PR when package files change. Grant the publishing job `contents: write` and `pull-requests: write`, and allow Actions PR creation in repository settings. Alternatively, use `publish-mode: stage` with `contents: read` to retrieve without publishing, verify in a separate native job, then invoke `mode: publish` on the verified candidate. Other publication modes are `commit`, `create-tag` and `create-release`. No change means no publication.

Both roles use the same Action; the default prebuilt executable supports AMD64 and ARM64 Linux/macOS runners with GitHub CLI and standard shell tools. The CLI is also available for Windows. See the [shared Action reference](https://arran4.github.io/pull-packager/docs/reference/#action) for prerequisites and version selection.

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

Stage and review the package PR before the native AetherPak workflow publishes GHCR and GitHub Pages. Enable Pages with GitHub Actions as the source, configure repository signing secrets, before publishing. Retrieval is automatic and uses the latest stable release by default; explicit repository hydration versions remain supported. The hydrated workflow supports manual pull or publication and targets the receiver's GitHub Pages URL. The receiver refuses direct commit/tag/release publication for this target.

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

### Flatpak (Linux)

Install [Flatpak](https://flatpak.org/setup/) for your distribution (signed OCI remotes require 1.17.1 or newer). Add the [signed Arran Flatpak repository](https://arran4.github.io/flatpak-repo/) and Flathub for shared runtimes:

```sh
flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
flatpak remote-add --user --if-not-exists arran4-flatpak https://arran4.github.io/flatpak-repo/arran4-flatpak.flatpakrepo
flatpak install --user arran4-flatpak io.github.arran4.PullPackager//master
flatpak run --user --branch=master io.github.arran4.PullPackager help
```

Update with `flatpak update --user`. The Flatpak is available for x86_64 Linux. For host automation, prefer the native package because the Flatpak sandbox restricts filesystem access. See the [repository instructions](https://github.com/arran4/flatpak-repo#readme) for troubleshooting.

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

Use `pull-packager hydrate skill` to print the bundled agent skill, or `pull-packager skill install` to install it for the current project. See the [agent skill guide](https://arran4.github.io/pull-packager/docs/agent-skill/) for export directories, user scope, and agent selection.

## License

AGPL-3.0-only. Early 0.x releases may change interfaces; consult the documentation; pin a release if you need to reproduce an earlier run or work around an incompatibility.
