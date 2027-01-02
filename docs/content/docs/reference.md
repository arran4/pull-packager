---
title: Configuration and reference
weight: 40
---

The default configuration version is 1. The producer JSON overrides embedded defaults. The TXTAR preamble is human-readable documentation.

## Producer configuration

| Key | Meaning |
| --- | --- |
| name, description, homepage, license | Metadata; inferred from GitHub when omitted. An explicit license takes precedence; otherwise query the source forge at the release tag, then inspect a recognizable license file. Unknown licenses are not guessed. |
| targets | Map of target variants; omit for automatic compatible binary targets |
| version | Configuration schema version (1), not application version |

Target metadata fields name, description, homepage and license override the corresponding global values only when supplied. An omitted or empty field inherits the global value. The executable name remains independent (binary). Target keys: id, asset (one exact release asset name), assets (selected names), type, binary (executable name), filename, category. The application version comes from the release tag.

For non-Flatpak binary targets, `platform-assets` can explicitly map `windows/x86_64`, `windows/aarch64`, `macos/x86_64`, `macos/aarch64`, `linux/x86_64` or `linux/aarch64` to a filename glob, subject to the target's supported operating systems. For example, `"platform-assets": {"windows/x86_64": "*-windows-setup.exe"}` selects a changing Windows installer filename. Each selector must match exactly one asset; conflicting detected OS/architecture, reused assets and unsupported architectures are rejected. It is mutually exclusive with `asset`, `assets` and `flatpak-assets`. The declaration supplies missing filename metadata, not proof of the executable's architecture or installation behavior. GUI or installer assets require an appropriate custom recipe and native verification; the CLI archive starters do not become GUI installers simply by selecting an asset.

Target names can use an explicit build-kind suffix: cask-binary, scoop-binary, arch-binary, nix-binary, winget-binary or homebrew-binary. An unsuffixed key defaults to binary; type may also be specified explicitly. Do not configure two aliases for the same variant. Gentoo ebuild source and binary variants require explicit selection and a category. A source variant requires the application-specific TXTAR member ebuild-source/ebuild.tmpl; its source-url can override the supplier's tagged archive URL, or select an exact source release asset. Binary uses the -bin package name by default. The generated ebuild is staged only: Manifest reconciliation and revision handling are required before overlay publication. Flatpak bundle transport is explicit opt-in. Other source packaging is not supported yet. Package names follow each ecosystem's rules, not the variant key.

