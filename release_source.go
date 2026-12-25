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

// ReleaseSourceRefSupplier resolves the explicitly selected source and the
// release tag to immutable commits. An absent tag returns fs.ErrNotExist;
// API failures must never be treated as absence.
type ReleaseSourceRefSupplier interface {
	ResolveSourceRef(ctx context.Context, repository, ref string) (string, error)
	ReleaseTagCommit(ctx context.Context, repository, tag string) (string, error)
}

func releaseSourceRef(ctx context.Context, supplier Supplier, repo string, rel ReleaseInfo, ref string) (string, error) {
	if ref == "" {
		return rel.Tag, nil
	}
	if !rel.Draft {
		return "", fmt.Errorf("source-ref requires a draft release")
	}
	resolver, ok := supplier.(ReleaseSourceRefSupplier)
	if !ok {
		return "", fmt.Errorf("supplier cannot resolve draft source ref")
	}
	commit, err := resolver.ResolveSourceRef(ctx, repo, ref)
	if err != nil {
		return "", fmt.Errorf("resolve source ref: %w", err)
	}
	if !fullCommitSHA.MatchString(commit) {
		return "", fmt.Errorf("source ref did not resolve to a full commit SHA")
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
