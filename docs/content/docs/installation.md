---
title: Install the CLI
weight: 5
---

Download the archive for your operating system and architecture from [GitHub Releases](https://github.com/arran4/pull-packager/releases) and verify its SHA-256 checksum before extracting the executable.

## Homebrew (Linux and macOS)

~~~sh
brew install --cask arran4/tap/pull-packager
~~~

## Scoop (Windows)

~~~powershell
scoop bucket add scoop-bucket https://github.com/arran4/scoop-bucket
scoop install scoop-bucket/pull-packager
~~~

## Arch Linux

~~~sh
git clone https://github.com/arran4/arch-packages.git
cd arch-packages/packages/pull-packager
makepkg -si
~~~

Review the PKGBUILD before building and run makepkg as an unprivileged user. This is a recipe repository, not a pacman binary repository.

## Nix (Linux)

~~~sh
git clone https://github.com/arran4/nix-packages.git
cd nix-packages
nix profile install --impure --expr 'let pkgs = import (builtins.getFlake "github:NixOS/nixpkgs/nixos-unstable") {}; in pkgs.callPackage ./packages/pull-packager/default.nix {}'
~~~

This uses the Nix CLI with flakes and nix-command enabled. The repository contains expressions, not a binary cache.

## WinGet (Windows)

Install using the [local manifest instructions](https://github.com/arran4/winget-pkgs#readme). These manifests are installed locally; there is no hosted WinGet source here.

## Chocolatey (Windows)

Install [Chocolatey](https://docs.chocolatey.org/en-us/choco/setup/) and Git. In an elevated PowerShell terminal, clone the recipe collection, inspect the nuspec and installation scripts, then build and install the local package:

~~~powershell
git clone https://github.com/arran4/chocolatey-packages.git
cd chocolatey-packages\packages\pull-packager
choco pack
choco install pull-packager --source . --yes
pull-packager help
~~~

See the [Chocolatey repository](https://github.com/arran4/chocolatey-packages#readme) for upgrades and removal. This is a local recipe, not an online feed.

## Gentoo (Linux)

Stable releases include a generated binary ebuild you can install through your own Portage overlay.

For an existing local overlay, use the numbered release's `pull-packager-bin-VERSION.ebuild` under `app-misc/pull-packager-bin/`, review the ebuild and reconcile its Manifest against the published distfiles. For example, with GitHub CLI and a configured local overlay at `/var/db/repos/local`, for the verified v0.1.3 release:

~~~sh
mkdir -p "$HOME/pull-packager-ebuild"
gh release download v0.1.3 --repo arran4/pull-packager \
  --pattern 'pull-packager-bin-0.1.3.ebuild' \
  --dir "$HOME/pull-packager-ebuild"
# Review the downloaded ebuild before copying it into your overlay.
sudo install -D -m 0644 "$HOME/pull-packager-ebuild/pull-packager-bin-0.1.3.ebuild" \
  /var/db/repos/local/app-misc/pull-packager-bin/pull-packager-bin-0.1.3.ebuild
sudo ebuild /var/db/repos/local/app-misc/pull-packager-bin/pull-packager-bin-0.1.3.ebuild manifest
sudo emerge --ask app-misc/pull-packager-bin::local
~~~

Substitute the actual overlay path/name and release version; review any required unstable keyword acceptance under your normal Portage policy. See [Arran's overlay](https://github.com/arran4/arrans_overlay) for its setup instructions if you choose that overlay instead; check that it contains the version you want before installing.

## Flatpak (Linux)

Install [Flatpak](https://flatpak.org/setup/) for your distribution (signed OCI remotes require 1.17.1 or newer). Add the [signed Arran Flatpak repository](https://arran4.github.io/flatpak-repo/) and Flathub for shared runtimes:

```sh
flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
flatpak remote-add --user --if-not-exists arran4-flatpak https://arran4.github.io/flatpak-repo/arran4-flatpak.flatpakrepo
flatpak install --user arran4-flatpak io.github.arran4.PullPackager//master
flatpak run --user --branch=master io.github.arran4.PullPackager help
```

Update with `flatpak update --user`. The Flatpak is available for x86_64 Linux. For host automation, prefer the native package because the Flatpak sandbox restricts filesystem access. See the [repository instructions](https://github.com/arran4/flatpak-repo#readme) for troubleshooting.

## mise (Linux, macOS and Windows)

With [mise](https://mise.jdx.dev/) installed, use its native GitHub backend:

~~~sh
mise use -g github:arran4/pull-packager@latest
~~~

Or execute the latest release without changing your global tool configuration:

~~~sh
mise exec github:arran4/pull-packager@latest -- pull-packager help
~~~

The CLI requires GitHub CLI (`gh`) for GitHub release operations; install it and authenticate where your operations require access. The GitHub Actions integration already supplies its own job token.

## Build from source

Use Go 1.26 or later. You can install directly without running a code generator:

~~~sh
go install github.com/arran4/pull-packager/cmd/pull-packager@latest
~~~

To build from a checkout:

~~~sh
git clone https://github.com/arran4/pull-packager.git
cd pull-packager
go build -o pull-packager ./cmd/pull-packager
~~~

Prebuilt releases do not require Go or a code generator.
