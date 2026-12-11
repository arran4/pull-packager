// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

// Supplier provides the release inventory and asset bytes. The repository identifier
// is interpreted by the supplier; the packaging engine does not assume a forge API.
type Supplier interface {
	Release(ctx context.Context, repository, tag string) (ReleaseInfo, error)
	Download(ctx context.Context, repository, tag, asset string, out io.Writer) error
}

// AssetUploader is optional: read-only suppliers need not publish releases.
type AssetUploader interface {
	Upload(ctx context.Context, repository, tag, filename string) error
}

type RepositoryMetadata struct {
	Name, Description, Homepage string
}

// MetadataSupplier is an optional repository metadata capability.
type MetadataSupplier interface {
	Metadata(ctx context.Context, repository string) (RepositoryMetadata, error)
}

// LicenseSupplier returns a recognized SPDX identifier for the requested revision.
// Return an empty string when no license is detected.
type LicenseSupplier interface {
	License(ctx context.Context, repository, ref string) (string, error)
}

// FileSupplier optionally provides source files at an immutable release revision.
// Missing files return fs.ErrNotExist.
type FileSupplier interface {
	ReadFile(ctx context.Context, repository, ref, filename string) ([]byte, error)
}

func resolveMetadata(ctx context.Context, supplier Supplier, repo string, c *Config) error {
	if c.Name != "" && c.Description != "" && c.Homepage != "" {
		return nil
	}
	if m, ok := supplier.(MetadataSupplier); ok {
		info, err := m.Metadata(ctx, repo)
		if err != nil {
			return err
		}
		if c.Name == "" {
			c.Name = info.Name
		}
		if c.Description == "" {
			c.Description = info.Description
		}
		if c.Homepage == "" {
			c.Homepage = info.Homepage
		}
	}
	if c.Name == "" {
		c.Name = path.Base(repo)
	}
	return nil
}

func knownLicense(value string) string {
	value = strings.TrimSpace(value)
	switch value {
	case "", "NOASSERTION", "OTHER", "NONE":
		return ""
	}
	return value
}

var spdxLine = regexp.MustCompile("(?m)^[ \t]*(?:# |// )?SPDX-License-Identifier:[ \t]*([A-Za-z0-9.+-]+(?:[ \t]+(?:AND|OR|WITH)[ \t]+[A-Za-z0-9.+-]+)*)[ \t]*$")

// detectLicense is deliberately conservative: a bare GPL/AGPL license text does
// not establish the project's only/or-later grant.
func detectLicense(b []byte) string {
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	if matches := spdxLine.FindAllStringSubmatch(text, -1); len(matches) == 1 {
		return knownLicense(matches[0][1])
	}
	if strings.Contains(text, "Permission is hereby granted, free of charge, to any person obtaining a copy") &&
		strings.Contains(text, "THE SOFTWARE IS PROVIDED \"AS IS\", WITHOUT WARRANTY OF ANY KIND") {
		return "MIT"
	}
	return ""
}

func resolveLicense(ctx context.Context, supplier Supplier, repo, ref string) (string, error) {
	if l, ok := supplier.(LicenseSupplier); ok {
		license, err := l.License(ctx, repo, ref)
		if err != nil {
			return "", err
		}
		if license = knownLicense(license); license != "" {
			return license, nil
		}
	}
	if f, ok := supplier.(FileSupplier); ok {
		for _, name := range []string{"LICENSE", "LICENSE.md", "LICENSE.txt", "COPYING", "COPYING.md", "COPYING.txt"} {
			b, err := f.ReadFile(ctx, repo, ref, name)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", fmt.Errorf("read license %s: %w", name, err)
			}
			if license := detectLicense(b); license != "" {
				return license, nil
			}
		}
	}
	return "", nil
}
