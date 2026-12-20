# Pull Packager

[Documentation](https://arran4.github.io/pull-packager/) · [Releases](https://github.com/arran4/pull-packager/releases) · [Agent skill](skills/pull-packager/SKILL.md) · [Go package reference](https://pkg.go.dev/github.com/arran4/pull-packager)

**Release once. Distribute through multiple package managers.**

Pull Packager is a GitHub Action and optional CLI that turns existing GitHub Release assets into package definitions that independent package repositories can retrieve, verify, review and publish.

Keep your existing build pipeline, whether you use GoReleaser, Fastforge or your own build scripts. Your application does not need to rebuild for each package manager or hold write credentials for every destination repository.

## Why Pull Packager?

- **Reuse your existing releases.** Generate package definitions from the binaries and archives you already produce.
- **Reduce packaging boilerplate.** Built-in templates, automatic target selection and inferred project metadata cover conventional releases. Override metadata, assets, dependencies or templates only when necessary.
- **Keep credentials local.** Public producers and consumers use their own repository's GitHub token; no central publishing service or shared cross-repository write token is required.
- **Distribute independently.** Multiple package repositories can consume the same release, each on its own schedule.
- **Keep maintainers in control.** Review updates through pull requests, independently test them or automate publication. Unchanged files do not trigger publication.
- **Bootstrap package repositories.** Optionally generate starter configurations, package layouts and verification workflows, with searchable GitHub Pages catalogues for selected ecosystems.

## How it works

~~~text
Application repository (producer)
  Build → upload binaries → generate package definitions → publish release
                                      |
                            Release assets + index
                                      |
                  +-------------------+-------------------+
                  |                   |                   |
              Homebrew              Scoop                Nix ...
                  |                   |                   |
          Retrieve → verify → optionally test → review/publish
                      Package repositories (consumers)
~~~

The producer attaches package definitions and a completion index to its existing release. Consumers select their ecosystem, retrieve the relevant definitions and verify the indexed SHA-256 checksums. They choose which producers to trust; the producer does not need to know the receiving repositories. The index is uploaded last, before the draft is published.

Checksums detect mismatched content; they do not replace trust in the producer, signing or native installation testing.

| Package manager | Packaging support |
| --- | --- |
| Homebrew | Binary formulae and casks |
| Scoop | Windows bucket manifests |
| Arch Linux | Binary-based PKGBUILDs |
| Nix | Binary-based Nix expressions |
| WinGet | Windows manifests |
| Chocolatey | Windows package recipes |
| Gentoo | Explicit source and binary ebuild generation and staging |
| Flatpak | Explicit bundle and manifest integration with AetherPak |
| Debian / RPM source | Experimental opt-in Go packaging starters (TXTAR; not native source packages) |

These are package definitions, not automatic submissions to official stores or a guarantee of a native feed. Gentoo and Flatpak require explicit configuration and separate native publication infrastructure. See the [target reference](https://arran4.github.io/pull-packager/docs/reference/).

## Getting started

Choose the role of your repository:

- **Producer:** use your existing application/source repository that builds and releases artifacts. Follow the producer setup below.
- **Consumer (receiver):** use an existing package repository, such as a Homebrew tap or Scoop bucket, or create a new one. You can configure it manually or [generate a starter repository](https://arran4.github.io/pull-packager/docs/repository/) with the optional CLI. Follow the consumer setup below. You can try read-only retrieval from Pull Packager's own releases without first setting up a producer.

You can operate both roles, or only one. Neither requires installing the CLI to run the Action.

Both roles use `.pull-packaging.txtar`, a plain-text archive. The preamble is a human-readable description; each `-- filename --` marker starts a named configuration file or optional template. JSON settings override the embedded defaults.

## Producer: package your application

### 1. Configure your application

Create `.pull-packaging.txtar` in the application repository:

~~~text
My application's package configuration.
-- config.json --
{
  "targets": {
    "cask-binary": {},
    "scoop-binary": {}
  }
}
~~~

This generates a Homebrew cask and Scoop manifest. Omit `targets` to discover compatible binary targets automatically. Project name, description, homepage and licence can be inferred from repository metadata; explicit settings override them. Conventional GoReleaser metadata can also provide executable and archive defaults. Unknown licences and ambiguous assets need explicit configuration.

The example assumes compatible release archives named for their OS and architecture, such as:

~~~text
my-app_1.0.0_linux_amd64.tar.gz
my-app_1.0.0_darwin_arm64.tar.gz
my-app_1.0.0_windows_amd64.zip
~~~

For these simple templates, place the named application executable at the archive root (with `.exe` on Windows). Validate the resulting definitions before distribution.

### 2. Add the Action to your release workflow

After checking out the application and uploading its binaries to a draft GitHub Release, add this step to the existing publishing job:

~~~yaml
- uses: arran4/pull-packager@latest
  with:
    mode: release
    upload: 'true'
~~~

The publishing job needs:

~~~yaml
permissions:
  contents: write
~~~

A tag-triggered workflow uses the current tag automatically. For branch-triggered releases, pass the actual release tag with `tag` (for example, the build/release step's output). Publish the draft only after package generation and index upload succeed. Consumers then retrieve its package definitions.

### Optional experimental Debian and RPM source starters

Add these members to your existing producer TXTAR to generate reviewable Go source packaging definitions alongside the normal binary targets:

~~~text
-- debian-source-config.json --
{}
-- rpm-source-config.json --
{}
~~~

These are deliberately not auto-selected. The release contains separate `NAME-debian-source-starter.txtar` and `NAME-rpm-source-starter.txtar` assets, with checksums in the existing index. They are **not** `.dsc` or `.src.rpm` files and have no receiver or external publication support. Review the [source packaging guide](https://arran4.github.io/pull-packager/docs/producer/#experimental-debian-and-rpm-source-starters) before use.

### Producer settings

| Input | Default | Purpose |
| --- | --- | --- |
| `mode` | Required | Set to `release`. |
| `upload` | `false` | Set to `'true'` to attach generated files to the draft. |
| `config` | `.pull-packaging.txtar` | Producer configuration path. |
| `tag` | Current ref when omitted | Application release tag. |
| `targets` | Config or automatic selection | Override with comma-separated targets, e.g. `cask-binary,scoop-binary`. |

See the [producer guide](https://arran4.github.io/pull-packager/docs/producer/), [producer inputs](https://arran4.github.io/pull-packager/docs/reference/#producer-action-release) and [how-tos](https://arran4.github.io/pull-packager/docs/how-tos/) for GoReleaser integration, native dependencies, nonstandard archives and custom templates.

## Consumer: maintain a package repository

### 1. Choose a repository and list your producers

Use an existing package repository or [hydrate a new one](#optional-create-a-package-repository). Create or update `.pull-packaging.txtar` in that repository:

~~~text
Applications distributed by this repository.
-- sources.txt --
https://github.com/arran4/pull-packager
~~~

Add trusted producer URLs on separate lines. Each producer must publish compatible indexed definitions. The example uses Pull Packager itself as a real producer.

### 2. Try a read-only pull

Save this as `.github/workflows/try-pull-packager.yml`:

~~~yaml
name: Try Pull Packager
on: workflow_dispatch
permissions:
  contents: read
jobs:
  pull:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: arran4/pull-packager@latest
        with:
          mode: pull
          target: homebrew
          publish-mode: stage
      - run: cat candidate/Casks/pull-packager.rb
      - run: ruby -c candidate/Casks/pull-packager.rb
~~~

Run it from the repository's Actions tab. It stages and prints the cask, and checks Ruby syntax. It does not install packages, change tracked files, create PRs or publish anything. For other targets or producer lists, adapt the target and inspection step.

### 3. Automate reviewed updates

Once you are ready, add a separate workflow (or replace the read-only trial):

~~~yaml
name: Update packages
on:
  workflow_dispatch:
  schedule:
    - cron: '0 19 * * *'
permissions:
  contents: write
  pull-requests: write
concurrency:
  group: package-updates
  cancel-in-progress: false
jobs:
  pull:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: arran4/pull-packager@latest
        with:
          mode: pull
          target: homebrew
          publish-mode: create-pr
~~~

Run from the default branch. The workflow checks daily at 19:00 UTC, creates or updates a review PR when files change, and leaves merging to the maintainer. Enable **Allow GitHub Actions to create and approve pull requests** in repository Actions settings if permitted by your organisation. Review and natively test packages according to your repository's policy.

### Consumer settings

| Input | Default | Purpose |
| --- | --- | --- |
| `mode` | Required | `pull` retrieves; `publish` publishes a previously staged candidate. |
| `target` | Empty | Set the receiver ecosystem, e.g. `homebrew`, `scoop`, `arch` or `nix`. |
| `publish-mode` | `create-pr` | How to handle changes. |
| `config` | `.pull-packaging.txtar` | Source list/configuration path. |
| `output` | `candidate` | Staging directory. |
| `pr-branch` | `pull-packager/<target>` | Override the review branch. |

| Publication mode | Behaviour |
| --- | --- |
| `stage` | Retrieve and verify files without publishing. |
| `create-pr` | Create or update a review PR. |
| `commit` | Commit changes directly. |
| `create-tag` | Commit and create an update tag. |
| `create-release` | Commit and create an update release. |

Not every ecosystem supports every mode. For independent native verification, retrieve with `stage`, test in separate read-only jobs and invoke `mode: publish` on the verified candidate in a trusted publishing job. Do not execute untrusted recipes with write credentials. See the [consumer guide](https://arran4.github.io/pull-packager/docs/receiver/), [consumer inputs](https://arran4.github.io/pull-packager/docs/reference/#consumer-action-pull-and-publish) and [verification how-to](https://arran4.github.io/pull-packager/docs/how-tos/).

### Optional: create a package repository

Rather than setting up a new tap, bucket or recipe repository manually, install the CLI and generate a starter:

~~~sh
pull-packager hydrate repository \
  --target homebrew \
  --repository owner/homebrew-tap \
  --sources owner/application \
  --output new-tap
~~~

Use a new output directory and your actual repository and producer names. The generated repository includes its README, configuration, package layout and retrieval/native verification workflows. Review and commit the files to your new GitHub repository; hydration does not create the remote. Publication defaults to staging. See the [repository creation guide](https://arran4.github.io/pull-packager/docs/repository/) for targets and publication options.

You can also print starter configurations or templates for existing repositories:

~~~sh
pull-packager hydrate config --kind producer
pull-packager hydrate config --kind receiver
pull-packager hydrate package --target cask-binary
~~~

## Common Action settings

The default binary installer supports AMD64 and ARM64 Linux/macOS runners; Windows CLI binaries are available separately. It downloads a release executable and verifies its checksum, without requiring Go. Self-hosted runners need Bash, Git, GitHub CLI (`gh`), `shasum`, `tar` and standard shell tools.

| Input | Default | Purpose |
| --- | --- | --- |
| `version` | Empty | Optional executable override; otherwise numbered Action ref or latest stable release. |
| `build-from-source` | `false` | Compile the Action revision instead. |
| `cache` | `true` | Cache Go modules/builds in source mode. |
| `output` | `candidate` | Staging directory. |

| Operation | Minimum GitHub token permissions |
| --- | --- |
| Generate without upload; pull with stage | `contents: read` |
| Upload producer package files | `contents: write` |
| Create review PR | `contents: write`, `pull-requests: write` |
| Commit, tag or release updates | `contents: write` |

No additional secrets are required for ordinary public-repository usage. Branch protection and repository policies still apply. The Action writes files or performs the requested publication; it declares no named Action outputs.

Use `@latest` for ordinary integrations without a version input. A numbered Action release with the ref-aware installer pins its executable automatically. Older Action releases (through v0.1.13) require an explicit executable version for exact reproduction, for example:

~~~yaml
- uses: arran4/pull-packager@v0.1.3
  with:
    version: v0.1.3
    mode: pull
    target: homebrew
    publish-mode: stage
~~~

Pinning only the Action ref does not pin the executable. Use an asset-bearing stable release. See the [full Action reference](https://arran4.github.io/pull-packager/docs/reference/#action).

## Install the optional CLI

The CLI is useful for local automation, testing and hydration; it is not needed to use the Action. Download a checksum-verified archive from [GitHub Releases](https://github.com/arran4/pull-packager/releases), or use one of these installation methods:

| Method | Installation |
| --- | --- |
| Homebrew | `brew install --cask arran4/tap/pull-packager` |
| Scoop | `scoop bucket add scoop-bucket https://github.com/arran4/scoop-bucket`, then `scoop install scoop-bucket/pull-packager` |
| Arch Linux | [Recipe repository](https://github.com/arran4/arch-packages) |
| Nix | [Expression repository](https://github.com/arran4/nix-packages) |
| WinGet | [Local manifest installation](https://github.com/arran4/winget-pkgs#readme) |
| Chocolatey | [Local recipe installation](https://github.com/arran4/chocolatey-packages#readme) |
| Gentoo | [Generated ebuild and overlay instructions](https://arran4.github.io/pull-packager/docs/installation/#gentoo-linux) |
| Flatpak | [Signed remote](https://arran4.github.io/pull-packager/docs/installation/#flatpak-linux) (x86_64 Linux) |
| mise | `mise use -g github:arran4/pull-packager@latest` (native GitHub backend; no separate repository) |
| Go | `go install github.com/arran4/pull-packager/cmd/pull-packager@latest` (Go 1.26+) |

The CLI requires GitHub CLI (`gh`) for GitHub release operations. See the [installation guide](https://arran4.github.io/pull-packager/docs/installation/) for prerequisites, exact commands and limitations. Arch/Nix recipes and local Windows installation do not imply hosted binary feeds.

## Further reading

- [Practical how-tos](https://arran4.github.io/pull-packager/docs/how-tos/): existing draft releases, per-target dependencies, native verification and real integrations.
- [Producer guide](https://arran4.github.io/pull-packager/docs/producer/): archive selection, multiple executables, custom metadata, templates and Flatpak bundles/manifests.
- [Consumer guide](https://arran4.github.io/pull-packager/docs/receiver/): source lists, verification failures, custom summaries and publication.
- [Configuration and target reference](https://arran4.github.io/pull-packager/docs/reference/): all settings, Gentoo options and advanced inputs.
- [Agent skill guide](https://arran4.github.io/pull-packager/docs/agent-skill/): export with `pull-packager hydrate skill` or install with `pull-packager skill install`.

### See also: optional package catalogue websites

Give users a searchable website with package/version pages and installation instructions. The hydration tool includes Pages workflows for selected ecosystems; existing repositories can use the same site Actions independently. See the [catalogue setup guide](https://arran4.github.io/pull-packager/docs/repository/#static-package-catalogues) for Homebrew, Scoop, Arch, WinGet and Chocolatey generators, and separate signed Flatpak publication. A catalogue is optional and not needed to produce or consume packages.

## Support and licence

The original built-in packaging templates and repository scaffolds under `defaults/`, including their copyrightable portions in previously and newly generated output, are available under the [MIT licence](https://github.com/arran4/pull-packager/blob/main/defaults/LICENSE). Pull Packager's Go implementation remains AGPL-3.0-only. This permission does not relicense third-party material, user-supplied templates, or packaged applications; preserve applicable notices and the actual application's licence metadata.

[Documentation](https://arran4.github.io/pull-packager/) · [Report issues or request features](https://github.com/arran4/pull-packager/issues) · [Source and templates](https://github.com/arran4/pull-packager/tree/main/defaults)

AGPL-3.0-only. Early 0.x releases may change interfaces; pin matching Action and executable versions when exact reproducibility is required.

### Nix broken-package overrides

Nix recipes normally omit `meta.broken`. To explicitly mark a known broken package, set `"nix-broken": true` in its Nix target configuration in `.pull-packaging.txtar`. For a known failure on only one supported system, set `"nix-broken-platforms": ["aarch64-linux"]` instead. These options are mutually exclusive; unsupported or repeated systems are rejected. These settings do not repair a failed build and must not be used to automatically accept failed updates. Leave them unset for normal packages.
