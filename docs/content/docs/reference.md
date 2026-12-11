---
title: Configuration and reference
weight: 40
---

The default configuration version is 1. The producer JSON overrides embedded defaults. The TXTAR preamble is human-readable documentation.

## Producer configuration

| Key | Meaning |
| --- | --- |
| name, description, homepage, license | Metadata; inferred from GitHub when omitted. An explicit license takes precedence; otherwise query the source forge at the release tag, then inspect a recognizable license file. Unknown licenses are not guessed. |
| targets | Map of target variants; omit for automatic compatible binary targets |
| version | Configuration schema version (1), not application version |

Target metadata fields name, description, homepage and license override the corresponding global values only when supplied. An omitted or empty field inherits the global value. The executable name remains independent (binary). Target keys: id, asset (one exact release asset name), assets (selected names), type, binary (executable name), filename, category. The application version comes from the release tag.

Target names can use an explicit build-kind suffix: cask-binary, scoop-binary, arch-binary, nix-binary, winget-binary or homebrew-binary. An unsuffixed key defaults to binary; type may also be specified explicitly. Do not configure two aliases for the same variant. Source packaging is not supported yet; explicit source selections fail rather than silently generating binary metadata. Flatpak requires a native bundle. Package names follow each ecosystem's rules, not the variant key.

Override a starter with the matching target-binary.tmpl member in TXTAR. Older target.tmpl overrides are accepted for binary targets. The specific template takes precedence. Virtual TXTAR paths such as cask-binary/NAME.rb.tmpl and winget-binary/installer.yaml.tmpl take precedence over legacy flat names. WinGet supports winget-binary/version.yaml.tmpl, winget-binary/installer.yaml.tmpl and winget-binary/locale.en-US.yaml.tmpl. See the [embedded templates](https://github.com/arran4/pull-packager/tree/main/defaults).

## Action

| Input | Purpose |
| --- | --- |
| mode | release, pull, publish |
| config | TXTAR file path |
| tag | Existing producer release tag |
| targets | Optional comma-separated producer target variants |
| target | Receiver ecosystem |
| output | New staging directory, or existing candidate for publish |
| upload | Attach producer assets (default false) |
| version | Executable release tag or latest |
| build-from-source | Compile Action revision instead |
| cache | Cache Go build and modules in source mode |
| publish-mode | create-pr (default), stage, commit, create-tag, create-release |

## Hydration

~~~sh
pull-packager hydrate config --kind producer
pull-packager hydrate config --kind receiver
pull-packager hydrate config --kind defaults
pull-packager hydrate package --target cask-binary
~~~

## Target support

| Target | Package kind |
| --- | --- |
| Homebrew cask, Scoop | Binary archives; tested self-package |
| Homebrew formula, Arch, Nix, WinGet | Binary starter templates; native validation required |
| Flatpak | Existing native bundle transport |
| Chocolatey, Gentoo source/binary | Not supported yet |

For exported Go symbols see [pkg.go.dev](https://pkg.go.dev/github.com/arran4/pull-packager).
