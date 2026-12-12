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
## Review PR creation fails

If the receiver uses create-pr or the failed-verification fallback, GitHub Actions must be allowed to create pull requests. See the receiving repository's **Settings → Actions → General → Workflow permissions**. A normal successful direct publication does not need this permission.

When a PR creation attempt fails, Pull Packager can roll back a newly created review branch only when GitHub confirms no PR exists and the remote branch still points at the exact commit pushed by that attempt. If the API outcome is unknown or the branch changed, it leaves the branch alone. Inspect the workflow log and existing PR history before retrying. Never force-delete a review branch that may belong to someone else. An unrelated or unproven pre-existing branch is deliberately rejected; resolve its ownership manually or choose an explicitly authorised alternative review branch.

