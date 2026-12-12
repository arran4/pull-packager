# Receiver publication

Pull Packager opens a pull request by default. Select a different publication mode only for a trusted receiver running on its default branch.

| publish-mode | Effect when packages differ |
| --- | --- |
| stage | No Git changes (explicit opt-in) |
| commit | Commit and push |
| create-pr | Push a candidate branch and open a PR; never merge |
| create-tag | Commit and push, create a package-update tag |
| create-release | Commit and push, create a release with change notes |

The latter two use a commit-derived package update tag rather than the upstream application's version. A run with no changes does not create a notification. Use repository-local contents: write (and pull-requests: write for create-pr). Enable Actions permission to create PRs if required. Checked-out Git credentials are required for push modes.

For independent validation, run mode: pull and publish-mode: stage with read-only permissions, validate candidate files in separate jobs, then download the candidate artifact into a write-authorized job and run mode: publish with publish-mode: create-release. Do not execute downloaded package scripts in the publishing job. Flatpak OSTree publication remains separate. Gentoo supports review PRs after independent Portage verification and requires the verified base SHA. Partial failures after a Git push require manual recovery; no automatic merge or force-push.
