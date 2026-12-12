---
name: pull-packager
description: Configure or migrate applications that publish GitHub Release assets, and hydrate or maintain package repositories that retrieve Pull Packager definitions. Use for producer TXTAR configuration, package receiver setup, native verification and safe publication.
---

# Pull Packager

Use existing release assets; do not rebuild an application merely to distribute its package definitions. Read the project's README and [documentation](https://arran4.github.io/pull-packager/) before changing any workflow.

## Inspect first

Identify whether the repository is a producer (builds an application) or receiver (owns package definitions). Inspect its existing release workflow, actual numbered release assets and checksums, license, target architectures, executable paths and current package repositories. Preserve existing user configuration, owner-specific CI conventions, trust boundaries and package identities. Do not infer unsupported architectures or translate dependency names across ecosystems.

## Producer

1. Inspect [producer instructions](https://arran4.github.io/pull-packager/docs/producer/) and [configuration](https://arran4.github.io/pull-packager/docs/reference/).
2. Generate a starter with `pull-packager hydrate config --kind producer` and merge only needed fields into the repository's existing `.pull-packaging.txtar`. Use explicit targets for nonstandard assets, Gentoo and Flatpak. Configure native dependencies, licence and binary selection accurately.
3. In the existing release owner, upload actual binaries to a numbered draft release before invoking the Action. For a tag-triggered release use:

~~~yaml
- uses: arran4/pull-packager@latest
  with:
    mode: release
    upload: 'true'
~~~

For branch-triggered publication supply the actual release tag via `tag`. Grant contents: write only to the release job. Verify the generated package files and completion index before making the draft public. Do not add a second release owner or create a tag merely to test a PR.

## Receiver

Read the [receiver](https://arran4.github.io/pull-packager/docs/receiver/) and [repository hydration](https://arran4.github.io/pull-packager/docs/repository/) guides. To start a separate repository (replace owner and names with reviewed values):

~~~sh
pull-packager hydrate repository --target homebrew --repository owner/homebrew-tap --sources owner/application --output new-tap
~~~

Use a new output directory and review all generated files. For an existing receiver, preserve existing recipes, catalogue deployment and native checks; update trusted `sources.txt` within TXTAR, not arbitrary public repositories.

Start with read-only staging using `mode: pull`, `target: homebrew` (or the chosen ecosystem) and `publish-mode: stage`. Validate candidate native installation in disposable read-only jobs. Publish with a separate appropriately privileged job only when the owner has authorised its mode. For create-pr, GitHub must permit Actions PR creation; on failure do not overwrite unrelated branches. Do not merge review PRs automatically. Verify repeated unchanged retrieval does not publish another update.

## Safety and scope

- Use the latest stable Action reference by default; pin both Action ref and executable version for reproducibility when required.
- Treat source repositories and package scripts as trusted inputs only after review. Checksums detect mismatched bytes; they are not a substitute for provenance or signing.
- Native verification and distribution infrastructure are separate: Gentoo ebuilds are staged until transactional overlay publication is configured; Flatpak requires explicit app identity, manifest or bundle and AetherPak signing/publication. Do not claim official store registration or a working feed without evidence.
- Never request or write signing secrets into Git, logs or issue text. Do not submit third-party contributions, change repository permissions, publish releases or merge without owner approval.
- Verify existing documentation and native install commands before advertising support.

For a safe initial trial use the [read-only quick start](https://arran4.github.io/pull-packager/docs/getting-started/). Use the canonical documentation as the detailed reference; this skill is an integration checklist, not a replacement.
