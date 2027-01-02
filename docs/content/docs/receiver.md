---
title: Receive package files
weight: 30
---

Use an existing package repository, such as a tap or bucket, or [generate a new one](../repository/) with the optional CLI. For an existing repository, add only the source list and workflow; keep its existing package layout and policies. The [getting-started guide](../getting-started/) includes a read-only trial and the [how-tos](../how-tos/) show staged verification.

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

Use `@latest` with no version input for normal operation. Exact numbered releases with the ref-aware installer select their matching executable automatically; older releases require the explicit version input. Push modes need contents: write and checkout credentials; PR mode also needs pull-requests: write and the repository's permission to create PRs. Never execute downloaded recipes in a publishing job. Configure a daily cron if desired (for example '0 19 * * *'). Serialize publication to avoid racing updates.

Homebrew and Scoop consume text files from Git; WinGet sources and Flatpak remotes require separate infrastructure. Only public sources are accessible with the default repository token.

Review PRs reuse `pull-packager/<target>` by default. Set `pr-branch` to select a different branch, including an Actions expression. Existing review PRs are updated rather than creating one per version. Release titles are the calendar tag. If verification fails, a separate job may invoke mode: publish, publish-mode: create-pr and verification-result: failure with the original candidate artifact. Never publish failed candidates directly.

## Flatpak with AetherPak

