---
title: Gentoo overlay bundle format groundwork
---

This is an internal format foundation for issue #251. No existing release
workflow emits or consumes bundles yet. An individually indexed ebuild
continues working as before. No new signing mechanism is implemented.

Schema 1 supports `gentoo-overlay.txtar` and optional
`gentoo-overlay.tar.gz`. A future index entry must bind bytes, size, schema,
format, producer, release and the package identities. A checksum provided
inside an archive does not authenticate the archive; verify checksums from an
independently trusted index, optionally authenticated by an external signature
or attestation. Neither a filename nor a documentation preamble grants trust.

Allowed paths are overlay-relative ebuilds, auxiliary files under their
package's `files/` directory, and explicitly enabled eclasses. Eclasses are
off by default. A future receiver must independently enforce ownership and
adoption. The transport forbids generated Manifest/cache, metadata.xml and
repository-wide configuration. Receiver-proposed metadata is separate.
TXTAR is for representable UTF-8 text only. Select tar.gz for binary content,
missing final newlines or marker-like file lines. Inspect tar.gz with
`tar -tzf gentoo-overlay.tar.gz`; do not use tar to read TXTAR.

The preamble is generated from a separate Go text template and cannot add
members. It can be omitted. For tar.gz it is a reserved transport member stripped from the overlay
file list before additive placement. No instructions in either encoding are executable.

The internal preview API reports only absent files and rejects any conflict
before returning a plan; identical content is a no-op. It does not write.
Standalone identity/bootstrap files are planned separately. The unpack CLI,
application of that plan, producer settings, index wiring, and native
Manifest/cache/Portage validation are future work, not release features.
