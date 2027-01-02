// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
)

// GentooMetadataConfig is the shared native metadata configuration object.
// Producers declare package contacts; receivers may declare scoped fallbacks.
// A nil list means unspecified; a nonnil empty maintainer list means
// explicitly unmaintained.
type GentooMetadataConfig struct {
	Maintainers         *[]GentooMaintainer        `json:"maintainers,omitempty"`
	MaintainerDiscovery *GentooMaintainerDiscovery `json:"maintainer-discovery,omitempty"`
	Fallbacks           []GentooMetadataFallback   `json:"fallbacks,omitempty"`
}

// GentooMetadataFallback applies only to a trusted producer repository,
// optionally restricted to one or more exact category/package identities.
type GentooMetadataFallback struct {
	Repository  string              `json:"repository"`
	Package     string              `json:"package,omitempty"`
	Packages    []string            `json:"packages,omitempty"`
	Maintainers *[]GentooMaintainer `json:"maintainers"`
}

func (c *GentooMetadataConfig) UnmarshalJSON(data []byte) error {
	type config GentooMetadataConfig
	return decodeGentooMetadataObject(data, (*config)(c))
}

func (f *GentooMetadataFallback) UnmarshalJSON(data []byte) error {
	type fallback GentooMetadataFallback
	fields, err := metadataConfigFields(data, true)
	if err != nil {
		return err
	}
	var singular, plural bool
	for key := range fields {
		singular = singular || strings.EqualFold(key, "package")
		plural = plural || strings.EqualFold(key, "packages")
	}
	if singular && plural {
		return fmt.Errorf("fallback cannot specify both package and packages")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var decoded fallback
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	if singular && decoded.Package == "" {
		return fmt.Errorf("fallback package must be an exact category/package")
	}
	if plural && len(decoded.Packages) == 0 {
		return fmt.Errorf("fallback packages must be a nonempty array of exact category/package identities")
	}
	candidate := GentooMetadataFallback(decoded)
	if err := candidate.validatePackageScopes(); err != nil {
		return err
	}
	*f = candidate
	return nil
}

// Reject duplicate keys in a metadata object. When reading the enclosing
// configuration, check only the metadata keys: all unrelated fields retain
// their existing parsing behavior.
func metadataConfigFields(data []byte, strict bool) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	start, err := d.Token()
	if err != nil {
		return nil, err
	}
	if start == nil && !strict {
		if err := d.Decode(new(any)); err != io.EOF {
			return nil, fmt.Errorf("trailing configuration data")
		}
		return nil, nil
	}
	if start != json.Delim('{') {
		return nil, fmt.Errorf("configuration must be an object")
	}
	fields := map[string]json.RawMessage{}
	seen := map[string]bool{}
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return nil, err
		}
		key := token.(string)
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return nil, err
		}
		normalized := strings.ToLower(key)
		if strict || normalized == "gentoo-metadata" || normalized == "gentoo-maintainers" {
			if seen[normalized] {
				return nil, fmt.Errorf("duplicate metadata field %q", key)
			}
			seen[normalized] = true
		}
		fields[key] = value
	}
	if _, err := d.Token(); err != nil {
		return nil, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("trailing configuration data")
	}
	return fields, nil
}

func decodeGentooMetadataObject(data []byte, result any) error {
	if _, err := metadataConfigFields(data, true); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(result)
}

// Equal decoded declarations may be provided in alternative forms during
// migration. Nil and an otherwise empty object both specify no fields.
func equalGentooMetadata(a, b *GentooMetadataConfig) bool {
	var zero GentooMetadataConfig
	if a == nil {
		a = &zero
	}
	if b == nil {
		b = &zero
	}
	return reflect.DeepEqual(canonicalGentooMetadata(*a), canonicalGentooMetadata(*b))
}

// packageScopes returns the same exact scopes for legacy and list forms.
func (f GentooMetadataFallback) packageScopes() []string {
	if f.Packages != nil {
		return f.Packages
	}
	return []string{f.Package}
}

func (f GentooMetadataFallback) validatePackageScopes() error {
	if f.Packages != nil && (f.Package != "" || len(f.Packages) == 0) {
		return fmt.Errorf("fallback requires exactly one package selector or neither")
	}
	for _, pkg := range f.packageScopes() {
		category, pn, ok := strings.Cut(pkg, "/")
		if (pkg != "" || f.Packages != nil) && (!ok || !validGentooIdentity(category, pn)) {
			return fmt.Errorf("invalid fallback package identity %q", pkg)
		}
	}
	return nil
}

// Comparison treats fallback scopes as a set, not a declaration order or
// grouping. Preserve nil vs explicit empty maintainers and maintainer order:
// these represent distinct native metadata declarations.
func canonicalGentooMetadata(c GentooMetadataConfig) GentooMetadataConfig {
	if c.Fallbacks == nil {
		return c
	}
	fallbacks := make([]GentooMetadataFallback, 0, len(c.Fallbacks))
	for _, f := range c.Fallbacks {
		for _, pkg := range f.packageScopes() {
			fallbacks = append(fallbacks, GentooMetadataFallback{
				Repository: strings.ToLower(f.Repository), Package: pkg, Maintainers: f.Maintainers,
			})
		}
	}
	slices.SortFunc(fallbacks, func(a, b GentooMetadataFallback) int {
		if cmp := strings.Compare(a.Repository, b.Repository); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Package, b.Package)
	})
	c.Fallbacks = fallbacks
	return c
}

