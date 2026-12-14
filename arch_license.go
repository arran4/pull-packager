// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
)

// archLicenseFiles retrieves exact source bytes from the release revision.
// A license identifier alone does not preserve project-specific copyright notices.
func archLicenseFiles(ctx context.Context, supplier Supplier, repository, ref string, names []string) ([][]byte, error) {
	reader, ok := supplier.(FileSupplier)
	if !ok {
		return nil, fmt.Errorf("supplier cannot read tagged license files; provide a custom Arch template")
	}
	explicit := len(names) > 0
	if !explicit {
		names = []string{"LICENSE", "LICENSE.md", "LICENSE.txt", "COPYING", "COPYING.md", "COPYING.txt", "LICENCE", "LICENCE.md", "LICENCE.txt"}
	}
	seen := map[string]bool{}
	var result [][]byte
	for _, name := range names {
		if !namePattern.MatchString(name) || seen[name] {
			return nil, fmt.Errorf("invalid or duplicate license filename %q", name)
		}
		seen[name] = true
		data, err := reader.ReadFile(ctx, repository, ref, name)
		if errors.Is(err, fs.ErrNotExist) && !explicit {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read tagged license %s: %w", name, err)
		}
		if len(bytes.TrimSpace(data)) == 0 || len(data) > 1<<20 || bytes.IndexByte(data, 0) >= 0 {
			return nil, fmt.Errorf("invalid license file %q", name)
		}
		result = append(result, data)
		if !explicit {
			break
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("no tagged license file found; configure license-files or a custom Arch template")
	}
	return result, nil
}
