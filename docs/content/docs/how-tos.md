---
title: Practical how-tos
weight: 37
---

These recipes build on the [quick start](../getting-started/). Use the producer examples in your application repository and the consumer examples in your package repository. Substitute your own repository names, package IDs and target settings. No special repository is needed just to use the Action.

## Producer: package an existing draft release

If GoReleaser, Fastforge or your custom build already uploaded artifacts to a draft release, add the producer step after the upload and before the draft is published. The [producer guide](../producer/) contains the minimal TXTAR file and archive naming conventions.

For a manually triggered integration with an existing draft, use this workflow in the application repository. The release tag is explicit, so configuration and source files come from the same tag rather than the branch used to dispatch the workflow.

~~~yaml
name: Package an existing draft
on:
  workflow_dispatch:
    inputs:
      tag:
        description: Existing draft release tag
        required: true
        type: string
permissions:
  contents: write
jobs:
  package:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
        with:
          ref: refs/tags/${{ inputs.tag }}
      - uses: arran4/pull-packager@latest
        with:
          mode: release
          tag: ${{ inputs.tag }}
          upload: 'true'
~~~

For the workflow above, the tag must exist and contain the application's `.pull-packaging.txtar`. If the draft has no Git tag yet, explicitly select the build source using `source-ref` (CLI environment: `PULL_PACKAGER_SOURCE_REF`). A branch, tag or commit SHA is accepted; use `refs/heads/<name>` or `refs/tags/<name>` to disambiguate identical names. The selected ref is resolved once to a fixed commit. If the release tag exists, its commit must match; otherwise the draft must explicitly target the same commit SHA, not a movable branch. There is no automatic fallback to the current branch. Configuration and source metadata are read from that fixed commit, while release assets retain the release tag. Prefer a release tag or the build SHA if the branch might advance. The draft must already contain the original archives. After successful generation, review the uploaded definitions and completion index, and publish the draft through your existing release pipeline or the release UI. Do not use a separate workflow to rebuild or overwrite an already published release.

**Did you know?** You can omit `upload` (the default is false) and use read-only permissions to render definitions locally in the job before attaching them. Set `output` to choose a staging directory.

