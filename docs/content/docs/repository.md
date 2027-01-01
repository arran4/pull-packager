---
title: Create a package repository
weight: 35
---

Use an existing package repository if you already have one: add a trusted producer list and retrieval workflow following the [consumer guide](../receiver/). Hydration is optional and does not modify the existing repository. To start a new repository, install the [CLI](../installation/) and generate a starter in a new directory:

~~~sh
pull-packager hydrate repository --target homebrew --repository owner/homebrew-tap --sources owner/application --output new-tap
~~~

Choose one of homebrew, scoop, arch, nix, winget, flatpak, chocolatey or ebuild. Use a new output directory; the command will not overwrite an existing checkout. The output contains a README, TXTAR source list, package directories and retrieval and native verification workflows. Edit the generated files before committing. The embedded templates are also downloadable from defaults/repository in the source repository.

The schedule defaults to 19:00 UTC. Retrieval is scheduled automatically; suspend it by editing or disabling the workflow. Manual dispatch can test first. Publication defaults to stage; select create-pr, commit, create-tag or create-release explicitly. The Flatpak starter supports stage (metadata validation only) or create-pr (AetherPak validates, signs and publishes reviewed changes); the Action also supports separately verified staged commits under the [consumer restrictions](../receiver/#flatpak-with-aetherpak). Other targets may require separate native publication infrastructure. A starter manifest/recipe collection is not necessarily a signed native feed.

By default, the generated workflow follows the latest stable release. Pass `--version vX.Y.Z` only when an exact release is needed; this pins both the Action and executable. Only list trusted upstream projects. Verification runs with read-only permissions; publication is a separate job.

Generated editable files include a hydration schema and the version of the CLI that produced them. Native formats that cannot carry comments are left unchanged. The generation version is independent of the Action pin; rehydrate into a separate directory and review differences when upgrading.

## Optional Arch native repository

Hydrate an Arch receiver normally to stage unsigned native packages without credentials. Signing references and the environment are commented out in .github/workflows/arch-repository.yml. Enable all five lines after configuring your signing identity, or pass `--arch-signing required` to generate them enabled. This makes signing mandatory; disabled signing remains suitable only for local staging.

The [complete Arch signing setup](../arch-signing/) covers generating the key, passphrase, and fingerprint, selecting a Bitwarden vault item, installing environment secrets with gh, and verifying the repository. No binary hosting is enabled by hydration.

## Static package catalogues

This is an optional presentation layer, not required for package retrieval or publication. Existing package repositories can adopt the corresponding site Action independently; start from its own README and workflow examples.

Arch, Chocolatey, Homebrew, Nix, Scoop and WinGet starter repositories also include a Pages workflow using the corresponding [arch-site-action](https://github.com/arran4/arch-site-action), [chocolatey-site-action](https://github.com/arran4/chocolatey-site-action), [homebrew-site-action](https://github.com/arran4/homebrew-site-action), [nix-site-action](https://github.com/arran4/nix-site-action), [scoop-site-action](https://github.com/arran4/scoop-site-action) or [fork-winget-search](https://github.com/arran4/fork-winget-search). These generate searchable recipe catalogues, individual package/version pages, JSON and a sitemap. The website documents native installation but does not itself host package binaries.

After creating the repository, enable GitHub Pages with **Settings → Pages → Source: GitHub Actions**. Manual branch runs build downloadable previews; existing repositories may also enable read-only PR previews. Main-branch pushes and manual runs on main deploy; a daily scheduled run refreshes the catalogue even when automated package updates do not trigger a push workflow. Each supported ecosystem selects its own explicit site action at @latest, a maintained moving tag pointing to a validated stable release. To freeze the generator version, replace @latest with a numbered release tag. Other targets do not receive this workflow.

## Signed Flatpak catalogue

~~~sh
pull-packager hydrate repository --target flatpak --repository owner/flatpak-repo --publication create-pr --sources owner/application --output new-flatpak-repo
~~~

The generated repository uses aetherpak.yaml in JSON syntax, flatpak/apps/ ownership records, manifests/ JSON definitions and .github/workflows/pull.yml. The workflow follows the latest stable release unless you specify an exact version. Enable Pages using GitHub Actions and configure both nonempty AetherPak secrets before enabling publication. Retrieval runs automatically without enable or version variables. To suspend it, disable the workflow or remove its schedule. GHCR holds the application images; Pages holds the index, descriptors and signature lookaside. Review the generated PR, and verify native installation against the public remote after deployment. See the [tested setup guide](https://github.com/arran4/flatpak-repo/blob/main/docs/getting-started.md).
