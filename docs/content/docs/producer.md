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

Omit targets to discover compatible binary targets automatically, or select them with the Action targets input. A binary recipe is distinct from a source recipe: use the target-binary.tmpl override for binaries. Gentoo source ebuild generation is explicit and requires an application-specific template. Experimental Debian and RPM source starters are described below. See the [configuration reference](../reference/) and [producer Action inputs](../reference/#producer-action-release).

## Experimental Debian and RPM source starters

These opt-in targets generate reviewable definitions for a simple, single-executable Go module, not finished native source packages. Existing binary releases and automatic binary target discovery are unchanged. No additional tokens or hosted build service accounts are needed. Add these members to the producer's existing TXTAR:

~~~text
-- debian-source-config.json --
{}
-- rpm-source-config.json --
{}
~~~

The generator uses the release tag, application metadata and the supplier's tagged source archive URL. It requires a Go module at that revision. The default Go package is `./cmd/NAME` when its main.go exists, otherwise the module root. Override `source-package`, `binary`, `source-url`, `build-dependencies` and `runtime-dependencies` in the target fragment as needed. The initial starter supports dotted numeric versions and lowercase package names only; it rejects binary asset selectors. Toolchain versions, dependencies, native flags, licensing and maintainer information must be reviewed. Builds use local Go and vendored modules with network fetching disabled; no dependencies are automatically vendored or translated to distro packages.

~~~text
-- debian-source-config.json --
{"source-package":"./cmd/mvcommon","build-dependencies":"debhelper-compat (= 13), golang-any"}
-- rpm-source-config.json --
{"source-package":"./cmd/mvcommon","build-dependencies":"golang"}
~~~

Override individual files with ordinary Go templates at `debian-source/debian/control.tmpl`, `debian-source/debian/rules.tmpl`, `debian-source/debian/changelog.tmpl`, `debian-source/debian/copyright.tmpl`, `debian-source/debian/source/format.tmpl` or `rpm-source/package.spec.tmpl`. The last is rendered to NAME.spec. All outputs are inside separate experimental TXTAR assets. TXTAR does not preserve file permissions.

### From a reviewed starter to a native source package

Debian: obtain the source archive for the exact tag, verify its provenance and hash, name the original archive NAME_VERSION.orig.tar.gz and extract it to NAME-VERSION. Extract the Debian starter into that tree, make debian/rules executable, replace all REVIEW placeholders (including copyright and maintainer), set the intended suite and package revision, and confirm the Go toolchain and build dependencies exist in the target distribution.

~~~sh
chmod +x debian/rules
dpkg-buildpackage -S -us -uc
~~~

This produces a source control file (.dsc), Debian packaging archive and source .changes metadata referencing the original tarball. Build in a clean target environment with sbuild and inspect with Lintian before considering publication. PPA uploads require a target Ubuntu series, an authorised signing identity and signed source changes; a local unsigned build is not an upload.

RPM: place the exact source archive in SOURCES as NAME-VERSION.tar.gz and the reviewed spec in SPECS. Ensure the archive extracts into the directory expected by %autosetup, adjust the license path and distribution-specific build requirements, then run:

~~~sh
rpmbuild -bs SPECS/NAME.spec
~~~

Use the normal RPM topdir layout (for example, ~/rpmbuild), or explicitly set _topdir to your staging directory. Inspect the resulting .src.rpm with rpmlint and rebuild with mock for the intended distribution before considering publication. Review official Fedora Go macros and build flags for Fedora submissions. OBS accepts specs and Debian source definitions, while Copr accepts SRPMs or configured source methods; neither makes a package automatically acceptable to the official distro.

The current producer generates **definitions only**; it does not run these commands, create native source packages, sign, upload to external services, create a receiver or fetch arbitrary source archives. Flutter source packaging needs a distinct SDK/engine, offline Pub dependency and native plugin strategy; CMake is future work. Keep existing binary packaging for these applications.

Further reading: [Debian Go packaging](https://go-team.pages.debian.net/packaging.html), [Debian Policy](https://www.debian.org/doc/debian-policy/ch-source.html), [Launchpad PPA builds](https://ubuntu.com/docs/launchpad/user/how-to/packaging/build-deb-packages-in-launchpad/), [Fedora packaging guidelines](https://docs.fedoraproject.org/en-US/packaging-guidelines/), [OBS supported formats](https://openbuildservice.org/help/manuals/obs-user-guide/cha-obs-package-formats), [OBS source services](https://openbuildservice.org/help/manuals/obs-user-guide/cha-obs-source-services.html), [Copr documentation](https://docs.pagure.org/copr.copr/).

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

**Did you know?** A target-specific TXTAR configuration member can opt in to a target and override common settings without duplicating all metadata. See the [configuration reference](../reference/) for precedence and reset semantics.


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