For an actual release pipeline, see [Pull Packager's own CI/CD workflow](https://github.com/arran4/pull-packager/blob/main/.github/workflows/ci.yml). It additionally verifies its exact draft candidate before publication; that is not required boilerplate for every application.

## Producer: override metadata and select a release archive

A conventional single-binary release may need no explicit metadata. If the repository name and executable differ, override the package name and executable independently. For example, a Homebrew cask and Scoop manifest for an application called `my-app`, whose executable is `mytool`:

~~~text
Application packaging configuration.
-- config.json --
{
  "name": "my-app",
  "description": "My command-line application",
  "homepage": "https://github.com/example/my-app",
  "license": "MIT",
  "targets": {
    "cask-binary": {"binary": "mytool"},
    "scoop-binary": {"binary": "mytool"}
  }
}
~~~

Use your actual SPDX licence and URLs. If there are several archive families for the same platform, choose explicitly. For example, when the release contains both a normal Windows ZIP and a debug ZIP, select the actual normal asset in the Scoop target:

~~~text
-- config.json --
{
  "targets": {
    "scoop-binary": {
      "asset": "my-app_1.0.0_windows_amd64.zip",
      "binary": "mytool"
    }
  }
}
~~~

An exact `asset` name must be updated for later versions; for changing filenames use the supported [platform-assets mapping](../reference/) with unique globs, or a declared GoReleaser archive ID. Selectors do not establish that an executable actually works on the stated platform. GUI installers and nonstandard archive layouts may need custom templates and native tests. For multiple executables, literal GoReleaser metadata can supply defaults; see the [producer guide](../producer/) for archive IDs and explicit overrides.

## Producer: declare native runtime dependencies

A package that invokes an external command needs the appropriate native dependency in each ecosystem. See the [complete dependency example](../producer/#how-to-declare-native-dependencies), which uses different names for GitHub CLI in Homebrew, Scoop, Arch and Nix. The [reference](../reference/#native-runtime-dependencies) explains Gentoo atoms, Nix PATH wrapping and custom template responsibilities.

**Did you know?** Common metadata can be kept in `config.json`, with target-specific TXTAR members for overrides. See the [reference](../reference/) for the exact merge semantics.

## Producer: package a Flutter desktop application

Fastforge or another Flutter build tool can produce the original desktop archives. Keep that build step and integrate Pull Packager after uploading the archives. For a Linux Flatpak built from an existing archive, the producer supplies an explicit app ID, runtime and manifest; use the [Flatpak bundle and manifest examples](../producer/#flatpak-existing-bundles-and-archive-based-manifests), including architecture mappings and embedded AppStream resources.

A GUI application may need desktop files, icons, a wrapper, sandbox permissions and runtime libraries. Do not assume the default single-CLI-executable recipes are sufficient. AetherPak builds or imports the Flatpak and handles signing/publication in the receiver; see the [signed catalogue setup](../repository/#signed-flatpak-catalogue).

## Consumer: add Pull Packager to an existing repository

Keep your existing tap, bucket or recipe layout. Add the trusted source URLs to `.pull-packaging.txtar` without removing existing configuration. Start with the [read-only workflow](../getting-started/) and inspect the staged files. Once the recipes are suitable, use the README's [reviewed update workflow](https://github.com/arran4/pull-packager#consumer-maintain-a-package-repository) on the default branch.

**Did you know?** Sources need not write to your package repository. You can choose your own schedule, review branch and publication policy. If nothing has changed, publication is a no-op. For existing repositories, hydration is optional; for new repositories it generates a full starter and native verification workflow.

## Consumer: verify before publication

For an ordinary Homebrew tap, this example retrieves the Pull Packager cask, passes the candidate to a separate read-only macOS job, installs and runs the package, then passes the original staged artifact to a write-authorised job that opens a review PR. Use the source list from the quick start. This example deliberately uses a single known package; adapt the native test for your own packages.

~~~yaml
name: Verify and review package updates
on:
  workflow_dispatch:
permissions:
  contents: read
concurrency:
  group: package-updates
  cancel-in-progress: false
jobs:
  pull:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
        with:
          persist-credentials: false
      - uses: arran4/pull-packager@latest
        with:
          mode: pull
          target: homebrew
          publish-mode: stage
      - run: test -s candidate/Casks/pull-packager.rb
      - uses: actions/upload-artifact@v4
        with:
          name: candidate
          path: candidate/
          if-no-files-found: error
  verify:
    needs: pull
    runs-on: macos-latest
    steps:
      - uses: actions/download-artifact@v4
        with:
          name: candidate
          path: candidate
      - uses: Homebrew/actions/setup-homebrew@main
      - env:
          HOMEBREW_NO_AUTO_UPDATE: '1'
        run: |
          set -euo pipefail
          brew tap arran4/tap
          tap=$(brew --repo arran4/tap)
          ruby -c candidate/Casks/pull-packager.rb
          mkdir -p "$tap/Casks"
          cp candidate/Casks/pull-packager.rb "$tap/Casks/"
          brew install --cask arran4/tap/pull-packager
          pull-packager help
  publish:
    needs: [pull, verify]
    if: github.ref_name == github.event.repository.default_branch
    runs-on: ubuntu-latest
    permissions:
      contents: write
      pull-requests: write
    steps:
      - uses: actions/checkout@v7
      - uses: actions/download-artifact@v4
        with:
          name: candidate
          path: candidate
      - uses: arran4/pull-packager@latest
        with:
          mode: publish
          target: homebrew
          publish-mode: create-pr
          verification-result: success
~~~

Enable Actions PR creation in the consumer repository. The publishing job never executes the downloaded recipe. This example stops if verification fails; if you want a failed-candidate review PR, use an explicit failure path with `verification-result: failure` and `publish-mode: create-pr`, as described in the [consumer guide](../receiver/). Never publish failed packages directly.

For larger repositories use the [hydrated workflows](../repository/), which avoid redundant verification for unchanged candidates and use ecosystem-specific checks. The embedded [retrieval](https://github.com/arran4/pull-packager/blob/main/defaults/repository/pull.tmpl) and [verification](https://github.com/arran4/pull-packager/blob/main/defaults/repository/verify.tmpl) templates are the canonical starter implementation. These examples are illustrative; run the actual native tests in your environment before enabling automation.

## Consumer: generate a new repository and optional catalogue

Install the [CLI](../installation/) and run the [repository hydration command](../repository/). Choose a target, trusted source list and new output directory. Inspect the generated files, create the remote repository and commit them. Run the staged workflow before enabling publication.

A searchable GitHub Pages catalogue is optional. The corresponding [site Actions](../repository/#static-package-catalogues) generate package/version pages, installation instructions, JSON and a sitemap from your recipe repository. They do not replace the native package manager or host a binary feed. Enable Pages only if you want the site.

## See real integrations

These repositories illustrate the separate application and package-repository roles. Their configuration can evolve independently of the examples above.

| Application/consumer | Repository |
| --- | --- |
| Self-packaging producer | [pull-packager](https://github.com/arran4/pull-packager) |
| Go application | [gocdm](https://github.com/arran4/gocdm) |
| Flutter application | [flutter_google_datastore](https://github.com/arran4/flutter_google_datastore) |
| Homebrew tap | [homebrew-tap](https://github.com/arran4/homebrew-tap) |
| Scoop bucket | [scoop-bucket](https://github.com/arran4/scoop-bucket) |
| Arch recipes | [arch-packages](https://github.com/arran4/arch-packages) |
| Nix expressions | [nix-packages](https://github.com/arran4/nix-packages) |
| WinGet manifests | [winget-pkgs](https://github.com/arran4/winget-pkgs) |
| Chocolatey recipes | [chocolatey-packages](https://github.com/arran4/chocolatey-packages) |
| Signed Flatpak remote | [flatpak-repo](https://github.com/arran4/flatpak-repo) |

See [troubleshooting](../troubleshooting/) if release assets, permissions, checksums or native installation do not match your expectations.
