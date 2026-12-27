---
title: Unpack a Gentoo overlay bundle
---

A Gentoo overlay bundle contains ebuilds and their auxiliary files, not the
source tarballs or binaries those recipes reference. The default text archive
is `gentoo-overlay.txtar`; some producers may provide `gentoo-overlay.tar.gz`.
The command adds local files from a bundle you have already obtained; it does
not fetch the release or verify its publisher. Existing individual ebuild
assets remain separate and are not accepted as archives by this command.

Compare the archive checksum with a trusted external release index before
opening it. If the index is signed, verify the signature using a key or
identity you obtained separately. A locally generated checksum or a Gentoo
Manifest does not authenticate the bundle. You can read TXTAR in a text
editor or inspect a compressed bundle with `tar -tzf gentoo-overlay.tar.gz`.
GNU tar does not read TXTAR. Eclasses, existing package metadata, Manifest,
and cache files are not accepted by this unpack command.

Build a Pull Packager version containing these commands, for example from
the reviewed source checkout with `go install ./cmd/pull-packager`. Check
your release's help before assuming these commands are available.

Preview an existing overlay, then rerun with `--apply` to add only absent
files. The full candidate is preflighted; differing destination bytes stop
the operation before any writes. Identical files are no-ops. Work in a
quiescent checkout without concurrent edits. Apply does not update package
metadata, repository settings, Manifest or cache.

```sh
pull-packager unpack gentoo-overlay --bundle gentoo-overlay.txtar --output /path/to/overlay
pull-packager unpack gentoo-overlay --bundle gentoo-overlay.txtar --output /path/to/overlay --apply
```

For the compressed variant pass `--format tar.gz`. For a standalone repository,
make an empty directory, then explicitly initialize it before unpacking:

```sh
mkdir example-overlay
pull-packager bootstrap gentoo-overlay --output example-overlay --name example-overlay --masters gentoo
pull-packager bootstrap gentoo-overlay --output example-overlay --name example-overlay --masters gentoo --apply
pull-packager unpack gentoo-overlay --bundle gentoo-overlay.txtar --output example-overlay --apply
```

Review and install a `/etc/portage/repos.conf/example-overlay.conf` entry
with section `[example-overlay]`, `location = /absolute/path/to/example-overlay`,
and `masters = gentoo`; adjust masters to match the configured repository.
Generate and verify manifests with native `ebuild /absolute/path/to/package.ebuild manifest`
for each bundled package and run `pkgcheck scan` against the overlay.
If the repository declares `md5-dict`, use
`egencache --repo=example-overlay --update` after repository configuration.
Check package selection with `emerge --pretend category/package::example-overlay`
before installing. The CLI does not run these native commands or edit Portage's
configuration. If you use a new category missing from your masters, add it
to the standalone overlay's `profiles/categories` before native validation.
