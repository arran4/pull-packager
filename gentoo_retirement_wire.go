// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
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

const gentooRetirementDirectory = "retirement-plans"

var retirementSHA256 = regexp.MustCompile("^[0-9a-f]{64}$")

// verifyGentooRetirementWire independently authenticates each incoming recipe
// against its exact release index in the read-only verifier. The credentialed
// writer rechecks the complete static plan against the verified checkout and
// artifact, but must not fetch/evaluate native metadata. Its caller must bind
// the artifact to successful independent verification and the exact Git base.
func verifyGentooRetirementWire(ctx context.Context, supplier Supplier, base, candidate fs.FS, config, baseSHA string, fetcher g2.ManifestFetcher, verify bool) ([]string, error) {
	if !gentooRetirementBasePattern.MatchString(baseSHA) {
		return nil, fmt.Errorf("invalid verified base")
	}
	files, err := load(base, config)
	if err != nil {
		return nil, err
	}
	sources, err := sourceRepositories(files, io.Discard)
	if err != nil {
		return nil, err
	}
	owners, err := gentooReceiverOwners(files, sources)
	if err != nil {
		return nil, err
	}
	var removes []string
	seen := map[string]bool{}
	err = fs.WalkDir(candidate, gentooRetirementDirectory, func(filename string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := fs.Lstat(candidate, filename)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > 1024*1024 {
			return fmt.Errorf("invalid or oversized retirement sidecar %s", filename)
		}
		data, err := retentionReadRegular(candidate, filename)
		if err != nil {
			return err
		}
		plan, err := decodeGentooRetirementPlan(data)
		if err != nil {
			return err
		}
		_, valid := retentionRecipeVersion(plan.Package, plan.Incoming)
		if !valid || filename != path.Join(gentooRetirementDirectory, plan.Package+".json") || seen[plan.Package] {
			return fmt.Errorf("invalid or repeated retirement sidecar %s", filename)
		}
		seen[plan.Package] = true
		if !slices.ContainsFunc(sources, func(repo string) bool { return strings.EqualFold(repo, plan.Producer) }) {
			return fmt.Errorf("retirement producer is not a trusted receiver source")
		}
		if owners != nil && !strings.EqualFold(owners[plan.Package], plan.Producer) {
			return fmt.Errorf("retirement package is not registered to the producer")
		}
		if owners == nil {
			if err := verifyGentooOwnership(base, plan.Producer, plan.Package, true); err != nil {
				return err
			}
		}
		source := plan.SourceFile
		sourceName := path.Base(source.Path)
		sourceVars := g2.ParseEbuildVariables(sourceName)
		incomingVars := g2.ParseEbuildVariables(plan.Incoming)
		if source.Target != "ebuild" || !permittedEbuild(source.Path) || path.Dir(source.Path) != plan.Package ||
			!namePattern.MatchString(source.Asset) || !retirementSHA256.MatchString(source.SHA256) ||
			sourceVars["PV"] != incomingVars["PV"] || sourceVars["PV"] != strings.TrimPrefix(plan.SourceTag, "v") {
			return fmt.Errorf("retirement source index identity mismatch")
		}
		incoming, err := retentionReadRegular(candidate, path.Join(plan.Package, plan.Incoming))
		if err != nil {
			return err
		}
		if digest(incoming) != source.SHA256 {
			return fmt.Errorf("retirement incoming recipe differs from indexed source")
		}
		// The source recipe has no revision; verify the same revision decision
		// as normal receiver installation, rather than trusting a staged -rN.
		category, name, _ := strings.Cut(plan.Package, "/")
		decision, err := g2.SelectEbuildRevision(g2.SelectEbuildRevisionRequest{
			FS: base, PkgDir: plan.Package, Category: category, PackageName: name,
			BaseVersion: sourceVars["PV"], CandidateFilename: sourceName, CandidateContent: incoming,
			OverwritePolicy: g2.OverwriteNever, CompareOptions: g2.EbuildCompareOptions{IgnoreGeneratedHeader: true},
		})
		if err != nil {
			return err
		}
		if decision.TargetFilename != plan.Incoming {
			return fmt.Errorf("retirement incoming revision differs from independent decision")
		}
		if verify {
			rel, idx, err := receiverIndexAt(ctx, supplier, plan.Producer, plan.SourceTag)
			if err != nil {
				return err
			}
			if rel.Tag != plan.SourceTag || rel.Draft || rel.Prerelease || idx.Version != 1 {
				return fmt.Errorf("retirement source release is not available")
			}
			var matches []File
			for _, record := range idx.Files {
				if record.Target == "ebuild" && path.Dir(record.Path) == plan.Package {
					matches = append(matches, record)
				}
			}
			if len(matches) != 1 || matches[0] != source {
				return fmt.Errorf("retirement source index does not authenticate exact recipe")
			}
			if _, err := chooseAsset(rel.Assets, source.Asset); err != nil {
				return err
			}
			buf := &boundedArchiveBuffer{max: 1024 * 1024}
			if err := supplier.Download(ctx, plan.Producer, rel.Tag, source.Asset, buf); err != nil {
				return err
			}
			if digest(buf.buffer.Bytes()) != source.SHA256 {
				return fmt.Errorf("retirement source asset checksum mismatch")
			}
		}
		scratchDir, err := os.MkdirTemp("", "gentoo-retirement-verify-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(scratchDir)
		scratch, err := os.OpenRoot(scratchDir)
		if err != nil {
			return err
		}
		defer scratch.Close()
		if err := verifyGentooRetirementPlan(base, candidate, scratch, baseSHA, plan.Producer, plan.Package, plan.Incoming, source.SHA256, plan); err != nil {
			return err
		}
		if verify {
			if err := verifyGentooRetirementManifest(base, scratch, plan.Package, fetcher); err != nil {
				return err
			}
		}
		for _, evidence := range plan.Retirements {
			removes = append(removes, path.Join(plan.Package, evidence.Retired))
			if evidence.CacheSHA256 != "" {
				removes = append(removes, path.Join("metadata/md5-cache", category, strings.TrimSuffix(evidence.Retired, ".ebuild")))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(removes) == 0 {
		return nil, fmt.Errorf("retirement artifact contains no verified deletions")
	}
	slices.Sort(removes)
	return removes, nil
}

// GentooRetirement is a subcommand `pull-packager gentoo-retirement` -- Verify a staged retirement sidecar and print exact deletion paths (NUL-separated).
// Flags:
//
//	mode: --mode (default: "verify")
//	config: --config (default: ".pull-packaging.txtar")
//	candidate: --candidate (required)
//	verifiedBase: --verified-base (required)
func GentooRetirement(mode, config, candidate, verifiedBase string) error {
	if mode != "verify" && mode != "writer-plan" {
		return fmt.Errorf("unknown retirement verification mode %q", mode)
	}
	removes, err := verifyGentooRetirementWire(context.Background(), githubSupplier{}, os.DirFS("."), os.DirFS(candidate), config, verifiedBase, g2.DefaultManifestFetcher{}, mode == "verify")
	if err != nil {
		return err
	}
	for _, filename := range removes {
		if _, err := fmt.Fprintf(os.Stdout, "%s\x00", filename); err != nil {
			return err
		}
	}
	return nil
}
