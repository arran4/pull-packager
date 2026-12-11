---
title: Receive package files
weight: 30
---

List trusted owner/repository names, one per line in the sources.txt member of .pull-packaging.txtar. Blank lines and comments are ignored. Set the target on the Action.

Use a manual workflow initially, then add schedule: cron '0 19 * * *' for daily retrieval. The candidate output must be a new directory. Review and validate generated files before publishing them. Never execute recipes in a write-token job. Keep package installation in an independent read-only job.

v0.0.1 supports staging. Repository-local publication and notification policies are separate from the release format. Homebrew and Scoop can consume text files in Git; WinGet sources and Flatpak remotes require additional infrastructure.

No cross-repository write access is needed for public producers. A private upstream requires separate authorized read access.
