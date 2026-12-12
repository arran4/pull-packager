// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"reflect"
	"slices"

	"gopkg.in/yaml.v3"
)

var goReleaserFiles = []string{".goreleaser.yaml", ".goreleaser.yml", "goreleaser.yaml", "goreleaser.yml"}

type goReleaserBuild struct {
	ID      string              `yaml:"id"`
	Binary  string              `yaml:"binary"`
	Skip    bool                `yaml:"skip"`
	Goos    []string            `yaml:"goos"`
	Goarch  []string            `yaml:"goarch"`
	Goarm   []string            `yaml:"goarm"`
	Targets []string            `yaml:"targets"`
	Ignore  []map[string]string `yaml:"ignore"`
}

type goReleaserArchive struct {
	ID           string      `yaml:"id"`
	NameTemplate string      `yaml:"name_template"`
	IDs          []string    `yaml:"ids"`
	Builds       []string    `yaml:"builds"`
	Files        []yaml.Node `yaml:"files"`
}

type goReleaserHints struct {
	Project  string              `yaml:"project_name"`
	Builds   []goReleaserBuild   `yaml:"builds"`
	Archives []goReleaserArchive `yaml:"archives"`
	NFPMS    []goReleaserNFPM    `yaml:"nfpms"`
}

// Read a release-tagged configuration rather than mutable default-branch data.
// Suppliers without source access can use the caller's injected checkout.
func readGoReleaserHints(ctx context.Context, supplier Supplier, fsys fs.FS, repo, tag string) (goReleaserHints, error) {
	var hints goReleaserHints
	var found string
	for _, filename := range goReleaserFiles {
		var data []byte
		var err error
		if reader, ok := supplier.(FileSupplier); ok {
			data, err = reader.ReadFile(ctx, repo, tag, filename)
		} else {
			data, err = fs.ReadFile(fsys, filename)
		}
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return hints, fmt.Errorf("read GoReleaser %s: %w", filename, err)
		}
		if found != "" {
			return hints, fmt.Errorf("ambiguous GoReleaser configuration: %s and %s", found, filename)
		}
		found = filename
		dec := yaml.NewDecoder(bytes.NewReader(data))
		if err := dec.Decode(&hints); err != nil {
			return hints, fmt.Errorf("parse GoReleaser %s: %w", filename, err)
		}
		var extra any
		if err := dec.Decode(&extra); err != io.EOF {
			return hints, fmt.Errorf("GoReleaser %s must contain one YAML document", filename)
		}
	}
	if hints.Project != "" && !namePattern.MatchString(hints.Project) {
		return hints, fmt.Errorf("unsupported dynamic GoReleaser project_name")
	}
	return hints, nil
}

func (h goReleaserHints) binaries(project string) ([]string, error) {
	if h.Project != "" {
		project = h.Project
	}
	if len(h.Builds) == 0 {
		return []string{project}, nil
	}
	if len(h.Archives) > 1 {
		return nil, fmt.Errorf("multiple GoReleaser archives require explicit binary and asset selection")
	}
	var selected []string
	if len(h.Archives) == 1 {
		a := h.Archives[0]
		if len(a.IDs) != 0 && len(a.Builds) != 0 {
			return nil, fmt.Errorf("ambiguous GoReleaser archive build selection")
		}
		selected = append(slices.Clone(a.IDs), a.Builds...)
	}
	var names []string
	var first *goReleaserBuild
	seenIDs := map[string]bool{}
	for _, build := range h.Builds {
		if build.Skip || (len(selected) != 0 && !slices.Contains(selected, build.ID)) {
			continue
		}
		if seenIDs[build.ID] && build.ID != "" {
			return nil, fmt.Errorf("duplicate GoReleaser build ID %q", build.ID)
		}
		seenIDs[build.ID] = true
		name := build.Binary
		if name == "" {
			name = project
		}
		if !namePattern.MatchString(name) || slices.Contains(names, name) {
			return nil, fmt.Errorf("ambiguous or dynamic GoReleaser binary %q; set explicit binary selection", name)
		}
		// Do not assume that different platform matrices put every binary
		// in every archive. Such releases need per-platform selection.
		if first != nil && (!reflect.DeepEqual(first.Goos, build.Goos) ||
			!reflect.DeepEqual(first.Goarch, build.Goarch) ||
			!reflect.DeepEqual(first.Goarm, build.Goarm) ||
			!reflect.DeepEqual(first.Targets, build.Targets) ||
			!reflect.DeepEqual(first.Ignore, build.Ignore)) {
			return nil, fmt.Errorf("GoReleaser builds have different platform matrices; set explicit binary selection")
		}
		first = &build
		names = append(names, name)
	}
	for _, id := range selected {
		if !seenIDs[id] {
			return nil, fmt.Errorf("GoReleaser archive references missing or skipped build %q", id)
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no declared GoReleaser binaries")
	}
	return names, nil
}

// BinaryNames preserves the existing single-binary template API while making
// co-packaged executables available to built-in templates.
func (t Target) BinaryNames() []string {
	if len(t.Binaries) != 0 {
		return t.Binaries
	}
	return []string{t.Binary}
}

func (t Target) WindowsBinaryNames() []string {
	names := t.BinaryNames()
	out := make([]string, 0, len(names))
	for _, name := range names {
		out = append(out, name+".exe")
	}
	return out
}

func (t Target) ScoopBinary() any {
	names := t.WindowsBinaryNames()
	if len(names) == 1 {
		return names[0]
	}
	return names
}

func resolveBinaries(h goReleaserHints, project string, cfg *Target) error {
	if cfg.Binary != "" && len(cfg.Binaries) != 0 {
		return fmt.Errorf("binary and binaries are mutually exclusive")
	}
	if cfg.Binary == "" && len(cfg.Binaries) == 0 {
		names, err := h.binaries(project)
		if err != nil {
			return err
		}
		cfg.Binaries = names
	}
	names := cfg.BinaryNames()
	seen := map[string]bool{}
	for _, name := range names {
		if !namePattern.MatchString(name) || seen[name] {
			return fmt.Errorf("invalid or duplicate binary name %q", name)
		}
		seen[name] = true
	}
	cfg.Binary = names[0]
	return nil
}
