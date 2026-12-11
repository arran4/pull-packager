---
title: Configuration and reference
weight: 40
---

The default configuration version is 1. The producer JSON overrides embedded defaults. The TXTAR preamble is human-readable documentation. Files named target.tmpl override the starter template for that target. See the [embedded examples](https://github.com/arran4/pull-packager/tree/v0.0.1/defaults).

Producer keys: name, description, homepage, license, targets. Target keys: id, asset (one exact name), assets (selected names), type, binary, filename, category. The version comes from the release tag. Binary cask and Scoop support multiple architectures; other templates currently require an unambiguous selected artifact.

Action inputs in v0.0.1: mode (release or pull), config, tag, target, output, upload, version, build-from-source, cache. Binary installation is the default; source compilation is opt-in and uses the Action ref.

Hydrate example files with:

~~~sh
pull-packager hydrate config --kind producer
pull-packager hydrate config --kind receiver
pull-packager hydrate config --kind defaults
pull-packager hydrate package --target cask-binary
~~~

The same files can be downloaded from GitHub. See the [Go package reference](https://pkg.go.dev/github.com/arran4/pull-packager) for exported Go symbols.

| Target | Status in v0.0.1 |
| --- | --- |
| Homebrew binary cask / Scoop | Released self-package examples |
| Formula / Arch / Nix / WinGet | Starter templates, native verification pending |
| Flatpak | Existing bundle transport only |
| Chocolatey / Gentoo | Not yet implemented |
