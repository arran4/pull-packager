// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"fmt"
	"strconv"
	"strings"
)

const gentooRetentionPrefix = "# pull-packager-retention:"

// gentooRetentionLine serializes the design's optional release policy into a
// checksum-covered ebuild header. No producer emits this yet: the receiver and
// publisher must be upgraded together before permitting version retirement.
func gentooRetentionLine(policy gentooRetentionPolicy) (string, error) {
	if err := policy.validate(); err != nil {
		return "", err
	}
	if policy.Keep == 0 {
		return "", nil
	}
	return fmt.Sprintf("%s v1 %d %s\n", gentooRetentionPrefix, policy.Keep, policy.Strategy), nil
}

// gentooRecipeRetention reads the policy as inert header data. The absence of
// the marker is the legacy keep-all behavior. Validate ownership separately
// from this policy; a declaration is never evidence of ownership of an ebuild.
func gentooRecipeRetention(data []byte) (gentooRetentionPolicy, error) {
	var policy gentooRetentionPolicy
	header, seen := true, false
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimRight(raw, "\r")
		if strings.HasPrefix(line, gentooRetentionPrefix) {
			fields := strings.Fields(strings.TrimPrefix(line, gentooRetentionPrefix))
			if !header || seen || len(fields) != 3 || fields[0] != "v1" {
				return gentooRetentionPolicy{}, fmt.Errorf("invalid or repeated Gentoo retention policy")
			}
			count, err := strconv.Atoi(fields[1])
			if err != nil || count <= 0 || strconv.Itoa(count) != fields[1] {
				return gentooRetentionPolicy{}, fmt.Errorf("invalid Gentoo retention count")
			}
			policy = gentooRetentionPolicy{Keep: count, Strategy: fields[2]}
			if err := policy.validate(); err != nil {
				return gentooRetentionPolicy{}, err
			}
			seen = true
		}
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			header = false
		}
	}
	return policy, nil
}

// Keep the original configuration concepts in the producer schema, but fail
// explicitly when retirement is requested before the receiver transport and
// independent native verification are connected. Never silently ignore policy.
func validateGentooProducerRetention(cfg Target) error {
	policy := gentooRetentionPolicy{Keep: cfg.KeepVersions, Strategy: cfg.VersionRetentionStrategy}
	if err := policy.validate(); err != nil {
		return err
	}
	if policy.Keep > 0 {
		return fmt.Errorf("Gentoo version retirement is not yet available: verified deletion publication required")
	}
	return nil
}
