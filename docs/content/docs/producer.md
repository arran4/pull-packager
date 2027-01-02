---
title: Produce package files
weight: 20
---

Build your application's binaries using any tool. Upload them to a draft GitHub Release before invoking Pull Packager. A TXTAR configuration groups JSON settings and optional package templates.

~~~text
My application's distribution configuration.
-- config.json --
{
  "name": "my-app",
  "description": "My command-line application",
  "license": "MIT",
  "targets": {
    "cask-binary": {},
    "scoop-binary": {}
  }
}
~~~

When a conventional GoReleaser configuration exists at the release tag, its literal project name and declared co-packaged binaries provide defaults. Explicit target binary or binaries overrides take precedence. When multiple archives declare distinct literal name prefixes, the default archive is selected automatically, or choose a different one with the target's `archive-id`. Ambiguous names or platform matrices require explicit asset and binary selection; hooks and dynamic binary templates are not executed to discover names. This does not infer executable names by scanning archives.

For the default Gentoo binary recipe, literal nFPM documentation/man-page installation declarations can supply installation defaults only when the selected archive also declares the same source file. Safe literal archive destination mappings are supported; arbitrary glob expansion, hooks, native-packager-specific files, renames and special system configuration are not inferred. Explicit `dodoc` or `doman` lists take precedence (including empty lists). The existing archive verifier checks that each selected member actually exists. Custom ebuild templates are not modified by this discovery.

Use archive names with OS and architecture such as my-app_1.0.0_linux_amd64.tar.gz and my-app_1.0.0_windows_amd64.zip. The binary templates assume the executable is at the archive root. Provide explicit asset names or custom templates for other layouts.

~~~yaml
- uses: arran4/pull-packager@latest
  with:
    mode: release
    upload: 'true'
~~~

