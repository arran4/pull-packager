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
