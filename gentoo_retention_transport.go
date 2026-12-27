// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/arran4/g2"
)

const gentooRetirementPlanVersion = 1

var gentooRetirementBasePattern = regexp.MustCompile("^[0-9a-f]{40}$")

// gentooRetirementPlan is a sidecar, not a file to copy into the overlay.
// The publisher must verify the checkout identity independently, and the
// native verifier must also check the final Manifest/cache and package build.
// Normal receiver publication refuses retirement until all gates are connected.
type gentooRetirementPlan struct {
	Version             int                        `json:"version"`
	SourceTag           string                     `json:"source-tag,omitempty"`
	SourceFile          File                       `json:"source-file,omitempty"`
	Base                string                     `json:"base"`
	Producer            string                     `json:"producer"`
	Package             string                     `json:"package"`
	Incoming            string                     `json:"incoming"`
	ManifestSHA256      string                     `json:"manifest-sha256"`
	IncomingCacheSHA256 string                     `json:"incoming-cache-sha256,omitempty"`
	Retirements         []gentooRetirementEvidence `json:"retirements"`
}

func decodeGentooRetirementPlan(data []byte) (gentooRetirementPlan, error) {
	var plan gentooRetirementPlan
	if len(data) > 1024*1024 {
		return plan, fmt.Errorf("retirement plan exceeds size limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&plan); err != nil {
		return plan, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return plan, fmt.Errorf("unexpected trailing retirement plan data")
	}
	if plan.Version != gentooRetirementPlanVersion || !gentooRetirementBasePattern.MatchString(plan.Base) || len(plan.Retirements) == 0 {
		return plan, fmt.Errorf("invalid retirement plan version, base or empty retirements")
	}
	return plan, nil
}

// verifyGentooRetirementPlan independently reconstructs the pre-retirement
// package from a trusted base and the separately authenticated incoming recipe.
// The scratch root must be a fresh disposable directory. It is the only
// filesystem modified. It verifies exactly the proposed deletions, the
// complete package file set and unchanged bytes of all other package files.
// Manifest content is bound to the sidecar, not authenticated by it: native
// Manifest/cache verification still needs to run on the materialized tree.
func verifyGentooRetirementPlan(base, candidate fs.FS, scratch *os.Root, baseSHA, producer, pkg, incoming, incomingSHA string, plan gentooRetirementPlan) error {
	if plan.Version != gentooRetirementPlanVersion || !gentooRetirementBasePattern.MatchString(baseSHA) ||
		plan.Base != baseSHA || plan.Producer != producer || plan.Package != pkg || plan.Incoming != incoming ||
		len(plan.Retirements) == 0 {
		return fmt.Errorf("retirement plan does not match trusted base and candidate identity")
	}
	if _, valid := retentionRecipeVersion(pkg, incoming); !valid {
		return fmt.Errorf("invalid incoming retirement recipe identity")
	}
	contents, err := retentionReadRegular(candidate, path.Join(pkg, incoming))
	if err != nil {
		return err
	}
	if digest(contents) != incomingSHA {
		return fmt.Errorf("incoming recipe is not the authenticated release candidate")
	}
	manifest, err := retentionReadRegular(candidate, path.Join(pkg, "Manifest"))
	if err != nil {
		return err
	}
	if digest(manifest) != plan.ManifestSHA256 {
		return fmt.Errorf("retirement candidate Manifest checksum mismatch")
	}
	if err := verifyGentooRetirementIncomingCache(base, candidate, pkg, incoming, contents, plan.IncomingCacheSHA256); err != nil {
		return err
	}
	if err := copyGentooPackage(base, scratch, pkg); err != nil {
		return err
	}
	// Retirement necessarily starts with an existing package. The producer
	// declaration and scoped fallback are for new packages; existing XML
	// remains unchanged unless the trusted base authorizes the exact
	// receiver-owned before/after replacement.
	if _, err := stageGentooMetadata(base, scratch, pkg, producer, gentooMetadataPolicy{}, nil); err != nil {
		return err
	}
	filename := path.Join(pkg, incoming)
	if original, err := scratch.ReadFile(filename); err == nil {
		if !bytes.Equal(original, contents) {
			return fmt.Errorf("incoming recipe overwrites existing base revision")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := scratch.WriteFile(filename, contents, 0644); err != nil {
		return err
	}
	expected, err := planGentooRetirementsFromSnapshot(base, scratch.FS(), pkg, producer, incoming)
	if err != nil {
		return err
	}
	if !slices.Equal(expected, plan.Retirements) {
		return fmt.Errorf("retirements differ from independent retention decision")
	}
	for _, evidence := range expected {
		if err := verifyGentooRetirementEvidence(base, candidate, evidence); err != nil {
			return err
		}
		if err := scratch.Remove(path.Join(pkg, evidence.Retired)); err != nil {
			return err
		}
	}
	if err := scratch.WriteFile(path.Join(pkg, "Manifest"), manifest, 0644); err != nil {
		return err
	}
	expectedFiles, err := gentooRetirementPackageFiles(scratch.FS(), pkg)
	if err != nil {
		return err
	}
	actualFiles, err := gentooRetirementPackageFiles(candidate, pkg)
	if err != nil {
		return err
	}
	if len(expectedFiles) != len(actualFiles) {
		return fmt.Errorf("retirement candidate package file set differs from plan")
	}
	for name, sha := range expectedFiles {
		if actualFiles[name] != sha {
			return fmt.Errorf("retirement candidate unexpectedly changes %s", name)
		}
	}
	return nil
}

func gentooRetirementPackageFiles(fsys fs.FS, pkg string) (map[string]string, error) {
	files := map[string]string{}
	err := fs.WalkDir(fsys, pkg, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		body, err := retentionReadRegular(fsys, name)
		if err != nil {
			return err
		}
		files[name] = digest(body)
		return nil
	})
	return files, err
}

// verifyGentooRetirementManifest uses the trusted base layout and old DIST
// records, never the proposed Manifest as the source of checksums. This is a
// separate gate after verifyGentooRetirementPlan, on the reconstructed scratch
// package. Native Portage must still verify the candidate and regenerate cache.
func verifyGentooRetirementManifest(base fs.FS, scratch *os.Root, pkg string, fetcher g2.ManifestFetcher) error {
	layout, err := receiverGentooLayout(base)
	if err != nil {
		return err
	}
	hashes := layout.GetValuesAsSlice("manifest-hashes")
	if len(hashes) == 0 {
		hashes = []string{g2.HashBlake2b, g2.HashSha512}
	}
	for _, hash := range layout.GetValuesAsSlice("manifest-required-hashes") {
		if !slices.Contains(hashes, hash) {
			return fmt.Errorf("required Manifest hash %s is missing from manifest-hashes", hash)
		}
	}
	filename := path.Join(pkg, "Manifest")
	proposed, err := scratch.ReadFile(filename)
	if err != nil {
		return err
	}
	original, err := retentionReadRegular(base, filename)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// Restore the exact old Manifest to prevent candidate records being
	// imported implicitly by the reconciliation library.
	if err := scratch.WriteFile(filename, original, 0644); err != nil {
		return err
	}
	_, previous, err := stageGentooDistManifest(scratch, pkg, hashes)
	if err != nil {
		return err
	}
	dist := &g2.Manifest{}
	for _, entry := range previous.Entries {
		if entry.Type == "DIST" {
			dist.Entries = append(dist.Entries, entry)
		}
	}
	result, err := g2.ReconcileManifest(g2.ReconcileManifestOptions{FS: scratch.FS(), Dir: pkg, ExistingManifest: dist, Hashes: hashes, VerifyContent: g2.VerifyContentNew, Fix: true, Clean: true, FailOnContentMismatch: true, Fetcher: fetcher})
	if err != nil {
		return err
	}
	if _, err := applyGentooManifestPolicy(scratch, pkg, result.Manifest, previous, original, layout.ThinManifests(), hashes); err != nil {
		return err
	}
	expected, err := scratch.ReadFile(filename)
	if err != nil {
		return err
	}
	if !bytes.Equal(proposed, expected) {
		return fmt.Errorf("retirement Manifest differs from independently reconciled base")
	}
	return nil
}

// Bind the exact incoming G2-generated cache to a retirement plan when the
// overlay declares md5-dict. Native re-evaluation is still mandatory; a
// matching MD5 alone does not authenticate the metadata values.
func verifyGentooRetirementIncomingCache(base, candidate fs.FS, pkg, incoming string, ebuild []byte, sha string) error {
	layout, err := receiverGentooLayout(base)
	if err != nil {
		return err
	}
	name := path.Join("metadata/md5-cache", path.Dir(pkg), strings.TrimSuffix(incoming, ".ebuild"))
	if !slices.Contains(layout.GetValuesAsSlice("cache-formats"), "md5-dict") {
		if sha != "" {
			return fmt.Errorf("unexpected incoming cache in retirement plan")
		}
		if _, err := fs.Lstat(candidate, name); !errors.Is(err, fs.ErrNotExist) {
			if err != nil {
				return err
			}
			return fmt.Errorf("unexpected staged cache in retirement plan")
		}
		return nil
	}
	body, err := retentionReadRegular(candidate, name)
	if err != nil {
		return fmt.Errorf("incoming retirement cache %s: %w", name, err)
	}
	if sha == "" || digest(body) != sha {
		return fmt.Errorf("retirement candidate cache digest mismatch")
	}
	return validateGentooCacheContent(name, ebuild, body)
}