This example assumes a tag-triggered workflow: the application release tag defaults to `GITHUB_REF_NAME`. If your workflow creates a release from a branch, pass the actual release tag with `tag` (for example, the release step's output). Grant contents: write only to the publishing job. Publish the draft only after the package index exists. The index is uploaded last; receivers ignore releases without it. Do not overwrite previously published assets. The producer need not know the destination repositories.

Omit targets to discover compatible binary targets automatically, or select them with the Action targets input. A binary recipe is distinct from a source recipe: use the target-binary.tmpl override for binaries. Generic source packaging is not yet available; Gentoo source ebuild generation is explicit and requires an application-specific template. See the [configuration reference](../reference/) and [producer Action inputs](../reference/#producer-action-release).

## How to declare native dependencies

If your executable invokes GitHub CLI at runtime, give each target the dependency name used by its ecosystem:

~~~text
Application packaging configuration.
-- config.json --
{
  "targets": {
    "cask-binary": {"dependencies": ["gh"]},
    "scoop-binary": {"dependencies": ["gh"]},
    "arch-binary": {"dependencies": ["github-cli"]},
    "nix-binary": {"dependencies": ["gh"]}
  }
}
~~~

Dependencies are additive, not a translation layer. Nix wraps the executable so the named tools are available in PATH. Gentoo uses category/package atoms, e.g. `dev-util/github-cli`; versioned or conditional expressions use `runtime-dependencies`. Flatpak runtime dependencies belong in the manifest. See [native runtime dependencies](../reference/#native-runtime-dependencies).

### Gentoo package maintainers

Declare actual package-maintainer contacts in the producer's TXTAR common
configuration (applies to Gentoo targets), or override them in an
ebuild target/profile configuration:

```text
-- config.json --
{
  "name": "tool",
  "gentoo-metadata": {
    "maintainers": [
      {
        "type": "person",
        "email": "maintainer@example.invalid",
        "name": "Example Maintainer"
      }
    ]
  }
}
-- ebuild-binary-config.json --
{
  "category": "app-misc"
}
```

The same object may instead live directly in the dedicated TXTAR member:

```text
-- gentoo-metadata.json --
{
  "maintainers": [
    {
      "type": "person",
      "email": "maintainer@example.invalid",
      "name": "Example Maintainer"
    }
  ]
}
```

Either location supplies the common declaration. If both are present, their
decoded declarations must agree; conflicting declarations fail. The previous
`gentoo-maintainers` list remains a compatible alias. A target, target group or
profile may specify the same nested `gentoo-metadata` object (or legacy alias);
the normal target configuration override order applies regardless of spelling.
Receiver fallbacks are not valid producer settings.

Contact types are `person` or `project`; do not use a repository owner as an
implicit maintainer. The target manual list takes precedence over the common
manual list. An omitted or null target list inherits the common declaration;
if neither declares a
list, the manual source is absent. An explicit `[]` declares intentionally
unmaintained. When that list is selected, the producer generates native
`maintainer-needed` XML. See the ordered discovery policy below if contacts
should come from other packaging declarations first. The native XML companion
asset is checksum-indexed with the ebuild and includes the actual producer repository
as its upstream remote ID. Receivers verify and place it; an older receiver
may ignore the companion and should be upgraded before relying on it.

**Did you know?** A target-specific TXTAR configuration member can opt in to a target and override common settings without duplicating all metadata. See the [configuration reference](../reference/) for precedence and reset semantics.


### Ordered maintainer sources

A producer can choose an ordered list of maintainer sources, using
`gentoo-metadata.maintainer-discovery.sources`:

| Source | Meaning |
| --- | --- |
| `manual` | The effective explicit TXTAR `maintainers` list, including an intentional empty list. |
| `goreleaser` | The literal maintainer of the exact matching GoReleaser nFPM package, from independently selected source files. |
| `debian-control` | The literal maintainer of the exact matching `Source:` paragraph in `debian/control`. |

**Default: manual first.** When `manual` is not mentioned in the list, it is
implicitly prepended. With the following dedicated TXTAR member, the manually
specified contact wins if available, then GoReleaser, then Debian:

~~~text
-- gentoo-metadata.json --
{
  "maintainers": [
    {
      "type": "person",
      "email": "maintainer@example.invalid",
      "name": "Example Maintainer"
    }
  ],
  "maintainer-discovery": {
    "sources": [
      "goreleaser",
      "debian-control"
    ],
    "type": "person"
  }
}
~~~

**Manual fallback:** explicitly place `manual` at the end to prefer native
packaging declarations, using the manual list only if both are genuinely absent.
The same object may be used inline in `config.json`.

~~~json
{
  "name": "tool",
  "gentoo-metadata": {
    "maintainers": [
      {
        "type": "person",
        "email": "fallback@example.invalid",
        "name": "Fallback Maintainer"
      }
    ],
    "maintainer-discovery": {
      "sources": [
        "goreleaser",
        "debian-control",
        "manual"
      ],
      "type": "person",
      "goreleaser": {
        "files": [
          ".goreleaser.yaml",
          "packaging/release.yml"
        ],
        "package": "tool"
      }
    }
  },
  "targets": {
    "ebuild-binary": {
      "category": "app-misc"
    }
  }
}
~~~

**Target-specific override:** choose a different order, for example an explicit
manual list first for the Gentoo binary target rather than the inherited order.
A target/group/profile can supply a replacement discovery policy; omitted
policy inherits common discovery. The effective manual list and discovery
policy are resolved independently following the existing target/common
configuration precedence.

~~~json
{
  "gentoo-metadata": {
    "maintainer-discovery": {
      "sources": [
        "goreleaser",
        "manual"
      ],
      "type": "project"
    }
  },
  "targets": {
    "ebuild-binary": {
      "category": "app-misc",
      "gentoo-metadata": {
        "maintainers": [
          {
            "type": "person",
            "email": "override@example.invalid",
            "name": "Binary Maintainer"
          }
        ],
        "maintainer-discovery": {
          "sources": [
            "manual",
            "goreleaser"
          ],
          "type": "project"
        }
      }
    }
  }
}
~~~

A search stops at the first source with a valid declaration. A genuinely absent
source falls through; different valid contacts in different sources do not
need to agree. A selected manual list of `[]` is **intentional and terminal**,
not missing. Its native metadata includes `maintainer-needed`. An omitted or
null manual list is absent after inheritance and allows the next source.

An empty `sources` array disables discovery and preserves the manual-only
behavior (no companion if manual is also absent). Omitting the policy entirely
does the same. An explicitly selected nonempty order for which every source
is absent is an error: specify a contact or disable discovery. Unknown or
repeated source names are errors. A manual-only order does not require a
discovery `type`, since every manually declared contact already has its own.

The ordered list consists only of source names. The explicit manual contact
values belong in the separate `maintainers` list. GoReleaser-specific
configuration is likewise a separate `goreleaser` object: omit `files` to
discover one of the four standard root filenames (`.goreleaser.yaml`,
`.goreleaser.yml`, `goreleaser.yaml`, `goreleaser.yml`), or provide a
nonempty list of exact relative YAML paths. Only ordinary repository files
at the release commit are read; no URL, symlink, absolute or traversal path.
Multiple explicitly selected files may contain the same literal contact;
conflicting contacts or malformed selected documents fail. Genuinely missing
files are absent. More than one standard file requires explicit selection.
These options never change unrelated binary/asset archive inference: releases
requiring the ordinary GoReleaser binary hints still need an unambiguous
standard configuration. The historical `nfpm` source spelling is supported
for compatibility with the former single-file hint selection; its explicit
`goreleaser` settings use the same independent reader.

For GoReleaser and Debian, give discovery an explicit `type` of `person` or `project`;
it is not inferred. The source package defaults to the selected target name
(or common producer name); set `package` in the policy if the native source
name differs, or put the GoReleaser-specific package selector under
`goreleaser.package` without changing Debian selection. nFPM uses an exact literal matching package name (a sole
unnamed nFPM may use its literal project name); Debian must match an exact
`Source:` paragraph, not an unrelated binary `Package:` paragraph.
A discovered contact must be a literal `Name <email>`. Malformed, ambiguous,
conflicting declarations **within the selected source**, including templates,
packager overrides or automated/noreply addresses, fail with a source-specific
diagnostic. They never silently fall back to hide an invalid declaration.

Source declarations use the release source ref; injected local fixtures are
used only by suppliers without source-file support. The generation log
identifies the selected source and ref. No Git author, repository owner, release
author or public API contact is guessed. The selected contacts use the existing
checksummed metadata companion; receiver ownership, scopes and existing
human-maintained XML are unchanged.

Use `arran4/pull-packager@latest` without an executable version input. Keep producer checks focused on application tests and successful package generation; recipe-specific regression assertions belong in Pull Packager, and native builds and linting belong in the receiver. Preserve release index and artifact-integrity gates before publishing.

## Template extension chains

The output filename is the logical identity. Optional processing suffixes are interpreted from right to left: render the outermost `.tmpl` first, parse its intermediate representation, then serialize to the requested output format. The final destination does not gain the intermediate suffixes.

| Template input | Processing order | Output |
| --- | --- | --- |
| `file.json.tmpl` | Go template → JSON text | `file.json` |
| `file.json.yaml.tmpl` | Go template → YAML text → YAML parse → JSON marshal | `file.json` |
| `file.yaml.tmpl` | Go template → YAML text | `file.yaml` |
| `file.metainfo.xml.tmpl` | Go template → XML text | `file.metainfo.xml` |
| `file.json.xml.tmpl` | Unsupported conversion | Error |
| `file.yaml.json.tmpl` | Unsupported conversion | Error |
| `file.json.yaml.yaml.tmpl` | Render → YAML identity (no-op) → YAML-to-JSON | `file.json` |
| `file.yaml.yaml.tmpl` | Render → YAML identity (no-op) | `file.yaml` |

Identity transformations preserve bytes without parsing or serializing; they can appear anywhere in a valid chain. Only YAML-to-JSON non-identity conversion is currently implemented; this is not an arbitrary conversion matrix. Do not infer a conversion from dotted filename components, silently fall back to another format, or assume lossless interchange (comments, aliases, and YAML-only types are not JSON). Duplicate keys, multiple documents and non-JSON-representable values fail. Direct templates retain their rendered bytes. Provide at most one variant of each logical output. Quote string-valued numbers and versions; JSON-quoted template values are valid YAML scalars. JSON-producing targets can use the same conversion at their canonical prefixed override paths, not just Flatpak.

## Flatpak: existing bundles and archive-based manifests

Flatpak is opt-in even for Flutter applications. The app ID, runtime, permissions and architecture must be deliberate. For existing public GitHub release bundles:

~~~text
-- config.json --
{
  "targets": {
    "flatpak": {
      "id": "io.github.example.App",
      "branch": "stable",
      "assets": ["app_x86_64.flatpak", "app_aarch64.flatpak"]
    }
  }
}
~~~

The release index references small JSON records containing the original bundle URLs and SHA-256 checksums. For binary archives instead, add the TXTAR member `flatpak-binary/manifest.json.tmpl` (use the normal Go template data, including asset URLs and checksums). If assets are omitted, conventional Linux tar.gz assets are selected; unknown or duplicate architectures fail. For archives that omit an architecture in the filename, use explicit unique per-architecture globs, for example `"flatpak-assets": {"x86_64": "flutter_google_datastore-*-linux.zip"}`. This is an explicit architecture declaration, not an inference; native build and install tests must verify it. This is mutually exclusive with `asset` and `assets`. Use `.Version` and `.ReleaseDate` in AppStream release metadata; `.ReleaseDate` is the upstream published (or draft creation) UTC date. The rendered manifest must declare app-id, runtime, runtime-version, SDK and modules. AetherPak performs the native build or downloads the bundles itself.

See the [receiver guide](../receiver/#flatpak-with-aetherpak) for ownership, staging and publication.

## Flatpak example

Use `flatpak-binary/manifest.json.yaml.tmpl` as the source of the same JSON manifest that the receiver already accepts.

Split desktop entries, AppStream XML, scripts and patches into named TXTAR entries. Use `file` for literal contents and `renderFile` for a single Go-template resource rendered with the same release data. These helpers only read the archive, never the host filesystem. For example:

~~~text
-- flatpak-binary/manifest.json.yaml.tmpl --
app-id: io.github.owner.App
runtime: org.gnome.Platform
runtime-version: "50"
sdk: org.gnome.Sdk
command: app
modules:
  - name: app
    buildsystem: simple
    build-commands:
      - install -Dm755 app /app/bin/app
      - install -Dm644 app.metainfo.xml /app/share/metainfo/io.github.owner.App.metainfo.xml
    sources:
      - type: archive
        url: {{ json .Asset.URL }}
        sha256: {{ json .Asset.SHA256 }}
      - type: inline
        dest-filename: app.metainfo.xml
        contents: {{ renderFile "flatpak-binary/app.metainfo.xml.tmpl" | json }}
-- flatpak-binary/app.metainfo.xml.tmpl --
<component type="console-application">
  <id>io.github.owner.App</id>
  <name>App</name>
  <summary>Example application</summary>
  <metadata_license>CC0-1.0</metadata_license>
  <project_license>MIT</project_license>
  <releases><release version="{{ .Version }}" date="{{ .ReleaseDate }}"/></releases>
</component>
~~~

The final manifest is self-contained; the receiver need not fetch additional repository files. Native build and installation tests are still required.

## Template and generated-output licensing

The original built-in packaging templates and repository scaffolds under `defaults/`, including their copyrightable portions in previously and newly generated output, are available under the [MIT licence](https://github.com/arran4/pull-packager/blob/main/defaults/LICENSE). Pull Packager's Go implementation remains AGPL-3.0-only. This permission does not relicense third-party material, user-supplied templates, or packaged applications; preserve applicable notices and the actual application's licence metadata.
## Arch binary licence files

Default Arch binary recipes fetch the original licence text at the release tag, index its bytes with SHA-256 and install it in `/usr/share/licenses/$pkgname/`. Standard root filenames such as `LICENSE` and `COPYING` are detected automatically. Set `license-files` in the Arch target configuration to an explicit list of root filenames if multiple files or unusual names are needed. Missing or invalid files stop generation; a full custom recipe may manage its own sources instead. The binary template disables makepkg strip/debug processing to preserve the upstream binary and any supplied debug information. Source recipes have a different build policy.
