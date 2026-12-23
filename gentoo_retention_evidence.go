// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/arran4/g2"
)

// gentooRetirementEvidence is one possible entry in a future explicit,
// independently verified candidate change set. It identifies exact old bytes
// and the incoming recipe, not arbitrary remove paths. This evidence alone
// does not establish that the version is superseded: independent verification
// must also compare the deletion list with the authoritative retention plan.
type gentooRetirementEvidence struct {
	Producer       string `json:"producer"`
	Package        string `json:"package"`
	Incoming       string `json:"incoming"`
	IncomingSHA256 string `json:"incoming-sha256"`
	Retired        string `json:"retired"`
	RetiredSHA256  string `json:"retired-sha256"`
	CacheSHA256    string `json:"cache-sha256"`
}

// retentionRecipeVersion performs canonical identity checks on installed
// revisioned filenames (the producer's permittedEbuild excludes revisions).
func retentionRecipeVersion(pkg, filename string) (string, bool) {
	category, pn, ok := strings.Cut(pkg, "/")
	if !ok || !validGentooIdentity(category, pn) || path.Base(filename) != filename ||
		!fs.ValidPath(filename) || !strings.HasSuffix(filename, ".ebuild") {
		return "", false
	}
	vars := g2.ParseEbuildVariables(filename)
	pvr := vars["PVR"]
	if vars["PN"] != pn || filename != vars["PF"]+".ebuild" {
		return "", false
	}
	version := g2.ParseGentooVersion(pvr)
	return pvr, version.IsValid && version.String() == pvr
}

func retentionReadRegular(fsys fs.FS, filename string) ([]byte, error) {
	if !fs.ValidPath(filename) || filename == "." || strings.Contains(filename, "\\") {
		return nil, fmt.Errorf("invalid retention path %q", filename)
	}
	for parent := path.Dir(filename); parent != "."; parent = path.Dir(parent) {
		info, err := fs.Lstat(fsys, parent)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("nonregular retention directory %q", parent)
		}
	}
	info, err := fs.Lstat(fsys, filename)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("nonregular retention file %q", filename)
	}
	return fs.ReadFile(fsys, filename)
}

// verifyGentooRetirementEvidence is read-only. It is designed to be reused on
// exact-base staging and publishing checkouts. It does not compare policy
// selection, inspect native metadata, apply changes, or prove a Manifest;
// none of those publication gates can be skipped because this check passes.
func verifyGentooRetirementEvidence(base, candidate fs.FS, evidence gentooRetirementEvidence) error {
	if !repoPattern.MatchString(evidence.Producer) {
		return fmt.Errorf("invalid producer identity")
	}
	_, incomingValid := retentionRecipeVersion(evidence.Package, evidence.Incoming)
	oldVersion, retiredValid := retentionRecipeVersion(evidence.Package, evidence.Retired)
	if !incomingValid || !retiredValid || evidence.Incoming == evidence.Retired ||
		strings.Contains(oldVersion, "9999") {
		return fmt.Errorf("invalid retirement recipe identity")
	}
	checkRecipe := func(fsys fs.FS, name, sha string, incoming bool) error {
		body, err := retentionReadRegular(fsys, path.Join(evidence.Package, name))
		if err != nil {
			return err
		}
		if digest(body) != sha {
			return fmt.Errorf("retirement recipe checksum mismatch: %s", name)
		}
		repo, pkg, err := gentooRecipeProvenance(body)
		if err != nil {
			return err
		}
		if !strings.EqualFold(repo, evidence.Producer) || pkg != evidence.Package {
			return fmt.Errorf("retirement recipe provenance mismatch: %s", name)
		}
		if incoming {
			policy, err := gentooRecipeRetention(body)
			if err != nil {
				return err
			}
			if policy.Keep == 0 {
				return fmt.Errorf("incoming recipe has no enabled retirement policy")
			}
		}
		return nil
	}
	if err := checkRecipe(candidate, evidence.Incoming, evidence.IncomingSHA256, true); err != nil {
		return err
	}
	if err := checkRecipe(base, evidence.Retired, evidence.RetiredSHA256, false); err != nil {
		return err
	}

	if _, err := fs.Lstat(candidate, path.Join(evidence.Package, evidence.Retired)); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("candidate contains retired recipe")
	}

	// Cache path is derived from the old ebuild, never supplied by a producer.
	category := path.Dir(evidence.Package)
	cache := path.Join("metadata/md5-cache", category, strings.TrimSuffix(evidence.Retired, ".ebuild"))
	if _, err := fs.Lstat(candidate, cache); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("candidate contains retired cache")
	}
	body, err := retentionReadRegular(base, cache)
	switch {
	case errors.Is(err, fs.ErrNotExist) && evidence.CacheSHA256 == "":
		return nil
	case err != nil:
		return err
	case digest(body) != evidence.CacheSHA256:
		return fmt.Errorf("retirement cache checksum mismatch: %s", cache)
	}
	return nil
}