// Resolve the canonical nested object and the original producer list alias
// within a single configuration layer (not across different override layers).
func gentooMetadataFromFields(fields map[string]json.RawMessage) (*GentooMetadataConfig, bool, error) {
	var config *GentooMetadataConfig
	var canonical, alias bool
	for key, raw := range fields {
		switch {
		case strings.EqualFold(key, "gentoo-metadata"):
			canonical = true
			if err := json.Unmarshal(raw, &config); err != nil {
				return nil, true, err
			}
		case strings.EqualFold(key, "gentoo-maintainers"):
			alias = true
		}
	}
	if alias {
		var maintainers *[]GentooMaintainer
		for key, raw := range fields {
			if strings.EqualFold(key, "gentoo-maintainers") {
				if err := json.Unmarshal(raw, &maintainers); err != nil {
					return nil, true, err
				}
			}
		}
		legacy := &GentooMetadataConfig{Maintainers: maintainers}
		if canonical && !equalGentooMetadata(config, legacy) {
			return nil, true, fmt.Errorf("conflicting gentoo-metadata and gentoo-maintainers declarations")
		}
		if !canonical {
			config = legacy
		}
	}
	return config, canonical || alias, nil
}

// Both producer and receiver read the same inline/dedicated object; a
// receiver need not parse or validate unrelated producer configuration.
func readGentooMetadataConfig(files map[string][]byte) (*GentooMetadataConfig, error) {
	var inline *GentooMetadataConfig
	var inlinePresent bool
	if raw, exists := files["config.json"]; exists {
		fields, err := metadataConfigFields(raw, false)
		if err != nil {
			return nil, fmt.Errorf("config.json: %w", err)
		}
		inline, inlinePresent, err = gentooMetadataFromFields(fields)
		if err != nil {
			return nil, fmt.Errorf("config.json: %w", err)
		}
	}
	if raw, exists := files["gentoo-metadata.json"]; exists {
		var dedicated *GentooMetadataConfig
		if err := json.Unmarshal(raw, &dedicated); err != nil {
			return nil, fmt.Errorf("gentoo-metadata.json: %w", err)
		}
		if inlinePresent && !equalGentooMetadata(inline, dedicated) {
			return nil, fmt.Errorf("conflicting Gentoo metadata declarations in config.json and gentoo-metadata.json")
		}
		return dedicated, nil
	}
	return inline, nil
}

func (c *GentooMetadataConfig) validateProducer() error {
	if c == nil {
		return nil
	}
	if c.Fallbacks != nil {
		return fmt.Errorf("gentoo-metadata fallbacks are receiver-only")
	}
	if c.Maintainers != nil {
		if err := validateGentooMaintainers(*c.Maintainers); err != nil {
			return err
		}
	}
	return c.MaintainerDiscovery.validate()
}

func (c *GentooMetadataConfig) validateReceiver() error {
	if c == nil {
		return nil
	}
	if c.MaintainerDiscovery != nil {
		return fmt.Errorf("maintainer-discovery is producer-only")
	}
	// Legacy standalone or inline empty contacts are harmless, but a
	// receiver must never claim maintainership globally.
	if c.Maintainers != nil && len(*c.Maintainers) != 0 {
		return fmt.Errorf("unscoped maintainers are no longer supported; migrate to explicit repository/package fallbacks")
	}
	seen := map[string]bool{}
	for _, f := range c.Fallbacks {
		if !repoPattern.MatchString(f.Repository) || f.Maintainers == nil {
			return fmt.Errorf("fallback requires a valid repository and explicit maintainers")
		}
		if err := f.validatePackageScopes(); err != nil {
			return err
		}
		for _, pkg := range f.packageScopes() {
			key := strings.ToLower(f.Repository) + " " + pkg
			if seen[key] {
				return fmt.Errorf("duplicate fallback scope %s", key)
			}
			seen[key] = true
		}
		if err := validateGentooMaintainers(*f.Maintainers); err != nil {
			return err
		}
	}
	return nil
}

// Normalize aliases before each existing target/profile/group merge so a
// higher-priority declaration replaces the lower-priority spelling even
// when the two layers use different forms. Explicit null still resets a
// lower-priority target declaration; the common producer default then applies.
func decodeTargetFields(raw []byte) (map[string]json.RawMessage, error) {
	fields, err := metadataConfigFields(raw, false)
	if err != nil {
		return nil, err
	}
	config, present, err := gentooMetadataFromFields(fields)
	if err != nil {
		return nil, err
	}
	if !present {
		return fields, nil
	}
	if err := config.validateProducer(); err != nil {
		return nil, err
	}
	for key := range fields {
		if strings.EqualFold(key, "gentoo-metadata") || strings.EqualFold(key, "gentoo-maintainers") {
			delete(fields, key)
		}
	}
	normalized, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	fields["gentoo-metadata"] = normalized
	return fields, nil
}
