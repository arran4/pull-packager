---
title: Troubleshooting and safety
weight: 50
---

- No candidate: check the latest stable release contains pull-packager-index.json and that the requested target is present.
- Ambiguous asset: set asset or assets explicitly. A filename is not proof of platform compatibility.
- Checksum mismatch: stop. Check the immutable upstream asset and index. Do not bypass verification.
- Output already exists: choose a new candidate directory.
- Private repositories: check authorization; the default repository token cannot read arbitrary private upstreams.
- Invalid package: customize the template and test on the native package manager. A rendered file is not necessarily installable.

The release index identifies the repository, tag, target, logical destination and file hash. Pull checks identity and rejects collisions and unsafe paths. Only list trusted upstreams. Review package scripts before executing them.

Report reproducible failures at [GitHub Issues](https://github.com/arran4/pull-packager/issues).
