// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/mail"
	"os"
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
	if len(d.Sources) == 0 {
		return nil
	} // Explicit empty list disables discovery.
	if d.Type != "person" && d.Type != "project" {
		return fmt.Errorf("maintainer-discovery requires explicit person or project type")
	}
	seen := map[string]bool{}
	for _, source := range d.Sources {
		if (source != "nfpm" && source != "debian-control") || seen[source] {
			return fmt.Errorf("invalid or repeated maintainer-discovery source %q", source)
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
		if p.Maintainer.Kind == 0 {
			continue
		}
		if p.Maintainer.Kind != yaml.ScalarNode || p.Maintainer.Tag != "!!str" || p.Overrides.Kind != 0 {
			return nil, fmt.Errorf("matched nFPM maintainer is not a single literal declaration (overrides require explicit metadata)")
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
			if raw := fields["maintainer"]; raw != "" {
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

func discoverGentooMaintainers(ctx context.Context, supplier Supplier, fsys fs.FS, repo, ref string, c Config, t Target, h goReleaserHints) (*[]GentooMaintainer, error) {
	if explicit := effectiveGentooMaintainers(c, t); explicit != nil {
		fmt.Fprintf(os.Stderr, "Gentoo metadata: explicit producer configuration (%s)\n", ref)
		return explicit, nil
	}
	d := discoveryPolicy(c, t)
	if d == nil || len(d.Sources) == 0 {
		return nil, nil
	}
	if e := d.validate(); e != nil {
		return nil, e
	}
	name := d.Package
	if name == "" {
		name = c.Name
		if t.Name != "" {
			name = t.Name
		}
	}
	var discovered []discoveryContact
	for _, source := range d.Sources {
		switch source {
		case "nfpm":
			rows, e := discoverNFPM(h, name)
			if e != nil {
				return nil, e
			}
			discovered = append(discovered, rows...)
		case "debian-control":
			var data []byte
			var e error
			if reader, ok := supplier.(FileSupplier); ok {
				data, e = reader.ReadFile(ctx, repo, ref, "debian/control")
			} else {
				data, e = fs.ReadFile(fsys, "debian/control")
			}
			if errors.Is(e, fs.ErrNotExist) {
				continue
			}
			if e != nil {
				return nil, fmt.Errorf("read debian/control at %s: %w", ref, e)
			}
			rows, e := discoverDebian(data, name)
			if e != nil {
				return nil, e
			}
			discovered = append(discovered, rows...)
		}
	}
	var result *GentooMaintainer
	var origins []string
	for _, candidate := range discovered {
		m, e := literalMaintainer(candidate.raw, d.Type)
		if e != nil {
			return nil, fmt.Errorf("%s at %s: %w; use explicit gentoo-metadata.maintainers", candidate.source, ref, e)
		}
		if result != nil && *result != m {
			return nil, fmt.Errorf("conflicting maintainer discovery: %s and %s at %s; use explicit gentoo-metadata.maintainers", strings.Join(origins, ", "), candidate.source, ref)
		}
		result = &m
		origins = append(origins, candidate.source)
	}
	if result == nil {
		return nil, fmt.Errorf("no literal maintainer for %s at %s from %s; declare gentoo-metadata.maintainers or disable discovery", name, ref, strings.Join(d.Sources, ", "))
	}
	fmt.Fprintf(os.Stderr, "Gentoo metadata: maintainer selected from %s at %s\n", strings.Join(origins, ", "), ref)
	return &[]GentooMaintainer{*result}, nil
}
