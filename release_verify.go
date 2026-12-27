// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const verificationFile = "release-verification.json"
const evidenceLimit = 4 * 1024 * 1024

type ReleaseVerification struct {
	Invocations  []ReleaseInvocation `json:"invocations"`
	IndexTargets []string            `json:"index-targets"`
}
type ReleaseInvocation struct {
	ID             string   `json:"id"`
	Config         string   `json:"config"`
	Project        string   `json:"project"`
	Checksum       string   `json:"checksum"`
	RunnerOS       string   `json:"runner-os"`
	RequiredAssets []string `json:"required-assets"`
}
type goReleaserMetadata struct {
	Project string `json:"project_name"`
	Tag     string `json:"tag"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Runtime struct {
		OS string `json:"goos"`
	} `json:"runtime"`
}
type goReleaserArtifact struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// VerifyRelease is a subcommand `pull-packager verify-release` -- Verify a complete draft using declared build invocations.
// Flags:
//
//	config: --config (default: ".pull-packaging.txtar")
//	tag: --tag
//	evidence: --evidence (default: "evidence") Directory containing each invocation's metadata, artifacts and checksum manifest
//	candidate: --candidate Expected generated recipe candidate required for indexed verification
//	indexed: --indexed Verify the recipe index and exact candidate in addition to native assets
func VerifyRelease(config, tag, evidence, candidate string, indexed bool) error {
	var staged fs.FS
	if candidate != "" {
		staged = os.DirFS(candidate)
	}
	return verifyRelease(context.Background(), githubSupplier{}, os.DirFS(evidence), staged, os.Getenv("GITHUB_REPOSITORY"), config, tag, os.Getenv("PULL_PACKAGER_SOURCE_REF"), indexed)
}

func readVerificationFile(f fs.FS, p string) ([]byte, error) {
	info, err := fs.Stat(f, p)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > evidenceLimit {
		return nil, fmt.Errorf("invalid evidence size or type: %s", p)
	}
	return fs.ReadFile(f, p)
}
func readEvidence(f fs.FS, p string, out any) error {
	b, err := readVerificationFile(f, p)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("parse %s: %w", p, err)
	}
	return nil
}
func downloadSmall(ctx context.Context, s Supplier, repo string, rel ReleaseInfo, name string) ([]byte, error) {
	if _, err := chooseAsset(rel.Assets, name); err != nil {
		return nil, err
	}
	buf := &boundedArchiveBuffer{max: evidenceLimit}
	if err := s.Download(ctx, repo, rel.Tag, name, buf); err != nil {
		return nil, err
	}
	return buf.buffer.Bytes(), nil
}
func manifestHashes(raw []byte) (map[string]string, error) {
	hashes := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 2 {
			return nil, fmt.Errorf("invalid checksum record")
		}
		h, name := fields[0], fields[1]
		if len(h) != 64 || strings.ToLower(h) != h || !namePattern.MatchString(name) {
			return nil, fmt.Errorf("invalid checksum record")
		}
		if _, err := hex.DecodeString(h); err != nil {
			return nil, err
		}
		if _, exists := hashes[name]; exists {
			return nil, fmt.Errorf("duplicate checksum asset %s", name)
		}
		hashes[name] = h
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(hashes) == 0 {
		return nil, fmt.Errorf("empty checksum manifest")
	}
	return hashes, nil
}
func verifyReleaseDigest(ctx context.Context, s Supplier, repo string, rel ReleaseInfo, name, digest string) error {
	if _, err := chooseAsset(rel.Assets, name); err != nil {
		return err
	}
	h := sha256.New()
	if err := s.Download(ctx, repo, rel.Tag, name, h); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != digest {
		return fmt.Errorf("release asset checksum mismatch: %s", name)
	}
	return nil
}

func verifyRelease(ctx context.Context, s Supplier, evidence, staged fs.FS, repo, config, tag, sourceRef string, indexed bool) error {
	if tag == "" {
		return fmt.Errorf("release tag required")
	}
	rel, err := s.Release(ctx, repo, tag)
	if err != nil {
		return err
	}
	if !rel.Draft || rel.Tag != tag {
		return fmt.Errorf("verification requires the exact draft release")
	}
	resolver, ok := s.(ReleaseSourceRefSupplier)
	if !ok {
		return fmt.Errorf("supplier cannot resolve immutable release commit")
	}
	if sourceRef == "" {
		sourceRef, err = resolver.ReleaseTagCommit(ctx, repo, tag)
		if err != nil {
			return fmt.Errorf("specify a source ref for the draft: %w", err)
		}
	}
	commit, err := releaseSourceRef(ctx, s, repo, rel, sourceRef)
	if err != nil {
		return err
	}
	files, err := sourceConfig(ctx, s, nil, repo, commit, config, true)
	if err != nil {
		return err
	}
	var plan ReleaseVerification
	if err = json.Unmarshal(files[verificationFile], &plan); err != nil {
		return fmt.Errorf("read release verification configuration: %w", err)
	}
	if len(plan.Invocations) == 0 {
		return fmt.Errorf("no declared release invocations")
	}
	reader, ok := s.(FileSupplier)
	if !ok {
		return fmt.Errorf("supplier cannot read source files")
	}
	seen, owners := map[string]bool{}, map[string]string{}
	version := strings.TrimPrefix(tag, "v")
	for _, inv := range plan.Invocations {
		if !namePattern.MatchString(inv.ID) || seen[inv.ID] || !namePattern.MatchString(strings.TrimPrefix(inv.Config, ".")) || !namePattern.MatchString(inv.Project) || !namePattern.MatchString(inv.Checksum) || inv.RunnerOS == "" || len(inv.RequiredAssets) == 0 {
			return fmt.Errorf("invalid/duplicate invocation %q", inv.ID)
		}
		seen[inv.ID] = true
		configBytes, err := reader.ReadFile(ctx, repo, commit, inv.Config)
		if err != nil {
			return err
		}
		var declared struct {
			Project  string `yaml:"project_name"`
			Checksum struct {
				Name string `yaml:"name_template"`
			} `yaml:"checksum"`
		}
		if err = yaml.Unmarshal(configBytes, &declared); err != nil {
			return err
		}
		if declared.Project != inv.Project || declared.Checksum.Name != inv.Checksum {
			return fmt.Errorf("invocation %s does not match immutable GoReleaser config", inv.ID)
		}
		var meta goReleaserMetadata
		if err = readEvidence(evidence, path.Join(inv.ID, "metadata.json"), &meta); err != nil {
			return err
		}
		if meta.Project != inv.Project || meta.Tag != tag || meta.Version != version || meta.Commit != commit || meta.Runtime.OS != inv.RunnerOS {
			return fmt.Errorf("invocation %s metadata identity mismatch", inv.ID)
		}
		var artifacts []goReleaserArtifact
		if err = readEvidence(evidence, path.Join(inv.ID, "artifacts.json"), &artifacts); err != nil {
			return err
		}
		names := map[string]int{}
		checksumRecords := 0
		for _, a := range artifacts {
			if a.Type != "" {
				names[a.Name]++
			}
			if a.Type == "Checksum" && a.Name == inv.Checksum {
				checksumRecords++
			}
		}
		if names[inv.Checksum] != 1 || checksumRecords != 1 {
			return fmt.Errorf("invocation %s checksum missing or ambiguous in build evidence", inv.ID)
		}
		if owners[inv.Checksum] != "" {
			return fmt.Errorf("duplicate checksum owner %s", inv.Checksum)
		}
		owners[inv.Checksum] = inv.ID
		raw, err := downloadSmall(ctx, s, repo, rel, inv.Checksum)
		if err != nil {
			return err
		}
		built, err := readVerificationFile(evidence, path.Join(inv.ID, inv.Checksum))
		if err != nil {
			return err
		}
		if !bytes.Equal(raw, built) {
			return fmt.Errorf("uploaded checksum manifest differs from build: %s", inv.Checksum)
		}
		hashes, err := manifestHashes(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", inv.Checksum, err)
		}
		for _, pattern := range inv.RequiredAssets {
			name := strings.ReplaceAll(pattern, "{version}", version)
			if hashes[name] == "" || names[name] != 1 {
				return fmt.Errorf("invocation %s missing/ambiguous required asset %s", inv.ID, name)
			}
		}
		for _, a := range artifacts {
			if (a.Type == "Archive" || a.Type == "Linux Package" || a.Type == "Source") && hashes[a.Name] == "" {
				return fmt.Errorf("invocation %s has unchecked build artifact %s", inv.ID, a.Name)
			}
		}
		ordered := make([]string, 0, len(hashes))
		for name := range hashes {
			ordered = append(ordered, name)
		}
		sort.Strings(ordered)
		for _, name := range ordered {
			digest := hashes[name]
			if names[name] != 1 || owners[name] != "" || name == indexName {
				return fmt.Errorf("asset %s has missing/ambiguous/duplicate invocation ownership", name)
			}
			owners[name] = inv.ID
			if err = verifyReleaseDigest(ctx, s, repo, rel, name, digest); err != nil {
				return err
			}
		}
	}
	if !indexed {
		return verifyReleaseOwnership(rel, owners)
	}
	if staged == nil {
		return fmt.Errorf("indexed verification requires the expected generated candidate")
	}
	raw, err := downloadSmall(ctx, s, repo, rel, indexName)
	if err != nil {
		return err
	}
	var idx, expected Index
	if err = json.Unmarshal(raw, &idx); err != nil {
		return err
	}
	if err = readEvidence(staged, indexName, &expected); err != nil {
		return err
	}
	if idx.Version != 1 || idx.Repository != repo || idx.Tag != tag || expected.Version != idx.Version || expected.Repository != idx.Repository || expected.Tag != idx.Tag {
		return fmt.Errorf("index identity mismatch")
	}
	sort.Slice(idx.Files, func(i, j int) bool { return idx.Files[i].Asset < idx.Files[j].Asset })
	sort.Slice(expected.Files, func(i, j int) bool { return expected.Files[i].Asset < expected.Files[j].Asset })
	if len(idx.Files) == 0 || len(expected.Files) != len(idx.Files) {
		return fmt.Errorf("index file count mismatch")
	}
	if _, err := gentooMetadataFiles(idx); err != nil {
		return err
	}
	targets, paths := map[string]bool{}, map[string]bool{}
	for i, f := range idx.Files {
		if f != expected.Files[i] || owners[f.Asset] != "" || paths[f.Path] || f.Asset == indexName || !namePattern.MatchString(f.Asset) || !permitted(f.Target, f.Path) {
			return fmt.Errorf("index does not match expected candidate or contains conflicting entry: %s", f.Asset)
		}
		owners[f.Asset] = "index"
		paths[f.Path] = true
		if f.Target == gentooMetadataTarget {
			targets["ebuild"] = true
		} else {
			targets[f.Target] = true
		}
		if err = verifyReleaseDigest(ctx, s, repo, rel, f.Asset, f.SHA256); err != nil {
			return err
		}
	}
	if len(plan.IndexTargets) == 0 || len(plan.IndexTargets) != len(targets) {
		return fmt.Errorf("index target set mismatch")
	}
	for _, target := range plan.IndexTargets {
		if !targets[target] {
			return fmt.Errorf("missing index target %s", target)
		}
		delete(targets, target)
	}
	owners[indexName] = "index"
	return verifyReleaseOwnership(rel, owners)
}

func verifyReleaseOwnership(rel ReleaseInfo, owners map[string]string) error {
	for _, a := range rel.Assets {
		if owners[a.Name] == "" {
			return fmt.Errorf("unverified release asset %s", a.Name)
		}
	}
	return nil
}
