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
    "cask": {"type":"binary"},
    "scoop": {"type":"binary"}
  }
}
~~~

For v0.0.1, use archive names with OS and architecture such as my-app_1.0.0_linux_amd64.tar.gz and my-app_1.0.0_windows_amd64.zip. The binary templates assume the executable is at the archive root. Provide explicit asset names or custom templates for other layouts.

~~~yaml
- uses: arran4/pull-packager@v0.0.1
  with:
    mode: release
    tag: v1.0.0
    upload: 'true'
~~~

Grant contents: write only to the publishing job. Publish the draft only after the package index exists. The index is uploaded last; receivers ignore releases without it. Do not overwrite previously published assets. The producer need not know the destination repositories.
