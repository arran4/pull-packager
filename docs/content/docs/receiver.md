---
title: Receive package files
weight: 30
---

List trusted fully qualified HTTPS repository URLs in sources.txt, or GitHub owner/repository names in github-sources.txt, one per line in .pull-packaging.txtar. Both members are optional and combined; duplicate identities warn and are retrieved once. Legacy shorthand in sources.txt is accepted with a warning. Currently only the GitHub adapter is available; other hosts return an explicit error. Blank lines and comments are ignored. Set the ecosystem with the target input.

See [consumer Action inputs](../reference/#consumer-action-pull-and-publish) for the full input and permissions reference.

The default publication mode is create-pr. Choose stage for read-only retrieval, commit for direct updates, create-tag for a tagged update, or create-release for an update release with notes. PRs and releases use a Go text/template rendered from package metadata (previous and new versions, added/removed/metadata changes), not a raw diff. Override the template with summary-template. Update tags use UTC calendar versions, e.g. 2026.12.11, then 2026.12.11+2 on the same day. No changed files means no publication.

For validation before publishing, use mode: pull and publish-mode: stage in a read-only job. Upload the candidate, install/test in separate read-only jobs, then download the candidate in a trusted write-authorized job:

~~~yaml
- uses: arran4/pull-packager@latest
  with:
    mode: publish
    target: homebrew
    publish-mode: create-release
~~~

The Action and executable follow the latest stable release by default. Pin both only when you need an exact version, such as for compatibility or reproducibility. Push modes need contents: write and checkout credentials; PR mode also needs pull-requests: write and the repository's permission to create PRs. Never execute downloaded recipes in a publishing job. Configure a daily cron if desired (for example '0 19 * * *'). Serialize publication to avoid racing updates.

Homebrew and Scoop consume text files from Git; WinGet sources and Flatpak remotes require separate infrastructure. Only public sources are accessible with the default repository token.

Review PRs reuse `pull-packager/<target>` by default. Set `pr-branch` to select a different branch, including an Actions expression. Existing review PRs are updated rather than creating one per version. Release titles are the calendar tag. If verification fails, a separate job may invoke mode: publish, publish-mode: create-pr and verification-result: failure with the original candidate artifact. Never publish failed candidates directly.