Use the Flatpak receiver template with `pull-packager hydrate package --target flatpak-receiver` or [hydrate a full repository](../repository/#signed-flatpak-catalogue). Keep `aetherpak.yaml` in JSON syntax (valid YAML) so Pull Packager can preserve unowned applications and branding without a YAML dependency. `flatpak/apps/<id>.json` records trusted producer ownership; `manifests/<id>.json` holds a rendered manifest. Never commit bundles. Existing manually configured application IDs are not adopted automatically. Existing legacy bundle indices must be replaced with a new producer release before use.

Stage and review package PRs before native AetherPak publication. Enable Pages using GitHub Actions and configure both signing secrets as described in the [signed Flatpak guide](https://github.com/arran4/flatpak-repo/blob/main/docs/getting-started.md). Retrieval follows the latest stable Pull Packager release by default; explicit hydration versions are supported. GHCR holds images; Pages holds the signed catalogue metadata.

Flatpak supports review PRs and, for an independently verified staged candidate, `mode: publish` with `publish-mode: commit`, explicit `verification-result: success` and the matching `verified-base` commit SHA. Direct pull-and-commit, tag and release publication are not supported. AetherPak remains responsible for native verification, signing and publication. See [consumer inputs](../reference/#consumer-action-pull-and-publish) and [producer configuration](../producer/#flatpak-existing-bundles-and-archive-based-manifests).

## Stage a Gentoo overlay update

From a disposable checkout of the overlay, list the trusted producer URLs in
`sources.txt` inside `.pull-packaging.txtar`, then run
`pull-packager pull --target ebuild --output candidate`. Set the Manifest policy
in the overlay's `metadata/layout.conf`. A receiver uses thin Manifests when
`thin-manifests = true` and thick Manifests otherwise. Both policies use
`manifest-hashes`, defaulting to BLAKE2B and SHA512.

The candidate contains the full directory of each changed package. Older ebuilds
and local files are retained. An identical pull emits no package directory.
Changed ebuilds at the same version get a revision, while a new version starts
without a revision. Producers must use distinct package directories, including
when one producer publishes both the binary and source variants. List only
producers trusted to supply packages for the overlay.

The receiver requires a statically resolvable HTTPS `SRC_URI` and verifies the
actual distfile bytes. Use a new distfile name when its bytes change so retained
ebuilds remain installable. A recipe with `inherit` requires staged eclass
evaluation even when it declares a literal `SRC_URI`. Use a separate update path for recipes that inherit eclasses or use dynamic source expressions.
A failed package is excluded from the candidate and the overall pull exits with
an error. Inspect the diagnostics and rerun before publishing the staged update.

For GitHub Actions, use `mode: pull`, `target: ebuild` and
`publish-mode: stage` in the staging job. Save both the candidate artifact
and the overlay checkout's commit SHA. In a separate job with read-only
permissions, overlay the candidate directories on that same commit in a
disposable Portage repository. Validate the staged Manifests and install the
affected atoms. Pass the exact candidate artifact from that successful job to
the publishing job.

For review publication, set `mode: publish`, `target: ebuild`,
`publish-mode: create-pr`, `verification-result: success` and
`verified-base` to the verified overlay commit. The publishing job uses the
default branch and needs permission to push the review branch and open a pull
request. If the remote default branch advances after verification, stage and
verify again against its new commit. Publication copies new ebuilds, changed Manifests and first-registration metadata. Existing package files
included for validation must match the checkout. Apply this flow first in a
disposable overlay before deploying it for `app-misc/pull-packager-bin`.

To limit a Gentoo receiver to specific package directories, add a
`gentoo-packages.txt` member to its TXTAR configuration. Each line pairs a
Gentoo package with a producer already in the source list. A producer can own
both variants by listing both directories on separate lines. The following
configuration limits the receiver to the listed package directory.

```text
-- sources.txt --
https://github.com/arran4/pull-packager
-- gentoo-packages.txt --
app-misc/pull-packager-bin arran4/pull-packager
```

### Package metadata on first registration

A previously absent package directory receives the producer's native
`metadata.xml` when its indexed ebuild has a companion metadata asset. The
receiver verifies the asset checksum, package association, upstream
identity and declared maintainer contacts before placing the original bytes.
Producer XML may declare only the official Gentoo metadata DTD; internal
entities, arbitrary external DTDs and processing instructions are rejected.
Validation never retrieves external DTDs.
The verified GitHub remote ID identifies upstream, not the maintainer.

For older releases that omit metadata, an overlay may explicitly configure
a scoped fallback in its TXTAR:

```text
-- gentoo-metadata.json --
{
  "fallbacks": [
    {
      "repository": "example/tool",
      "maintainers": [
        {
          "type": "person",
          "email": "general@example.invalid",
          "name": "Default Maintainer"
        }
      ]
    },
    {
      "repository": "example/tool",
      "packages": [
        "app-misc/tool",
        "app-misc/tool-bin"
      ],
      "maintainers": [
        {
          "type": "person",
          "email": "tool@example.invalid",
          "name": "Tool Maintainer"
        }
      ]
    },
    {
      "repository": "example/tool",
      "packages": [
        "app-misc/tool-experimental"
      ],
      "maintainers": []
    },
    {
      "repository": "other/app",
      "maintainers": [
        {
          "type": "project",
          "email": "app-team@example.invalid",
          "name": "App Team"
        }
      ]
    }
  ]
}
```

The same configuration object may be embedded in the main TXTAR configuration
instead:

```text
-- config.json --
{
  "gentoo-metadata": {
    "fallbacks": [
      {
        "repository": "example/tool",
        "maintainers": [
          {
            "type": "person",
            "email": "general@example.invalid",
            "name": "Default Maintainer"
          }
        ]
      },
      {
        "repository": "example/tool",
        "packages": [
          "app-misc/tool",
          "app-misc/tool-bin"
        ],
        "maintainers": [
          {
            "type": "person",
            "email": "tool@example.invalid",
            "name": "Tool Maintainer"
          }
        ]
      },
      {
        "repository": "example/tool",
        "packages": [
          "app-misc/tool-experimental"
        ],
        "maintainers": []
      },
      {
        "repository": "other/app",
        "maintainers": [
          {
            "type": "project",
            "email": "app-team@example.invalid",
            "name": "App Team"
          }
        ]
      }
    ]
  }
}
```

Either location is valid. If both are given, their decoded declarations must
agree; conflicting declarations fail. This is the same typed metadata object
used by producers, but receivers may only declare scoped fallbacks, never
global package contacts. Existing standalone configurations remain supported.

Use `packages` for a nonempty list of exact category/package identities
sharing one policy. The older singular `package` remains a supported spelling
for one package. Omit both for an intentional fallback covering that producer
repository; exact package entries always take precedence. In the example,
`example/tool` has a repository-wide default, a different shared package
contact and an intentionally unmaintained exception. `other/app` has its own
independent repository-wide contact; no policy from `example/tool` applies to
it. Receiver entries are contact values, not ordered discovery instructions. Do not combine the
two selector fields or use null, empty, duplicate, overlapping or invalid
package scopes. Equivalent lists and singular entries compare by scope,
regardless of their order or grouping. An explicitly empty `maintainers`
list remains valid, but omitted or null maintainers are not. Neither fallback replaces producer metadata
(including an explicit producer `maintainer-needed`), nor is a repository
owner inferred to be its maintainer. Where no applicable declaration exists,
legacy first registration generates minimal `maintainer-needed` XML.
Migrate nonempty old unscoped `maintainers` policies to the explicit
`fallbacks` format in the **same overlay adoption PR as the receiver pin**.
Do not deploy either change alone: the older receiver rejects the new
schema, and the new receiver rejects ambiguous legacy global defaults
rather than assigning maintainers to unrelated packages.

Existing package metadata is preserved verbatim. A receiver may explicitly
override new producer metadata or authorize a human-maintained file
replacement by supplying reviewed local XML.
For package `app-misc/tool`, commit these files in the overlay:

- `metadata/pull-packager/app-misc/tool/after.xml`: the complete desired
  metadata, including the verified producer's GitHub remote ID. Use this to
  set package-specific maintainers, USE descriptions, and other metadata
  instead of the generated defaults. Pull Packager does not guess them.
- `metadata/pull-packager/app-misc/tool/before.xml`: an exact copy of the
  current package metadata, required only to replace an existing file.
  Publication independently compares both files against the verified base.
  A later human edit blocks the replacement until expressly re-authorized.

A correct replacement is not staged again. For an existing package with no
metadata file, add the first file in a normal overlay PR.

With thick Manifests, the receiver includes the new metadata file's hash.
The independently verified candidate must include a Manifest and an ebuild
alongside the metadata. Publication rejects unauthorized replacements.


### Portage metadata cache

A receiving overlay that declares `cache-formats = md5-dict` requires
native Portage metadata evaluation during staging. Run the receiver in an
isolated, read-only-credential environment with Portage and the overlay's
configured masters available. The candidate includes exact-revision
`metadata/md5-cache/<category>/<package>-<PVR>` entries generated with G2
from the staged ebuild, even when only the cache needs correction. Without
a declared md5-dict format the receiver does not generate this cache.

Independently regenerate and compare the staged cache with native Portage
in the verification job before publication. The write-authorized job only
checks the verified base, candidate paths and ebuild/cache integrity; it
never evaluates downloaded ebuilds.
