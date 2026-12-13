// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/json"
	"fmt"
)

type targetGroup struct {
	Targets  []string        `json:"targets"`
	Defaults json.RawMessage `json:"defaults"`
}

// applyTargetGroups fills explicit target configurations before individual
// TXTAR overlays. It preserves raw fields so null/empty replace inherited values.
func applyTargetGroups(c *Config, common map[string]json.RawMessage, groups []targetGroup) error {
	seen := map[string]bool{}
	for i, group := range groups {
		if len(group.Targets) == 0 {
			return fmt.Errorf("target-groups[%d]: targets required", i)
		}
		var defaults map[string]json.RawMessage
		if err := json.Unmarshal(group.Defaults, &defaults); err != nil || defaults == nil {
			return fmt.Errorf("target-groups[%d]: defaults must be an object", i)
		}
		var check Target
		dec := json.NewDecoder(bytes.NewReader(group.Defaults))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&check); err != nil {
			return fmt.Errorf("target-groups[%d]: %w", i, err)
		}
		if _, ok := defaults["type"]; ok {
			return fmt.Errorf("target-groups[%d]: select the build kind in targets, not defaults", i)
		}
		for _, key := range group.Targets {
			target, kind, err := targetVariant(key, "")
			if err != nil {
				return err
			}
			if _, ok := recipes[target]; !ok && target != "ebuild" && target != "flatpak" && !(isSourceStarter(target) && kind == "source") {
				return fmt.Errorf("target-groups[%d]: unknown target %q", i, target)
			}
			canonical := target + "-" + kind
			if seen[canonical] {
				return fmt.Errorf("duplicate target group membership %s", canonical)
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
			for k, v := range defaults {
				fields[k] = v
			}
			if raw, ok := common[existing]; ok {
				var overrides map[string]json.RawMessage
				if err := json.Unmarshal(raw, &overrides); err != nil {
					return err
				}
				for k, v := range overrides {
					fields[k] = v
				}
			}
			raw, err := json.Marshal(fields)
			if err != nil {
				return err
			}
			var cfg Target
			if err := json.Unmarshal(raw, &cfg); err != nil {
				return err
			}
			_, effective, err := targetVariant(existing, cfg.Type)
			if err != nil || effective != kind {
				return fmt.Errorf("target group changes variant %s", canonical)
			}
			common[existing] = raw
			c.Targets[existing] = cfg
		}
	}
	if len(groups) != 0 {
		c.autoTargets = false
	}
	return nil
}