Override a starter with the matching target-binary.tmpl member in TXTAR. Older target.tmpl overrides are accepted for binary targets. The specific template takes precedence. Virtual TXTAR paths such as cask-binary/NAME.rb.tmpl and winget-binary/installer.yaml.tmpl take precedence over legacy flat names. WinGet supports winget-binary/version.yaml.tmpl, winget-binary/installer.yaml.tmpl and winget-binary/locale.en-US.yaml.tmpl. See the [embedded templates](https://github.com/arran4/pull-packager/tree/main/defaults).

## Nix package metadata and overrides

The built-in Nix recipes declare application metadata from the release configuration. The application licence is inferred from the tagged repository when omitted; a target-specific `license` overrides the global value. It is interpreted as an SPDX identifier and resolved using Nixpkgs' licence library. It is not the licence of the packaging template. For compound SPDX expressions or other licence representations that cannot be mapped unambiguously, use a custom Nix TXTAR template to express the correct Nix licence metadata; never substitute a convenient unrelated licence.

Source provenance describes how installed contents were produced. Built-in binary recipes default to `lib.sourceTypes.binaryNativeCode`, regardless of the source language. Optional `nix-source-provenance` replaces that default with a nonempty list of Nixpkgs source-type names: `fromSource`, `binaryNativeCode`, `binaryBytecode`, `binaryFirmware`, and `obfuscatedCode`. Unknown or repeated names are rejected. Use an override only when the actual contents justify it. For mixed packages include all applicable types. A custom Nix template may use the same helper or supply its own metadata.

By default, supported platforms come from selected release assets. Optional `nix-broken` (boolean) marks a known failure everywhere; alternatively, `nix-broken-platforms` lists specific supported Nix systems such as `aarch64-linux`. The two settings are mutually exclusive. Unsupported or duplicate systems are rejected. Broken is not equivalent to unsupported. Never set broken automatically merely because a candidate failed.

~~~json
{
  "targets": {
    "nix": {
      "license": "GPL-3.0-only",
      "nix-source-provenance": ["binaryNativeCode"],
      "nix-broken-platforms": ["aarch64-linux"]
    }
  }
}
~~~

Omit all these fields when normal inference is correct. Target profiles and the existing TXTAR template override mechanisms remain available. A marked broken candidate cannot be automatically accepted by native receiver verification.

## Native runtime dependencies

Each binary target can declare additive native runtime dependencies in `config.json`, for example `"arch": {"dependencies": ["github-cli"]}` and `"scoop": {"dependencies": ["gh"]}`. Names are ecosystem-specific; no automatic translation is performed. Built-in Cask, Homebrew formula, Arch, Nix, Scoop, WinGet and Chocolatey binary templates emit native dependency declarations. The Nix starter wraps the installed executable with a PATH containing the named packages. Nix names must be simple package attributes. Gentoo appends unversioned category/package atoms to the existing `runtime-dependencies` expression. Use the latter for versioned or conditional Gentoo expressions. Custom templates own their dependency handling and can use `.Target.Dependencies` (Gentoo also exposes the effective `.Target.RuntimeDependencies`). Flatpak runtime dependencies are not supported by this field. Omitting this field keeps the starter defaults. It cannot replace or remove dependencies.

## Gentoo binary starter

The shared Gentoo renderer derives unstable keywords from selected Linux release archives using the filename decoder's Gentoo architecture vocabulary. Select assets explicitly when several archives target the same architecture. Override `keywords` to choose stable keywords only when the corresponding selected architectures are supported; the list must cover the selected architectures exactly.

Optional target fields: `slot` (default `0`), `eapi` (currently `8`), `restrict` (default `strip test`, empty string disables restrictions), `iuse`, `build-dependencies` (BDEPEND), `compile-dependencies` (DEPEND), and `runtime-dependencies` (RDEPEND). Installation lists `dobin`, `dosbin`, `dodoc`, and `doman` use archive-relative paths; omit `dobin` to install the configured binary, or set it to an empty list to disable that default. For more complex build/install phases, supply a custom template. Native Gentoo license expressions can be set per target; automatic SPDX conversion uses a deliberately finite embedded mapping and refuses unknown expressions. The shared renderer uses literal supplier URLs and versioned distfile names (it preserves release asset names that already contain the version). Existing custom templates retain their naming policy. The producer emits the ebuild. See the [consumer guide](../receiver/#stage-a-gentoo-overlay-update) for overlay package ownership, revisions, Manifests and verified review PRs.

### When to provide an ebuild

Additional binary installation fields use the shared planner: `dodir` is a list of absolute package directories, and `dosym`, `doins`, `doexe`, `doconfd`, `doenvd`, `doheader`, `doinitd`, and `systemd` are lists of objects with `src`, `dst`, and optional `use` and `archs` guards. For archive-backed operations, `src` must be present in the selected archive(s), relative to `archive-wrapper`; `dst` is a normalized absolute package path. Gentoo fixed-directory helpers require their native installation directory (for example, `/etc/conf.d` for `doconfd`); use a separate `doexe` item for an explicit executable destination. To replace rather than supplement the default binary installation, set `dobin` to an empty list. For `dosym`, both paths are literal absolute paths (the source is the link target, not an archive member). Systemd files are placed directly using the shared renderer's `doins` path rather than inheriting the systemd eclass, so the recipe remains compatible with the current statically verifiable receiver. Example:

```json
{
  "category": "app-misc",
  "dodir": ["/var/lib/example"],
  "dosym": [{"src": "/usr/bin/example", "dst": "/usr/bin/example-alias"}],
  "doins": [{"src": "example.conf", "dst": "/etc/example.conf"}],
  "systemd": [{"src": "example.service", "dst": "/usr/lib/systemd/system/example.service", "use": ["systemd"]}]
}
```

These fields apply to the default binary renderer; a custom template remains responsible for its own installation. Use a custom template if the shared renderer cannot express your install steps.

The starter covers Linux tar.gz archives with one selected archive per architecture, archive-relative installation paths and ordinary executable, documentation and manual-page installation. It does not compile the archive. The default uses the released shared publisher's bounded archive inspector and renderer. It requires the published size and SHA256 digest, verifies every selected executable against the architecture and checks documentation/manual member paths. Use the optional `archive-wrapper` to declare a shared wrapper directory; paths in install lists are relative to that wrapper. Explicit custom templates retain responsibility for archive layout and installation. Use a custom `ebuild-binary/ebuild.tmpl` when the archive needs bespoke install steps, unpacking or different destinations. Supply `ebuild-source/ebuild.tmpl` for source builds; there is no generic source recipe.

Binary overrides currently retain the same asset selection and static SRC_URI constraints as the starter. Overrides involving inherited eclasses, unsupported archive formats, multiple same-architecture archives, auxiliary files or non-authoritative source lists are not fully supported yet. A staged candidate is not proof that Portage can install every selected architecture.

To inspect or customize the ebuild, hydrate the ebuild template and add it as an explicit override in your producer TXTAR. This replaces the default renderer for that target.

## Action

Use the composite Action on Linux or macOS with an AMD64 or ARM64 runner when downloading a prebuilt executable. Windows CLI archives are available separately; the default Action installer does not support Windows. Check out the calling repository before generating, retrieving or publishing package files. GitHub-hosted runners supply Bash, Git, GitHub CLI (`gh`), `shasum`, `tar` and standard shell utilities; self-hosted runners must supply these tools. Go is installed by the Action only in source-build mode. Native package validation may require additional tools.

### Shared inputs and outputs

| Input | Default | Purpose |
| --- | --- | --- |
| `mode` | Required | Select one of `install`, `release`, `pull`, `publish` |
| `version` | Empty | Optional executable release override; otherwise numbered Action ref or latest stable release |
| `build-from-source` | `false` | Compile the Action revision instead of downloading an executable |
| `cache` | `true` | Cache Go modules and build outputs in source-build mode |

Every mode exposes the runner-local executable path as the `binary-path` step output. With step ID `packager`, reference it using `${{ steps.packager.outputs.binary-path }}`. The executable is not exported to PATH automatically and the output is not an artifact shared between jobs.

| Mode | Work performed | Other results |
| --- | --- | --- |
| `install` | Download and checksum-verify the executable, or build it from source | None |
| `release` | Generate package definitions and index for an existing application release | New output directory; optionally attach assets to an existing draft |
| `pull` | Retrieve and verify indexed package definitions from configured producers | New candidate directory; optionally publish changes |
| `publish` | Publish an existing staged candidate without pulling again | Review PR, commit, tag or release if files changed |

### Install Action (install) {#install-only-action}

Use when a later step needs to invoke the CLI directly. Only the shared inputs apply. Use `contents: read`.

~~~yaml
- uses: arran4/pull-packager@latest
  id: packager
  with:
    mode: install
- env:
    PULL_PACKAGER: ${{ steps.packager.outputs.binary-path }}
  run: '"$PULL_PACKAGER" hydrate config --kind producer'
~~~

This prints a starter producer configuration. No package generation, retrieval or publication runs in the Action itself.

### Producer Action (release)

Use in the application's release workflow after its binaries have been attached to a draft. See [producer setup](../producer/).

| Input | Default | Purpose |
| --- | --- | --- |
| `config` | `.pull-packaging.txtar` | Producer TXTAR configuration |
| `tag` | Current ref name | Existing producer release tag; pass explicitly when the workflow ref is not the release tag |
| `source-ref` | Empty | Optional branch, tag or SHA for a draft; must resolve to its Git tag or immutable draft target |
| `targets` | Empty | Optional comma-separated producer target variants; otherwise use configuration or automatic selection |
| `output` | `candidate` | New output directory |
| `upload` | `false` | Attach generated producer assets to an existing draft release |

~~~yaml
- uses: arran4/pull-packager@latest
  with:
    mode: release
    upload: 'true'
~~~

Use `contents: read` for generation without uploading; use `contents: write` for draft uploads. Publish the draft only after index upload succeeds.

### Producer verification (verify-release)

Optional read-only gate for GoReleaser builds contributing to one draft. Set `mode: verify-release`, `tag`, `config`, optional `source-ref` (a branch, tag or SHA resolving to the intended immutable commit), and `evidence` (default `evidence`). With `indexed: 'true'`, set `output` to the locally generated expected candidate directory. The CLI command is `pull-packager verify-release --tag TAG --evidence DIRECTORY`; use `--indexed --candidate DIRECTORY` for the indexed gate. This does not upload or publish a release.

The producer TXTAR may contain `release-verification.json` declaring invocations:

~~~json
{
  "invocations": [
    {
      "id": "linux",
      "config": ".goreleaser-linux.yml",
      "project": "example",
      "checksum": "checksums.txt",
      "runner-os": "linux",
      "required-assets": ["example_{version}_linux_amd64.tar.gz"]
    },
    {
      "id": "windows",
      "config": ".goreleaser-windows.yml",
      "project": "examplewin",
      "checksum": "checksums-win.txt",
      "runner-os": "windows",
      "required-assets": ["examplewin_{version}_windows_amd64.zip"]
    }
  ],
  "index-targets": ["cask"]
}
~~~

Each invocation's evidence directory (`evidence/linux`, `evidence/windows`) contains GoReleaser's `metadata.json`, `artifacts.json`, and its original checksum file. The declared configuration, metadata tag/commit/version/runner and checksum manifests must match the intended draft; all checksum-covered assets are hashed directly from the release. Required asset names support the literal `{version}` substitution. Supply every intended platform entry. The gate rejects release files without verified invocation or index ownership. Evidence contains no binaries, and can be passed between jobs with short retention (for example one day). Indexed verification compares the remote index to the expected generated candidate and verifies the uploaded file bytes. Keep the candidate from the generation job; an old indexed draft without its original evidence/candidate cannot be verified by this gate.

### Consumer Action (pull and publish)

Use in the receiving package repository. See [receiver setup](../receiver/) and [repository hydration](../repository/).

| Input | Applies to | Default | Purpose |
| --- | --- | --- | --- |
| `target` | Pull, publish | Empty (set explicitly) | Receiver ecosystem |
| `config` | Pull | `.pull-packaging.txtar` | Receiver TXTAR configuration |
| `output` | Pull, publish | `candidate` | New candidate directory for pull; existing candidate directory for publish |
| `publish-mode` | Pull, publish | `create-pr` | Publication behavior below |
| `pr-branch` | Publication | Empty | Override the review branch `pull-packager/<target>` |
| `verification-result` | Publication | Empty | Independent verification result: `success` or `failure`; explicit success is required for Gentoo and Flatpak commit |
| `verified-base` | Publication | Empty | Exact base commit SHA; required for Gentoo and Flatpak commit |
| `summary-template` | Publication | Empty | Optional Go text/template file for receiver PR and release summaries |

#### Pull (stage or publish)

~~~yaml
- uses: arran4/pull-packager@latest
  with:
    mode: pull
    target: homebrew
    publish-mode: stage
~~~

This stages verified Homebrew definitions for inspection without changing the checkout. Omit `publish-mode: stage` for the default review PR behavior.

#### Publish (previously staged candidate)

After independent verification, in a trusted publishing job check out the same default-branch base and restore the verified candidate directory. For example, to create or update an overlay review PR, pass the base SHA from the verification job (shown here as a job output):

~~~yaml
- uses: arran4/pull-packager@latest
  with:
    mode: publish
    target: ebuild
    publish-mode: create-pr
    verification-result: success
    verified-base: ${{ needs.verify.outputs.base }}
~~~

The Action does not fetch the candidate again. Publish uses the existing directory and skips the pull command. See the [receiver guide](../receiver/) for native testing and candidate transfer between jobs.

#### Publication modes and permissions

| `publish-mode` | Behavior | Minimum GitHub token permissions |
| --- | --- | --- |
| `stage` | Only retrieve with pull, or leave an existing candidate unchanged with publish | `contents: read` |
| `create-pr` | Create or update a review PR | `contents: write`, `pull-requests: write` |
| `commit` | Commit changes directly | `contents: write` |
| `create-tag` | Commit and create an update tag | `contents: write` |
| `create-release` | Commit and create an update release | `contents: write` |

Homebrew, Scoop, Arch, Nix, WinGet and Chocolatey support these modes. Gentoo (`ebuild`) requires a separate staged verification followed by `mode: publish`, `publish-mode: create-pr`, `verification-result: success` and matching `verified-base`. Flatpak permits a review PR or a separately verified commit (requiring `mode: publish`, explicit success and matching base); it needs its own AetherPak publication pipeline. A failed verification may only be published as a review PR where supported, not as direct publication.

The Action uses the calling job's GitHub token. Publication requires a clean default-branch checkout and checkout credentials. The repository must allow Actions to create PRs for review mode. Branch protection, rulesets and ecosystem restrictions still apply. Keep native tests and untrusted recipe execution in separate read-only jobs; do not give those jobs publishing credentials. No changed files means no publication.

### Version selection

The standard Action reference is `arran4/pull-packager@latest`, a moving tag updated after verified stable publication. Omit the executable version input for normal use. The ref-aware installer follows a numbered Action release automatically; branches and other refs default to the latest stable executable unless explicitly overridden. Older Action releases (through v0.1.13) require both refs for exact reproduction. For example:

~~~yaml
- uses: arran4/pull-packager@v0.1.3
  with:
    version: v0.1.3
    mode: pull
    target: homebrew
    publish-mode: stage
~~~

Use a release that contains the matching archives and checksums. Source-build mode instead compiles the checked-out Action revision and does not download the numbered executable. See the [read-only quick start](../getting-started/) for the complete workflow.

## Hydration

~~~sh
pull-packager hydrate config --kind producer
pull-packager hydrate config --kind receiver
pull-packager hydrate config --kind defaults
pull-packager hydrate package --target cask-binary
pull-packager hydrate package --target ebuild-binary
~~~

## Target support

| Target | Package kind |
| --- | --- |
| Homebrew cask, Scoop | Binary archives; tested self-package |
| Homebrew formula, Arch, Nix, WinGet | Binary starter templates; native validation required |
| Flatpak | Existing native bundle transport |
| Chocolatey | Checked Windows ZIP install recipes |
| Gentoo source/binary | Explicit ebuild generation, staged overlay updates, and verified review PRs; inherited eclasses require a separate update path |

For exported Go symbols see [pkg.go.dev](https://pkg.go.dev/github.com/arran4/pull-packager).

The built-in Chocolatey nuspec starter uses `{{ nuspec . }}` to render a typed XML document. Custom templates can call the same function or retain their own XML structure using the existing `xml` escaping helper.

### Gentoo binary installation directory

Ordinary binary and source applications use `/usr/bin`. Do not set a different directory solely because the executable was downloaded rather than compiled. An exceptional binary package may set `"bindir": "/opt/bin"` to preserve an established installation path. The override only affects the selected ordinary executable(s), not `dosbin`, source builds or other ecosystems.

For a more complex layout, start with the embedded template using `pull-packager hydrate package --target ebuild-binary`. Add the customized template to the producer TXTAR as `ebuild-binary/ebuild.tmpl`, retaining its metadata and source URI logic. For example, replace its install phase for an application that genuinely requires a dedicated directory:

~~~bash
src_install() {
    exeinto /opt/example/bin
    doexe example
    dosym /opt/example/bin/example /usr/bin/example
}
~~~

This is an application-specific example, not an inferred policy. Verify the actual archive layout, required files, service paths, ownership and executable invocation before publication. No automatic migration of existing installed packages is implied.

### Target-specific configuration

Keep common application metadata in `config.json`. A TXTAR entry such as `arch-config.json`, `ebuild-config.json` or `ebuild-source-config.json` opts in to that target and overlays its settings in the common targets map. For example:

~~~text
-- config.json --
{"name":"example"}
-- ebuild-config.json --
{"category":"app-misc"}
-- arch-config.json --
{"dependencies":["git"]}
~~~

Omitted fields inherit; explicit values replace the whole field (including lists or maps); null resets the value so normal defaults apply, while an empty list remains explicit where the target supports it. Target aliases refer to one canonical variant. If the common targets map is omitted or empty, ordinary compatible targets are still discovered automatically in addition to the explicit fragments. A nonempty common map limits selection to its entries plus explicit fragments. CLI target selection takes precedence. Set the complete list to add or remove entries.

### Gentoo ARM variant preference

For Gentoo binary targets only, a single ARM32 archive is selected automatically. Multiple ARM32 archives are an error unless an explicit GOARM variant (`armv5`, `armv6`, or `armv7`) is selected. Set `"arm-variant": "armv7"` on an ebuild binary target to choose an available variant matching your overlay policy, or `"arm-variant": "ignore"` to deliberately omit ARM32 assets (ARM64 and other architectures remain eligible). This option cannot be combined with explicit asset selection. Distinct archive families remain ambiguous and require explicit assets. ARM64 is independent. The archive verifier checks ELF architecture, not the exact instruction-set baseline. Other ecosystems have their own architecture and ABI policies.

### Shared target groups (legacy)

For new configurations prefer named profiles below. Existing target groups remain supported; do not combine the two mechanisms.

Use `target-groups` in `config.json` to share defaults across explicitly selected targets without template variables or OS inference. For example:

```json
{
  "name": "mlocate_explorer",
  "license": "BSD-3-Clause",
  "target-groups": [
    {
      "targets": ["scoop", "winget", "chocolatey"],
      "defaults": {
        "name": "mlocate Explorer",
        "description": "Browse and search mlocate databases",
        "binary": "mlocate_explorer",
        "platform-assets": {"windows/x86_64": "mlocate_explorer-windows.zip"}
      }
    }
  ],
  "targets": {
    "scoop": {"id": "mlocate-explorer"},
    "winget": {"id": "arran4.mlocate-explorer"},
    "chocolatey": {"id": "mlocate-explorer"}
  }
}
```

Group membership explicitly enables its targets and disables automatic target selection. The ordinary `targets` map may add other targets (e.g. Flatpak). Group defaults are overridden by `targets` entries, then by target-specific TXTAR fragments. A field is replaced as a whole: omitted inherits; null clears; empty arrays/maps replace. Canonical aliases cannot belong to more than one group. Unknown default fields and targets are rejected. CLI selection remains authoritative. This is declarative config inheritance, not an executable template language; no release-tool-specific assumptions are made.


### Named configuration profiles

Profiles define reusable target defaults without enabling targets. Each target opts in with a single `extends` name.

```json
{
  "name": "mlocate_explorer",
  "profiles": {
    "windows": {
      "id": "mlocate-explorer",
      "binary": "mlocate_explorer",
      "platform-assets": {"windows/x86_64": "mlocate_explorer-windows.zip"}
    }
  },
  "targets": {
    "scoop": {"extends": "windows"},
    "winget": {"extends": "windows", "id": "arran4.mlocate-explorer"},
    "chocolatey": {"extends": "windows"}
  }
}
```

Alternatively define the same profile in a TXTAR member named `profiles/windows.json` (the member contains only the profile object). A target fragment such as `scoop-config.json` can also specify `{"extends":"windows"}`. The fragment may select a different profile; explicit target fields override the selected profile, and explicit fragment fields override target fields. Arrays and maps replace whole fields, including empty and null. Profiles cannot extend other profiles or set the target type. Duplicate names across inline and TXTAR definitions, unknown profiles and unknown profile fields are errors. Legacy target groups remain supported separately.

### Desktop application bundles

Set `bundle` explicitly on a binary target when the archive is a complete desktop application rather than a standalone executable.

- Cask: `"bundle":{"app":"Example.app"}` selects a macOS application from a DMG, instead of installing a CLI symlink. Declare the actual supported architecture in platform-assets.
- Arch and Nix: `"bundle":{"desktop-id":"org.example.App","icon":"assets/icon.png","categories":"Utility;"}` preserves the full archive directory containing the named binary, generates a desktop launcher and installs a PNG icon. The icon path is relative to the executable's directory. The archive must be ZIP or tar.gz. Declare native dependencies for the ecosystem. Nix uses autoPatchelf for store paths and supports `"gtk":true` for GTK application wrapping.

These are generic bundle recipes, not proof of binary ABI compatibility. Verify the archive layout and native installation separately before publication. Existing non-bundle recipes are unchanged.

### Gentoo producer identity

A generated ebuild header includes a reserved comment of the form
`# pull-packager-ebuild: v1 owner/repository category/package`. Pull Packager
writes this comment even for a custom template; the template must not emit it.
The receiver reads it as data and checks it against the verified release index,
the package path, and the source repository selected by the receiver.

The compact generated header uses the trusted internal template in the
embedded defaults collection. It is not a producer-overridable package body
or an exported hydration template. For example:

```sh
# SPDX-License-Identifier: MIT
# Generated by: github.com/arran4/pull-packager@v0.1.20
# pull-packager-ebuild: v1 owner/app app-misc/app-bin
# Upstream release: v1.2.3
# Workflow: .github/workflows/release.yml
EAPI=8
```

The generator identifies its released version or its known source-build
commit. A modified checkout is explicitly marked and its commit is the base,
not an exact claim about modified bytes. An unavailable generator identity is
reported instead of guessed. The producer repository already appears in the
ownership marker and is not repeated. An exact source commit is included only
when a validated explicit source-ref is used. The workflow path is relative to
that producer (or repository-qualified for a different workflow repository);
a verified independent workflow revision is appended when available. The
workflow revision is not evidence of the release source commit. A selected
custom template path is recorded; the default renderer is an implementation
detail; its redundant banner is replaced, not added to the generated header.
Existing SPDX comments remain first; no licensing statement is invented when
a renderer does not supply one. Custom templates must not emit
the reserved header labels themselves. No timestamps, run IDs, tokens or
local paths are included.

The recipient overlay and workflow are normally unknown when the producer
generates the recipe. Pull Packager intentionally does not rewrite the indexed
ebuild after download: its exact bytes underpin the release checksum,
Manifest and md5-cache verification. The verified overlay base and, when
available, the receiving repository and publication workflow path/commit are
recorded in the resulting review PR and Git commit message instead.

For source-only configuration, list trusted repositories in `sources.txt`.
New packages require a self-describing ebuild. Existing packages also require a
matching GitHub upstream in `metadata.xml` or a previously accepted ebuild
with that producer identity. Older indexed releases without the comment can
update a package with established overlay ownership; they cannot claim a new
package in source-only mode. Mismatched or conflicting claims fail closed.
An explicit `gentoo-packages.txt` is still supported for legacy rollout. A
candidate with provenance must match the producer and index even in map mode.
