// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/arran4/g2"
)

// planGentooRetirementsFromSnapshot derives retirement evidence from exact base
// and fully materialized, pre-retirement package state. The incoming filename
// must be the actual revision selected by G2, not the release filename.
func planGentooRetirementsFromSnapshot(base, staged fs.FS, pkg, repo, incoming string) ([]gentooRetirementEvidence, error) {
	if _, valid := retentionRecipeVersion(pkg, incoming); !valid {
		return nil, fmt.Errorf("invalid incoming retention recipe identity")
	}
	incomingPath := path.Join(pkg, incoming)
	incomingBody, err := retentionReadRegular(staged, incomingPath)
	if err != nil {
		return nil, err
	}
	policy, err := gentooRecipeRetention(incomingBody)
	if err != nil || policy.Keep == 0 {
		return nil, err
	}
	if !repoPattern.MatchString(repo) {
		return nil, fmt.Errorf("invalid producer identity")
	}
	owner, atom, err := gentooRecipeProvenance(incomingBody)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(owner, repo) || atom != pkg {
		return nil, fmt.Errorf("incoming retirement recipe lacks exact producer provenance")
	}
	entries, err := fs.ReadDir(staged, pkg)
	if err != nil {
		return nil, err
	}
	var items []gentooRetentionItem
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".ebuild") {
			continue
		}
		pvr, valid := retentionRecipeVersion(pkg, name)
		if !valid {
			return nil, fmt.Errorf("invalid retirement recipe filename %s", name)
		}
		filename := path.Join(pkg, name)
		data, err := retentionReadRegular(staged, filename)
		if err != nil {
			return nil, err
		}
		source, packageName, err := gentooRecipeProvenance(data)
		if err != nil {
			return nil, err
		}
		if source != "" && (!strings.EqualFold(source, repo) || packageName != pkg) {
			return nil, fmt.Errorf("retirement recipe provenance conflicts with %s: %s", repo, filename)
		}
		item := gentooRetentionItem{Name: name, PVR: pvr, Incoming: name == incoming, Owned: source != "", Live: strings.Contains(pvr, "9999")}
		if item.Owned && !item.Live {
			ebuild, err := g2.ParseEbuild(staged, filename, g2.ParseFull)
			if err != nil {
				return nil, err
			}
			// G2 records unresolved assignments; unknown/control-flow or
			// inherited metadata must not determine what to retire.
			if ebuild.IsSrcUriAuthoritative() && ebuild.Vars["INHERITED"] == "" && !ebuild.UncertainVars["SLOT"] && !ebuild.UncertainVars["KEYWORDS"] && len(ebuild.ParseWarnings) == 0 {
				item.Slot = ebuild.Vars["SLOT"]
				item.Keywords = ebuild.Vars["KEYWORDS"]
				if strings.ContainsAny(item.Slot+item.Keywords, "$`{}") || strings.TrimSpace(item.Keywords) == "" {
					item.Slot = ""
					item.Keywords = ""
				}
			}
		}
		if item.Incoming && (!item.Owned || item.Live || item.Slot == "" || item.Keywords == "") {
			return nil, fmt.Errorf("incoming retirement metadata is not authoritative: %s", filename)
		}
		items = append(items, item)
	}
	deletions, err := planGentooRetention(policy, items)
	if err != nil {
		return nil, err
	}
	evidence := make([]gentooRetirementEvidence, 0, len(deletions))
	for _, name := range deletions {
		filename := path.Join(pkg, name)
		original, err := retentionReadRegular(base, filename)
		if err != nil {
			return nil, fmt.Errorf("retirement target not in exact base %s: %w", filename, err)
		}
		current, err := retentionReadRegular(staged, filename)
		if err != nil {
			return nil, err
		}
		if digest(original) != digest(current) {
			return nil, fmt.Errorf("retirement target changed from base: %s", filename)
		}
		e := gentooRetirementEvidence{Producer: repo, Package: pkg, Incoming: incoming, IncomingSHA256: digest(incomingBody), Retired: name, RetiredSHA256: digest(original)}
		cache := path.Join("metadata/md5-cache", path.Dir(pkg), strings.TrimSuffix(name, ".ebuild"))
		if cached, err := retentionReadRegular(base, cache); err == nil {
			e.CacheSHA256 = digest(cached)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		evidence = append(evidence, e)
	}
	return evidence, nil
}

// reconcileGentooRetirementSnapshot works only on a disposable package staging
// root. On error the caller must discard it. It deliberately does not publish,
// delete from the base overlay, or generate cache. The full receiver transport
// and independent native verification must be implemented before activation.
func reconcileGentooRetirementSnapshot(base fs.FS, scratch *os.Root, pkg, repo, incoming string, current *g2.Manifest, hashes []string, fetcher g2.ManifestFetcher) (*g2.Manifest, []gentooRetirementEvidence, error) {
	plan, err := planGentooRetirementsFromSnapshot(base, scratch.FS(), pkg, repo, incoming)
	if err != nil {
		return nil, nil, err
	}
	if len(plan) == 0 {
		return current, nil, nil
	}
	for _, e := range plan {
		if err := scratch.Remove(path.Join(pkg, e.Retired)); err != nil {
			return nil, nil, err
		}
		if err := verifyGentooRetirementEvidence(base, scratch.FS(), e); err != nil {
			return nil, nil, err
		}
	}
	// Existing staging passes only DIST records to G2 to avoid record-name
	// collisions; the caller reapplies the thin/thick Manifest policy after.
	result, err := g2.ReconcileManifest(g2.ReconcileManifestOptions{FS: scratch.FS(), Dir: pkg, ExistingManifest: current, Hashes: hashes, VerifyContent: g2.VerifyContentNone, Fix: true, Clean: true, FailOnContentMismatch: true, Fetcher: fetcher})
	if err != nil {
		return nil, nil, err
	}
	return result.Manifest, plan, nil
}
