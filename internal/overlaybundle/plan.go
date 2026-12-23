// SPDX-License-Identifier: AGPL-3.0-only

package overlaybundle

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// PlanAdditions previews a whole additive operation before any write.
// The caller must stage and apply these additions separately.
func PlanAdditions(base fs.FS, files []File, eclass bool) ([]File, error) {
	sorted, err := validate(files, eclass)
	if err != nil {
		return nil, err
	}
	var additions []File
	for _, f := range sorted {
		parts := strings.Split(path.Dir(f.Path), "/")
		for i := range parts {
			dir := strings.Join(parts[:i+1], "/")
			info, err := fs.Lstat(base, dir)
			if errors.Is(err, fs.ErrNotExist) {
				break
			}
			if err != nil {
				return nil, err
			}
			if !info.IsDir() {
				return nil, fmt.Errorf("overlay directory conflict at %q", dir)
			}
		}
		info, err := fs.Lstat(base, f.Path)
		if errors.Is(err, fs.ErrNotExist) {
			additions = append(additions, f)
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("overlay file conflict at %q", f.Path)
		}
		if info.Size() != int64(len(f.Data)) {
			return nil, fmt.Errorf("overlay content conflict at %q", f.Path)
		}
		old, err := fs.ReadFile(base, f.Path)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(old, f.Data) {
			return nil, fmt.Errorf("overlay content conflict at %q", f.Path)
		}
	}
	return additions, nil
}

// BootstrapFiles produces minimal standalone repository files for a new
// overlay. They are deliberately outside the transport allowlist.
func BootstrapFiles(name string, masters []string) ([]File, error) {
	seen := map[string]bool{name: true}
	if !component.MatchString(name) {
		return nil, fmt.Errorf("invalid overlay name %q", name)
	}
	for _, m := range masters {
		if !component.MatchString(m) || seen[m] {
			return nil, fmt.Errorf("invalid or duplicate overlay master %q", m)
		}
		seen[m] = true
	}
	return []File{
		{"metadata/layout.conf", []byte("masters = " + strings.Join(masters, " ") + "\nthin-manifests = true\n")},
		{"profiles/repo_name", []byte(name + "\n")},
	}, nil
}
