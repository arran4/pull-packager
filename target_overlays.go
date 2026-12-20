// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Match a configured alias without dropping its settings when the CLI or an
// overlay uses the equivalent target name.
func matchingTargetKey(targets map[string]Target, key string) (string, error) {
	if _, ok := targets[key]; ok {
		return key, nil
	}
	target, kind, err := targetVariant(key, "")
	if err != nil {
		return "", err
	}
	for k, cfg := range targets {
		t, v, err := targetVariant(k, cfg.Type)
		if err != nil {
			return "", err
		}
		if t == target && v == kind {
			return k, nil
		}
	}
	return "", nil
}

func applyTargetOverlays(c *Config, files map[string][]byte) error {
	// Retain raw common target values so nil, an empty list and explicit
	// null are not collapsed by omitempty before overlaying.
	var common struct {
		Targets  map[string]json.RawMessage `json:"targets"`
		Groups   []targetGroup              `json:"target-groups"`
		Profiles map[string]json.RawMessage `json:"profiles"`
	}
	if raw, ok := files["config.json"]; ok {
		if err := json.Unmarshal(raw, &common); err != nil {
			return err
		}
	}
	if c.Targets == nil {
		c.Targets = map[string]Target{}
	}
	if common.Targets == nil {
		common.Targets = map[string]json.RawMessage{}
	}
	profiles, err := loadTargetProfiles(common.Profiles, files)
	if err != nil {
		return err
	}
	if len(profiles) != 0 && len(common.Groups) != 0 {
		return fmt.Errorf("profiles and target-groups cannot be combined")
	}
	if err := applyTargetGroups(c, common.Targets, common.Groups); err != nil {
		return err
	}
	var names []string
	for name := range files {
		if strings.HasSuffix(name, "-config.json") && !strings.Contains(name, "/") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	seen := map[string]bool{}
	for _, name := range names {
		key := strings.TrimSuffix(name, "-config.json")
		// First decode only the fragment to validate its field names and
		// optional explicit type. Merge into raw fields afterward.
		var patch Target
		changes, profile, err := profileFields(files[name], profiles)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if changes == nil {
			return fmt.Errorf("%s: expected a target configuration object", name)
		}
		patchRaw, err := json.Marshal(changes)
		if err != nil {
			return err
		}
		dec := json.NewDecoder(bytes.NewReader(patchRaw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&patch); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		t, kind, err := targetVariant(key, patch.Type)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if _, ok := recipes[t]; !ok && t != "ebuild" && t != "flatpak" && !(isSourceStarter(t) && kind == "source") {
			return fmt.Errorf("%s: unknown target %q", name, t)
		}
		canonical := t + "-" + kind
		if seen[canonical] {
			return fmt.Errorf("duplicate target overlay %s", canonical)
		}
		seen[canonical] = true
		existing, err := matchingTargetKey(c.Targets, canonical)
		if err != nil {
			return err
		}
		if existing == "" {
			existing = canonical
		}
		fields := map[string]json.RawMessage{}
		if raw, ok := common.Targets[existing]; ok {
			if err := json.Unmarshal(raw, &fields); err != nil {
				return err
			}
		}
		if fields == nil {
			fields = map[string]json.RawMessage{}
		}
		// Combine explicit fields first; the fragment may select a different profile.
		if profile != "" {
			fields["extends"], _ = json.Marshal(profile)
		}
		for k, v := range changes {
			fields[k] = v
		}
		raw, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		common.Targets[existing] = raw
		resolved, err := resolveProfile(raw, profiles)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		var cfg Target
		if err := json.Unmarshal(resolved, &cfg); err != nil {
			return err
		}
		_, effective, err := targetVariant(existing, cfg.Type)
		if err != nil || effective != kind {
			return fmt.Errorf("%s: overlay changes the target variant", name)
		}
		c.Targets[existing] = cfg
	}
	for key, raw := range common.Targets {
		resolved, err := resolveProfile(raw, profiles)
		if err != nil {
			return fmt.Errorf("target %s: %w", key, err)
		}
		var cfg Target
		if err := json.Unmarshal(resolved, &cfg); err != nil {
			return err
		}
		c.Targets[key] = cfg
	}
	return nil
}
