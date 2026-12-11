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

Use archive names with OS and architecture such as my-app_1.0.0_linux_amd64.tar.gz and my-app_1.0.0_windows_amd64.zip. The binary templates assume the executable is at the archive root. Provide explicit asset names or custom templates for other layouts.

~~~yaml
- uses: arran4/pull-packager@latest
  with:
    mode: release
    upload: 'true'
~~~

This example assumes a tag-triggered workflow: the application release tag defaults to `GITHUB_REF_NAME`. If your workflow creates a release from a branch, pass the actual release tag with `tag` (for example, the release step's output). Grant contents: write only to the publishing job. Publish the draft only after the package index exists. The index is uploaded last; receivers ignore releases without it. Do not overwrite previously published assets. The producer need not know the destination repositories.

Omit targets to discover compatible binary targets automatically, or select them with the Action targets input. A binary recipe is distinct from a source recipe: use the target-binary.tmpl override for binaries. Generic source packaging is not yet available; Gentoo source ebuild generation is explicit and requires an application-specific template. See the [configuration reference](../reference/).

## Readable Flatpak manifest templates

Use either `flatpak-binary/manifest.json.tmpl` (existing JSON) or `flatpak-binary/manifest.json.yaml.tmpl` (render YAML, then convert to JSON). Do not supply both. Output remains the same JSON release asset and receiver path. Quote runtime versions as strings. JSON-quoted template values are also valid YAML scalars.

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
