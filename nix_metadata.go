// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"fmt"
	"strings"
)

// nixBroken emits an explicitly configured, platform-specific Nix meta.broken
// value. An absent setting leaves Nixpkgs' normal default unchanged.
func nixBroken(t Target, assets []Asset, platform string) (string, error) {
	if t.NixBroken && len(t.NixBrokenPlatforms) != 0 {
		return "", fmt.Errorf("nix-broken and nix-broken-platforms are mutually exclusive")
	}
	if t.NixBroken {
		return "true", nil
	}
	if len(t.NixBrokenPlatforms) == 0 {
		return "", nil
	}
	supported := map[string]bool{}
	for _, a := range assets {
		switch a.Arch {
		case "intel":
			supported["x86_64-linux"] = true
		case "arm":
			supported["aarch64-linux"] = true
		}
	}
	var names []string
	seen := map[string]bool{}
	for _, system := range t.NixBrokenPlatforms {
		if !supported[system] || seen[system] {
			return "", fmt.Errorf("unsupported or duplicate Nix broken platform %q", system)
		}
		seen[system] = true
		q, err := nixQuote(system)
		if err != nil {
			return "", err
		}
		names = append(names, q)
	}
	return "builtins.elem " + platform + " [ " + strings.Join(names, " ") + " ]", nil
}

// nixSourceProvenance renders the explicit provenance override, or the
// provenance known from the selected built-in recipe. It never accepts raw Nix.
func nixSourceProvenance(t Target, fallback string) (string, error) {
	types := t.NixSourceProvenance
	if types == nil {
		types = []string{fallback}
	}
	if len(types) == 0 {
		return "", fmt.Errorf("nix-source-provenance cannot be empty")
	}
	var values []string
	seen := map[string]bool{}
	for _, kind := range types {
		switch kind {
		case "fromSource", "binaryNativeCode", "binaryBytecode", "binaryFirmware", "obfuscatedCode":
		default:
			return "", fmt.Errorf("unknown Nix source provenance %q", kind)
		}
		if seen[kind] {
			return "", fmt.Errorf("duplicate Nix source provenance %q", kind)
		}
		seen[kind] = true
		values = append(values, "lib.sourceTypes."+kind)
	}
	return "[ " + strings.Join(values, " ") + " ]", nil
}
