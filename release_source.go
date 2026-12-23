// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
)

var fullCommitSHA = regexp.MustCompile("^[0-9a-f]{40}$")

// ReleaseTagCommitSupplier resolves a tag to an immutable commit. An absent
// tag returns fs.ErrNotExist; API failures must never be treated as absence.
type ReleaseTagCommitSupplier interface {
	ReleaseTagCommit(ctx context.Context, repository, tag string) (string, error)
}

func releaseSourceRef(ctx context.Context, supplier Supplier, repo string, rel ReleaseInfo, commit string) (string, error) {
	if commit == "" {
		return rel.Tag, nil
	}
	if !rel.Draft || !fullCommitSHA.MatchString(commit) {
		return "", fmt.Errorf("source commit requires a draft release and a full lowercase commit SHA")
	}
	resolver, ok := supplier.(ReleaseTagCommitSupplier)
	if !ok {
		return "", fmt.Errorf("supplier cannot verify draft source commit")
	}
	tagged, err := resolver.ReleaseTagCommit(ctx, repo, rel.Tag)
	switch {
	case err == nil:
		if tagged != commit {
			return "", fmt.Errorf("source commit differs from release tag commit")
		}
	case errors.Is(err, fs.ErrNotExist):
		if rel.TargetCommitish != commit {
			return "", fmt.Errorf("draft without a tag must name the exact source commit as target_commitish; mutable targets are not accepted")
		}
	default:
		return "", fmt.Errorf("resolve release tag commit: %w", err)
	}
	return commit, nil
}

func sourceConfig(ctx context.Context, supplier Supplier, fsys fs.FS, repo, ref, config string, explicit bool) (map[string][]byte, error) {
	if !explicit {
		return load(fsys, config)
	}
	reader, ok := supplier.(FileSupplier)
	if !ok {
		return nil, fmt.Errorf("supplier cannot read source commit files")
	}
	if !fs.ValidPath(config) || config == "." || strings.Contains(config, "\\") {
		return nil, fmt.Errorf("invalid source config path")
	}
	raw, err := reader.ReadFile(ctx, repo, ref, config)
	if err != nil {
		return nil, fmt.Errorf("read config at source commit: %w", err)
	}
	return parseConfigArchive(raw)
}
