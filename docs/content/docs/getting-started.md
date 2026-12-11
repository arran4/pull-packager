---
title: Getting started
weight: 10
---

The first released version is v0.0.1. Start with a read-only pull from an existing public release, using GitHub Actions on Linux or macOS. No Go compiler or personal access token is needed.

Create .pull-packaging.txtar in a disposable receiver repository:

~~~text
Trusted upstream package producers.
-- sources.txt --
arran4/pull-packager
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
      - uses: arran4/pull-packager@v0.0.1
        with:
          mode: pull
          target: homebrew
          version: v0.0.1
      - run: ruby -c candidate/Casks/pull-packager.rb
~~~

The public v0.0.1 release contains the cask and index. The expected candidate is candidate/Casks/pull-packager.rb. The Action does not change your Git repository in this mode. Inspect the file before installing or committing it. Native installation tests are distinct from syntax validation.
