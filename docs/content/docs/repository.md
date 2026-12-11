---
title: Create a package repository
weight: 35
---

Generate a starter repository with the CLI:

~~~sh
pull-packager hydrate repository --target homebrew --repository owner/homebrew-tap --version v0.0.5 --sources owner/application --output new-tap
~~~

Choose one of homebrew, scoop, arch, nix, winget, flatpak or chocolatey. Use a new output directory; the command will not overwrite an existing checkout. The output contains a README, TXTAR source list, package directories and retrieval and native verification workflows. Edit the generated files before committing. The embedded templates are also downloadable from defaults/repository in the source repository.

The schedule defaults to 19:00 UTC. Set PULL_PACKAGER_ENABLED=true in repository variables to activate scheduled runs. Manual dispatch can test first. Publication defaults to stage; select create-pr, commit, create-tag or create-release explicitly. Flatpak and Chocolatey require separate native publication infrastructure and remain stage-only. A starter manifest/recipe collection is not a signed native feed.

The --version argument pins the Action to a released version. Only list trusted upstream projects. Verification runs with read-only permissions; publication is a separate job.

## Static package catalogues

Arch, Chocolatey, Homebrew, Scoop and WinGet starter repositories also include a Pages workflow using the corresponding [arch-site-action](https://github.com/arran4/arch-site-action), [chocolatey-site-action](https://github.com/arran4/chocolatey-site-action), [homebrew-site-action](https://github.com/arran4/homebrew-site-action), [scoop-site-action](https://github.com/arran4/scoop-site-action) or [fork-winget-search](https://github.com/arran4/fork-winget-search). These generate searchable recipe catalogues, individual package/version pages, JSON and a sitemap. The website documents native installation but does not itself host package binaries.

After creating the repository, enable GitHub Pages with **Settings → Pages → Source: GitHub Actions**. Pull requests and manual branch runs build downloadable previews. Main-branch pushes and manual runs on main deploy; a daily scheduled run refreshes the catalogue even when automated package updates do not trigger a push workflow. Each supported ecosystem selects its own explicit site action at @latest, a maintained moving tag pointing to a validated stable release. To freeze the generator version, replace @latest with a numbered release tag. Other targets do not receive this workflow.
