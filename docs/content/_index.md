---
title: Pull Packager
---

# Release once. Distribute through multiple package managers.

Pull Packager is a GitHub Action and optional command-line tool that turns existing GitHub Release assets into package definitions. Independent distribution repositories pull the definitions when they are ready, without giving application repositories write access to their package repositories.

## Why use it?

- **Keep your existing build pipeline.** Works with GoReleaser, Fastforge or any build process that produces compatible GitHub Release assets.
- **Less packaging boilerplate.** Built-in templates, metadata inference and automatic binary target selection cover conventional archives; customise the exceptions.
- **No cross-repository write tokens for public sources.** Producers and receivers operate with their own repository credentials.
- **Reviewable updates.** Receivers choose trusted projects, their schedule and publication policy, including read-only staging for native tests or pull requests for review.
- **Get a repository started faster.** Generate a starter package repository with retrieval and verification workflows, and a searchable Pages catalogue for supported ecosystems.

## From release to distribution

1. Build and upload your application's assets to a draft GitHub Release.
2. Use Pull Packager to generate and attach package definitions and a completion index, then publish the release.
3. Package repositories retrieve their selected definitions, validate them and publish using their own policies.

Supported targets include Homebrew, Scoop, Arch Linux, Nix, WinGet and Chocolatey. Gentoo ebuild generation and Flatpak/AetherPak integration require explicit configuration and separate native publication. Pull Packager does not replace your build system, native installation tests, package signing or official store submission.

## Get started

[Try a read-only pull](docs/getting-started/) from Pull Packager's own public release, [package your application](docs/producer/) or [generate a starter package repository](docs/repository/).

See the [full documentation](docs/), [releases](https://github.com/arran4/pull-packager/releases) and [source](https://github.com/arran4/pull-packager). This is a pre-1.0 project; the default follows the latest stable release. Pin the Action and executable together when an exact version is required.
