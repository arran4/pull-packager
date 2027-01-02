// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/mail"
	"os"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// GentooMaintainerDiscovery is an explicit producer-only selection of existing
// packaging contacts, not an inference from repository ownership.
type GentooMaintainerDiscovery struct {
	Sources []string `json:"sources"`
	Package string   `json:"package,omitempty"`
	Type    string   `json:"type"`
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
	seen := map[string]bool{}
	for _, source := range d.Sources {
		switch source {
		case "manual":
		case "nfpm", "debian-control":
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
	return nil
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
			rows, err = discoverNFPM(h, name)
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
