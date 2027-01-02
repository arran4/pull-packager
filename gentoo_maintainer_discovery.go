// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/mail"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// GentooMaintainerDiscovery is an explicit producer-only selection of existing
// packaging contacts, not an inference from repository ownership.
type GentooMaintainerDiscovery struct {
	Sources    []string                   `json:"sources"`
	Package    string                     `json:"package,omitempty"`
	Type       string                     `json:"type"`
	GoReleaser *GentooGoReleaserDiscovery `json:"goreleaser,omitempty"`
}

// GentooGoReleaserDiscovery selects literal repository files for maintainer
// discovery only, independently of the source order and artifact selection.
type GentooGoReleaserDiscovery struct {
	Files   []string `json:"files,omitempty"`
	Package string   `json:"package,omitempty"`
}

func (g *GentooGoReleaserDiscovery) UnmarshalJSON(b []byte) error {
	type settings GentooGoReleaserDiscovery
	return decodeGentooMetadataObject(b, (*settings)(g))
}

var sourcePathSegment = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.-]*$`)

func validDiscoveryPath(name string) bool {
	if !fs.ValidPath(name) || name == "." || len(name) > 512 {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if !sourcePathSegment.MatchString(part) {
			return false
		}
	}
	return path.Ext(name) == ".yaml" || path.Ext(name) == ".yml"
}
func canonicalMaintainerSource(source string) string {
	if source == "nfpm" {
		return "goreleaser"
	}
	return source
}
func (d *GentooMaintainerDiscovery) UnmarshalJSON(b []byte) error {
	type policy GentooMaintainerDiscovery
	return decodeGentooMetadataObject(b, (*policy)(d))
}

func (d *GentooMaintainerDiscovery) validate() error {
	if d == nil {
		return nil
	}
	if d.Package != "" && !namePattern.MatchString(d.Package) {
		return fmt.Errorf("invalid maintainer-discovery package")
	}
	if d.Type != "" && d.Type != "person" && d.Type != "project" {
		return fmt.Errorf("maintainer-discovery type must be person or project")
	}
	if g := d.GoReleaser; g != nil {
		if g.Package != "" && !namePattern.MatchString(g.Package) {
			return fmt.Errorf("invalid goreleaser package selector")
		}
		if g.Files != nil && len(g.Files) == 0 {
			return fmt.Errorf("goreleaser files must be a nonempty list when specified")
		}
		names := map[string]bool{}
		for _, file := range g.Files {
			if !validDiscoveryPath(file) || names[file] {
				return fmt.Errorf("invalid or repeated goreleaser file %q", file)
			}
			names[file] = true
		}
	}
	seen := map[string]bool{}
	for _, declared := range d.Sources {
		source := canonicalMaintainerSource(declared)
		switch source {
		case "manual":
		case "goreleaser", "debian-control":
			if d.Type != "person" && d.Type != "project" {
				return fmt.Errorf("maintainer-discovery source %q requires explicit person or project type", source)
			}
		default:
			return fmt.Errorf("invalid maintainer-discovery source %q", source)
		}
		if seen[source] {
			return fmt.Errorf("repeated maintainer-discovery source %q", source)
		}
		seen[source] = true
	}
	if d.GoReleaser != nil && !seen["goreleaser"] {
		return fmt.Errorf("goreleaser settings require a goreleaser source")
	}
	return nil
}

func usesOnlySourceMaintainerHints(c Config, targets string) bool {
	if c.Name == "" {
		return false
	}
	selected := c.Targets
	if strings.TrimSpace(targets) != "" {
		selected = map[string]Target{}
		for _, requested := range strings.Split(targets, ",") {
			requested = strings.TrimSpace(requested)
			if requested == "" {
				continue
			}
			key, err := matchingTargetKey(c.Targets, requested)
			if err != nil {
				return false
			}
			if key == "" {
				key = requested
			}
			selected[key] = c.Targets[key]
		}
	} else if c.autoTargets {
		return false
	}
	if len(selected) == 0 {
		return false
	}
	for k, t := range selected {
		target, kind, err := targetVariant(k, t.Type)
		if err != nil || target != "ebuild" || kind != "source" {
			return false
		}
		d := discoveryPolicy(c, t)
		if d == nil || (!slices.Contains(d.Sources, "goreleaser") && !(d.GoReleaser != nil && slices.Contains(d.Sources, "nfpm"))) {
			return false
		}
	}
	return true
}

func discoveryPolicy(c Config, t Target) *GentooMaintainerDiscovery {
	if t.GentooMetadata != nil && t.GentooMetadata.MaintainerDiscovery != nil {
		return t.GentooMetadata.MaintainerDiscovery
	}
	if c.GentooMetadata != nil {
		return c.GentooMetadata.MaintainerDiscovery
	}
	return nil
}

func literalMaintainer(raw, role string) (GentooMaintainer, error) {
	// Require an ordinary literal name/address; don't evaluate templates,
	// decode mail headers or infer a public alias from an automated address.
	raw = strings.TrimSpace(raw)
	if strings.ContainsAny(raw, "{}\r\n\t") || strings.Contains(raw, "=?") {
		return GentooMaintainer{}, fmt.Errorf("nonliteral maintainer declaration")
	}
	a, e := mail.ParseAddress(raw)
	if e != nil || a.Name == "" || !strings.HasSuffix(raw, ">") || !strings.Contains(raw, "<") {
		return GentooMaintainer{}, fmt.Errorf("require literal Name <email> maintainer")
	}
	address := strings.ToLower(a.Address)
	if strings.Contains(address, "noreply") || strings.Contains(address, "no-reply") {
		return GentooMaintainer{}, fmt.Errorf("automated/noreply contact is not a maintainer")
	}
	m := GentooMaintainer{Type: role, Name: a.Name, Email: a.Address}
	return m, validateGentooMaintainers([]GentooMaintainer{m})
}

type discoveryContact struct{ raw, source string }

func discoverNFPM(h goReleaserHints, name string) ([]discoveryContact, error) {
	var out []discoveryContact
	for _, p := range h.NFPMS {
		pkg := p.PackageName
		if pkg == "" && len(h.NFPMS) == 1 {
			pkg = h.Project
		}
		if pkg != name {
			continue
		}
		// Overrides may contain a maintainer even without a base declaration;
		// do not silently treat a dynamic package as genuinely absent.
		if p.Overrides.Kind != 0 {
			return nil, fmt.Errorf("matched nFPM package has overrides; use explicit metadata")
		}
		if p.Maintainer.Kind == 0 {
			continue
		}
		if p.Maintainer.Kind != yaml.ScalarNode || p.Maintainer.Tag != "!!str" {
			return nil, fmt.Errorf("matched nFPM maintainer is not a single literal declaration")
		}
		out = append(out, discoveryContact{p.Maintainer.Value, "GoReleaser nFPM " + name})
	}
	return out, nil
}

// A supplier which can prove that a source path resolves to an ordinary file,
// without following repository symlinks.
type regularDiscoveryFileSupplier interface {
	ReadRegularSourceFile(context.Context, string, string, string) ([]byte, error)
}

func readRegularDiscoveryFile(fsys fs.FS, name string) ([]byte, error) {
	dir := "."
	parts := strings.Split(name, "/")
	for i, part := range parts {
		entries, err := fs.ReadDir(fsys, dir)
		if err != nil {
			return nil, err
		}
		found := false
		for _, entry := range entries {
			if entry.Name() != part {
				continue
			}
			found = true
			if i < len(parts)-1 && !entry.IsDir() || i == len(parts)-1 && !entry.Type().IsRegular() {
				return nil, fmt.Errorf("not a regular source file: %s", name)
			}
			break
		}
		if !found {
			return nil, fs.ErrNotExist
		}
		dir = path.Join(dir, part)
	}
	return fs.ReadFile(fsys, name)
}

func discoverGoReleaserContacts(ctx context.Context, supplier Supplier, fsys fs.FS, repo, ref, name string, settings *GentooGoReleaserDiscovery) ([]discoveryContact, error) {
	files := goReleaserFiles
	explicit := settings != nil && settings.Files != nil
	if explicit {
		files = settings.Files
	}
	if settings != nil && settings.Package != "" {
		name = settings.Package
	}
	if resolver, ok := supplier.(ReleaseSourceRefSupplier); ok && !fullCommitSHA.MatchString(ref) {
		commit, err := resolver.ReleaseTagCommit(ctx, repo, ref)
		if err != nil || !fullCommitSHA.MatchString(commit) {
			return nil, fmt.Errorf("resolve GoReleaser source tag %s: %v", ref, err)
		}
		ref = commit
	}
	var rows []discoveryContact
	found := ""
	for _, file := range files {
		var data []byte
		var err error
		if reader, ok := supplier.(regularDiscoveryFileSupplier); ok {
			data, err = reader.ReadRegularSourceFile(ctx, repo, ref, file)
		} else if reader, ok := supplier.(FileSupplier); ok {
			data, err = reader.ReadFile(ctx, repo, ref, file)
		} else {
			data, err = readRegularDiscoveryFile(fsys, file)
		}
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read GoReleaser %s: %w", file, err)
		}
		if !explicit && found != "" {
			return nil, fmt.Errorf("ambiguous default GoReleaser files %s and %s; specify goreleaser.files", found, file)
		}
		found = file
		var hints goReleaserHints
		dec := yaml.NewDecoder(bytes.NewReader(data))
		if err := dec.Decode(&hints); err != nil {
			return nil, fmt.Errorf("parse GoReleaser %s: %w", file, err)
		}
		var extra any
		if err := dec.Decode(&extra); err != io.EOF {
			return nil, fmt.Errorf("GoReleaser %s must contain one YAML document", file)
		}
		if hints.Project != "" && !namePattern.MatchString(hints.Project) {
			return nil, fmt.Errorf("GoReleaser %s has dynamic project_name", file)
		}
		contacts, err := discoverNFPM(hints, name)
		if err != nil {
			return nil, fmt.Errorf("GoReleaser %s: %w", file, err)
		}
		for _, contact := range contacts {
			contact.source = file + " " + contact.source
			rows = append(rows, contact)
		}
	}
	return rows, nil
}

func discoverDebian(data []byte, name string) ([]discoveryContact, error) {
	// Scope to an explicit Source paragraph (not an unrelated binary Package
	// paragraph). Reject duplicate/continued Maintainer or Source fields.
	var out []discoveryContact
	fields := map[string]string{}
	invalid := map[string]bool{}
	previous := ""
	flush := func() error {
		if fields["source"] == name {
			if invalid["source"] || invalid["maintainer"] {
				return fmt.Errorf("ambiguous or multiline Debian source maintainer declaration")
			}
			if raw, declared := fields["maintainer"]; declared {
				out = append(out, discoveryContact{raw, "debian/control Source " + name})
			}
		}
		fields = map[string]string{}
		invalid = map[string]bool{}
		previous = ""
		return nil
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			if e := flush(); e != nil {
				return nil, e
			}
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			invalid[previous] = true
			continue
		}
		field, value, ok := strings.Cut(line, ":")
		previous = strings.ToLower(field)
		if !ok {
			return nil, fmt.Errorf("invalid Debian control field")
		}
		if _, exists := fields[previous]; exists {
			invalid[previous] = true
			if previous == "source" && strings.TrimSpace(value) == name {
				fields[previous] = name
			}
			continue
		}
		fields[previous] = strings.TrimSpace(value)
	}
	if e := flush(); e != nil {
		return nil, e
	}
	return out, nil
}

// orderedMaintainerSources preserves the ordinary manual-first default,
// including when discovery is disabled. Naming "manual" explicitly allows
// the producer to move its selected TXTAR declaration anywhere in the order.
func orderedMaintainerSources(d *GentooMaintainerDiscovery) []string {
	if d == nil {
		return []string{"manual"}
	}
	if slices.Contains(d.Sources, "manual") {
		return d.Sources
	}
	return append([]string{"manual"}, d.Sources...)
}

// Resolve all matching declarations within one selected source. Identical
// contacts are harmless, but conflict or malformed data in this source must
// not be hidden by falling back to a lower-priority source.
func resolveDiscoveredMaintainer(rows []discoveryContact, role, ref string) (*[]GentooMaintainer, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	var result GentooMaintainer
	for i, candidate := range rows {
		m, err := literalMaintainer(candidate.raw, role)
		if err != nil {
			return nil, fmt.Errorf("%s at %s: %w; use explicit gentoo-metadata.maintainers", candidate.source, ref, err)
		}
		if i > 0 && result != m {
			return nil, fmt.Errorf("conflicting maintainer declarations within %s at %s; use explicit gentoo-metadata.maintainers", candidate.source, ref)
		}
		result = m
	}
	fmt.Fprintf(os.Stderr, "Gentoo metadata: maintainer selected from %s at %s\n", rows[0].source, ref)
	return &[]GentooMaintainer{result}, nil
}

func discoverGentooMaintainers(ctx context.Context, supplier Supplier, fsys fs.FS, repo, ref string, c Config, t Target, h goReleaserHints) (*[]GentooMaintainer, error) {
	d := discoveryPolicy(c, t)
	if err := d.validate(); err != nil {
		return nil, err
	}
	name := c.Name
	if t.Name != "" {
		name = t.Name
	}
	if d != nil && d.Package != "" {
		name = d.Package
	}
	sources := orderedMaintainerSources(d)
	for _, source := range sources {
		var rows []discoveryContact
		var err error
		switch source {
		case "manual":
			if explicit := effectiveGentooMaintainers(c, t); explicit != nil {
				if err := validateGentooMaintainers(*explicit); err != nil {
					return nil, fmt.Errorf("manual maintainer configuration at %s: %w", ref, err)
				}
				fmt.Fprintf(os.Stderr, "Gentoo metadata: maintainer selected from manual producer configuration at %s\n", ref)
				return explicit, nil // Includes an intentional, terminal empty list.
			}
			continue
		case "nfpm":
			// Compatibility with the original single-file hint selection. Explicit
			// settings use the same safe reader as the canonical source.
			if d.GoReleaser == nil {
				rows, err = discoverNFPM(h, name)
			} else {
				rows, err = discoverGoReleaserContacts(ctx, supplier, fsys, repo, ref, name, d.GoReleaser)
			}
		case "goreleaser":
			rows, err = discoverGoReleaserContacts(ctx, supplier, fsys, repo, ref, name, d.GoReleaser)
		case "debian-control":
			var data []byte
			if reader, ok := supplier.(FileSupplier); ok {
				data, err = reader.ReadFile(ctx, repo, ref, "debian/control")
			} else {
				data, err = fs.ReadFile(fsys, "debian/control")
			}
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("read debian/control at %s: %w", ref, err)
			}
			rows, err = discoverDebian(data, name)
		}
		if err != nil {
			return nil, fmt.Errorf("maintainer-discovery source %s for %s at %s: %w", source, name, ref, err)
		}
		if result, err := resolveDiscoveredMaintainer(rows, d.Type, ref); err != nil || result != nil {
			return result, err
		}
	}
	// No explicit discovery order means old manual-only behavior, including
	// omitting the producer companion when no manual contacts were declared.
	if d == nil || len(d.Sources) == 0 {
		return nil, nil
	}
	return nil, fmt.Errorf("no maintainer for %s at %s from %s; declare gentoo-metadata.maintainers or disable discovery", name, ref, strings.Join(sources, ", "))
}
