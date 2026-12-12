// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

func loadTargetProfiles(inline map[string]json.RawMessage, files map[string][]byte) (map[string]map[string]json.RawMessage, error) {
	profiles := map[string]map[string]json.RawMessage{}
	add := func(name string, raw []byte) error {
		if !namePattern.MatchString(name) || strings.Contains(name, "/") {
			return fmt.Errorf("invalid profile name %q", name)
		}
		if _, ok := profiles[name]; ok {
			return fmt.Errorf("duplicate profile %q", name)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
			return fmt.Errorf("profile %q must be an object", name)
		}
		if _, ok := fields["type"]; ok {
			return fmt.Errorf("profile %q cannot select target type", name)
		}
		var cfg Target
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&cfg); err != nil {
			return fmt.Errorf("profile %q: %w", name, err)
		}
		profiles[name] = fields
		return nil
	}
	for name, raw := range inline {
		if err := add(name, raw); err != nil {
			return nil, err
		}
	}
	for path, raw := range files {
		if strings.HasPrefix(path, "profiles/") && strings.HasSuffix(path, ".json") {
			name := strings.TrimSuffix(strings.TrimPrefix(path, "profiles/"), ".json")
			if err := add(name, raw); err != nil {
				return nil, err
			}
		}
	}
	return profiles, nil
}

func profileFields(raw []byte, profiles map[string]map[string]json.RawMessage) (map[string]json.RawMessage, string, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, "", err
	}
	var name string
	if extends, ok := fields["extends"]; ok {
		if err := json.Unmarshal(extends, &name); err != nil || name == "" {
			return nil, "", fmt.Errorf("extends must name one profile")
		}
		if _, ok := profiles[name]; !ok {
			return nil, "", fmt.Errorf("unknown profile %q", name)
		}
		delete(fields, "extends")
	}
	return fields, name, nil
}

func resolveProfile(raw []byte, profiles map[string]map[string]json.RawMessage) ([]byte, error) {
	fields, name, err := profileFields(raw, profiles)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return raw, nil
	}
	merged := map[string]json.RawMessage{}
	for k, v := range profiles[name] {
		merged[k] = v
	}
	for k, v := range fields {
		merged[k] = v
	}
	return json.Marshal(merged)
}
