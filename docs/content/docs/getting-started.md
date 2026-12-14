---
title: Getting started
weight: 10
---

Choose the role of your repository: **producer** (your application builds and releases artifacts) or **consumer** (a package repository retrieves, verifies and publishes package definitions). A producer does not need write access to the consumer.

## Producer: generate package definitions

If you already publish binaries to GitHub Releases, start with [producer setup](../producer/). Create the producer TXTAR configuration, then add the release Action after binary upload and before draft publication:

~~~yaml
- uses: arran4/pull-packager@latest
  with:
    mode: release
    upload: 'true'
~~~

Grant the publishing job `contents: write`; pass the actual release tag for branch-triggered workflows. See [producer Action inputs](../reference/#producer-action-release) for options.

## Consumer: try a read-only pull

Start with a read-only pull from an existing public release, using GitHub Actions on Linux or macOS. No Go compiler or personal access token is needed on a supported GitHub-hosted runner: the Action downloads a released executable and checks its SHA-256 checksum. This is a receiver-only trial, so you do not need to configure or publish an application first.

Use your existing package repository (for example, a Homebrew tap), or create one. Optionally [hydrate a starter repository](../repository/) with the CLI instead of creating its files manually. To try the Homebrew example without modifying tracked package files, add the following trusted source to `.pull-packaging.txtar` (keep any other existing configuration):

~~~text
Trusted upstream package producers.
-- sources.txt --
https://github.com/arran4/pull-packager
~~~

Add a manual workflow:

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
          publish-mode: stage
          target: homebrew
      - run: ruby -c candidate/Casks/pull-packager.rb
~~~

For a reproducible trial, change the Action reference to `arran4/pull-packager@v0.1.3` and add `version: v0.1.3` under its `with:` inputs. This pins both the Action and downloaded executable to a release with verified assets. See the [Action reference](../reference/#action) for prerequisites, permissions and all inputs.

The public release contains the cask and index. The expected candidate is candidate/Casks/pull-packager.rb. The Action does not change your Git repository in this mode. Inspect the file before installing or committing it. Native installation tests are distinct from syntax validation.

To automate reviewed updates, use `publish-mode: create-pr` from the default branch, grant `contents: write` and `pull-requests: write`, and allow Actions PR creation in the repository settings. For a full example, see the [README consumer setup](https://github.com/arran4/pull-packager#consumer-maintain-a-package-repository). A searchable package catalogue is optional; see [site generation](../repository/#static-package-catalogues).

When you are ready to adopt it, [configure a producer](../producer/) to generate definitions for your own application, or [hydrate a new receiver repository](../repository/) to get starter retrieval and verification workflows. For compatible binary archives the producer integration is a small configuration plus an Action step; nonstandard archives and native publishing infrastructure can need extra configuration.

### Arch receiver: optional native repository and signing

~~~sh
pull-packager hydrate repository --target arch --repository owner/arch-packages --sources owner/application --output arch-packages
~~~

The default receiver can stage a native x86_64 repository without any secrets. For signed staging, uncomment the protected environment and signing variables in the generated workflow, or add `--arch-signing required` during hydration. Follow the [Arch signing setup](../arch-signing/) for copyable commands to generate a passphrase, GPG primary fingerprint and dedicated signing subkey; back up or select an existing identity in Bitwarden; configure the restricted GitHub environment; install secrets with gh; and dispatch verification. Public binary hosting is a separate step.

### Flatpak receiver with AetherPak

Flatpak is an explicit producer opt-in. Use the receiver workflow printed by:

~~~sh
pull-packager hydrate package --target flatpak-receiver
~~~

Configure a public receiving repository with GitHub Actions Pages, a trusted producer list and an AetherPak catalogue. Keep aetherpak.yaml in JSON-compatible YAML. The [complete signed Flatpak getting-started guide](https://github.com/arran4/flatpak-repo/blob/main/docs/getting-started.md) covers generating a dedicated passphrase-protected GPG key, choosing its actual fingerprint, checking that the private key export is nonempty, backing up the key and passphrase in Bitwarden, setting both Actions secrets and activating publication.

The workflow references both AETHERPAK_GPG_PRIVATE_KEY and AETHERPAK_GPG_PRIVATE_KEY_PASSPHRASE. Both must be populated with matching nonempty values; an empty key, a literal placeholder or a dummy passphrase is not sufficient. Never include these credentials in a TXTAR file, Git commit, CI logs or issue. Use signed publication only after the signing preflight succeeds. GHCR holds the OCI images; Pages holds the catalogue and signature metadata.

Use the latest stable Pull Packager release, and review the generated package PR before publishing. Verify anonymous registry access, signed installation and upgrades from the receiving repository.
