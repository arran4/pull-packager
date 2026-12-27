// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/arran4/g2"
)

type gentooReceiverCandidate struct {
	repo, tag     string
	validationErr error
	file          File
	metadata      *File
}

func pullGentoo(ctx context.Context, supplier Supplier, base fs.FS, sources []string, output string, fetcher g2.ManifestFetcher, owners map[string]string, metadataPolicy gentooMetadataPolicy) error {
	return pullGentooWithPortage(ctx, supplier, base, sources, output, fetcher, owners, metadataPolicy, nil, "")
}

func pullGentooWithPortage(ctx context.Context, supplier Supplier, base fs.FS, sources []string, output string, fetcher g2.ManifestFetcher, owners map[string]string, metadataPolicy gentooMetadataPolicy, portage g2.PortageContext, reposConf string) error {
	root, err := openOutput(output)
	if err != nil {
		return err
	}
	defer root.Close()
	layout, err := receiverGentooLayout(base)
	if err != nil {
		return err
	}
	var failures []error
	candidates := map[string][]gentooReceiverCandidate{}
	var packages []string
	for _, repo := range sources {
		rel, idx, err := receiverIndex(ctx, supplier, repo)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", repo, err))
			continue
		}
		metadata, err := gentooMetadataFiles(idx)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", repo, err))
			continue
		}
		for _, file := range idx.Files {
			if file.Target != "ebuild" {
				continue
			}
			if !permittedEbuild(file.Path) {
				failures = append(failures, fmt.Errorf("%s: invalid ebuild candidate %q (%s)", repo, file.Path, rel.Tag))
				continue
			}
			pkg := path.Dir(file.Path)
			if owners != nil {
				owner, selected := owners[pkg]
				if !selected {
					continue
				}
				if !strings.EqualFold(owner, repo) {
					failures = append(failures, fmt.Errorf("%s: %s is owned by %s", repo, pkg, owner))
					continue
				}
			}
			if len(candidates[pkg]) == 0 {
				packages = append(packages, pkg)
			}
			var validationErr error
			var companion *File
			if m, ok := metadata[pkg]; ok {
				companion = &m
				if _, err := chooseAsset(rel.Assets, m.Asset); err != nil {
					validationErr = fmt.Errorf("missing declared metadata asset %s: %w", m.Asset, err)
				}
			}
			if g2.ParseEbuildVariables(path.Base(file.Path))["PV"] != strings.TrimPrefix(rel.Tag, "v") || !namePattern.MatchString(file.Asset) {
				validationErr = fmt.Errorf("invalid ebuild candidate %q (%s)", file.Path, rel.Tag)
			} else if validationErr == nil {
				_, validationErr = chooseAsset(rel.Assets, file.Asset)
			}
			candidates[pkg] = append(candidates[pkg], gentooReceiverCandidate{
				repo: repo, tag: rel.Tag, file: file, metadata: companion, validationErr: validationErr,
			})
		}
	}
	slices.Sort(packages)
	for _, pkg := range packages {
		claims := candidates[pkg]
		if len(claims) != 1 {
			failures = append(failures, fmt.Errorf("%s: multiple Gentoo candidates claim the package directory", pkg))
			continue
		}
		candidate := claims[0]
		if candidate.validationErr != nil {
			failures = append(failures, fmt.Errorf("%s (%s): %w", pkg, candidate.repo, candidate.validationErr))
			continue
		}
		if err := stageGentooPackage(ctx, supplier, base, root, pkg, candidate, layout, fetcher, owners == nil, metadataPolicy, portage, reposConf); err != nil {
			failures = append(failures, fmt.Errorf("%s (%s): %w", pkg, candidate.repo, err))
		}
	}
	return errors.Join(failures...)
}

// gentooReceiverOwners returns nil for a receiver using the trusted source
// list alone and a package allowlist when the optional TXTAR member is present.
func gentooReceiverOwners(config map[string][]byte, sources []string) (map[string]string, error) {
	const name = "gentoo-packages.txt"
	body, ok := config[name]
	if !ok {
		return nil, nil
	}
	owners := map[string]string{}
	for i, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, fmt.Errorf("%s:%d: expected category/package and owner/repository", name, i+1)
		}
		pkg, owner := fields[0], fields[1]
		category, pn, found := strings.Cut(pkg, "/")
		if !found || !validGentooIdentity(category, pn) {
			return nil, fmt.Errorf("%s:%d: invalid Gentoo package %q", name, i+1, pkg)
		}
		if !slices.ContainsFunc(sources, func(repo string) bool { return strings.EqualFold(repo, owner) }) {
			return nil, fmt.Errorf("%s:%d: %s is missing from receiver sources", name, i+1, owner)
		}
		if _, exists := owners[pkg]; exists {
			return nil, fmt.Errorf("%s:%d: duplicate owner for %s", name, i+1, pkg)
		}
		owners[pkg] = owner
	}
	return owners, nil
}

func receiverGentooLayout(base fs.FS) (*g2.LayoutConf, error) {
	f, err := base.Open("metadata/layout.conf")
	if err != nil {
		return nil, fmt.Errorf("Gentoo receiver requires metadata/layout.conf: %w", err)
	}
	defer f.Close()
	layout, err := g2.ParseLayoutConfFromReader(f)
	if err != nil {
		return nil, err
	}
	if value := layout.GetValue("thin-manifests"); value != "" && value != "true" && value != "false" {
		return nil, fmt.Errorf("invalid thin-manifests value %q", value)
	}
	return layout, nil
}

func stageGentooPackage(ctx context.Context, supplier Supplier, base fs.FS, output *os.Root, pkg string, candidate gentooReceiverCandidate, layout *g2.LayoutConf, fetcher g2.ManifestFetcher, sourceOnly bool, metadataPolicy gentooMetadataPolicy, portage g2.PortageContext, reposConf string) error {
	buf := &boundedArchiveBuffer{max: 1024 * 1024}
	if err := supplier.Download(ctx, candidate.repo, candidate.tag, candidate.file.Asset, buf); err != nil {
		return err
	}
	content := buf.buffer.Bytes()
	if digest(content) != candidate.file.SHA256 {
		return fmt.Errorf("checksum mismatch: %s", candidate.file.Asset)
	}
	retention, err := gentooRecipeRetention(content)
	if err != nil {
		return err
	}
	if retention.Keep > 0 {
		return fmt.Errorf("Gentoo version retirement requires verified deletion publication")
	}

	owner, atom, err := gentooRecipeProvenance(content)
	if err != nil {
		return err
	}
	if owner != "" && (!strings.EqualFold(owner, candidate.repo) || atom != pkg) {
		return fmt.Errorf("ebuild provenance does not match index path and configured producer")
	}
	if sourceOnly {
		if err := verifyGentooOwnership(base, candidate.repo, pkg, owner != ""); err != nil {
			return err
		}
	}

	var producerMetadata []byte
	if candidate.metadata != nil {
		if owner == "" {
			return fmt.Errorf("producer metadata requires matching recipe provenance")
		}
		buf := &boundedArchiveBuffer{max: 1024 * 1024}
		if err := supplier.Download(ctx, candidate.repo, candidate.tag, candidate.metadata.Asset, buf); err != nil {
			return err
		}
		producerMetadata = buf.buffer.Bytes()
		if digest(producerMetadata) != candidate.metadata.SHA256 {
			return fmt.Errorf("checksum mismatch: %s", candidate.metadata.Asset)
		}
		if err := validateProducerGentooMetadata(producerMetadata, candidate.repo); err != nil {
			return fmt.Errorf("producer metadata: %w", err)
		}
	}
	scratch, err := os.MkdirTemp(output.Name(), ".gentoo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	// Use the same package snapshot for G2 preflight and its filesystem apply.
	snapshot, err := os.OpenRoot(scratch)
	if err != nil {
		return err
	}
	defer snapshot.Close()
	if err := copyGentooPackage(base, snapshot, pkg); err != nil {
		return err
	}
	metadataChanged, err := stageGentooMetadata(base, snapshot, pkg, candidate.repo, metadataPolicy, producerMetadata)
	if err != nil {
		return err
	}
	category, name, _ := strings.Cut(pkg, "/")
	hashes := layout.GetValuesAsSlice("manifest-hashes")
	if len(hashes) == 0 {
		hashes = []string{g2.HashBlake2b, g2.HashSha512}
	}
	for _, hash := range layout.GetValuesAsSlice("manifest-required-hashes") {
		if !slices.Contains(hashes, hash) {
			return fmt.Errorf("required Manifest hash %s is missing from manifest-hashes", hash)
		}
	}
	original, previous, err := stageGentooDistManifest(snapshot, pkg, hashes)
	if err != nil {
		return err
	}
	opts := g2.InstallEbuildOptions{
		RepoDir: scratch, Category: category, PackageName: name, CandidateFilename: path.Base(candidate.file.Path),
		CandidateContent: content, CacheMode: g2.InstallCacheNone, Hashes: hashes,
		VerifyContent: g2.VerifyContentNew, ManifestFetcher: fetcher, LintFunc: lintGentooCandidate,
	}
	managedCache := slices.Contains(layout.GetValuesAsSlice("cache-formats"), "md5-dict")
	if managedCache {
		if err := copyGentooCacheContext(base, snapshot); err != nil {
			return err
		}
		opts.CacheMode = g2.InstallCacheStrict
		opts.UsePortage = true
		opts.RequirePortageMetadata = true
		opts.ResolveEclasses = true
		opts.PortageContext = portage
		opts.ReposConfPath = reposConf
	}
	result, err := g2.InstallEbuild(opts)
	if err != nil {
		return err
	}
	manifestChanged, err := applyGentooManifestPolicy(snapshot, pkg, result.ManifestResult.Manifest, previous, original, layout.ThinManifests(), hashes)
	if err != nil {
		return err
	}
	cacheChanged := false
	if managedCache {
		if result.CacheStatus != "updated" && result.CacheStatus != "unchanged" {
			return fmt.Errorf("authoritative cache unavailable for %s: %s", pkg, result.CacheStatus)
		}
		cacheChanged, err = stageGentooCache(base, snapshot, output, pkg, path.Base(result.TargetEbuildPath), layout)
		if err != nil {
			return err
		}
	}
	recipeChanged := slices.ContainsFunc(result.ApplyReport.Completed, func(m g2.MutationRecord) bool { return m.Kind != "manifest" && m.Kind != "cache" })
	if managedCache && recipeChanged && !cacheChanged {
		// A pre-existing byte-identical orphan cache does not replace the
		// required candidate sidecar for a newly staged recipe.
		cache := path.Join("metadata/md5-cache", category, strings.TrimSuffix(path.Base(result.TargetEbuildPath), ".ebuild"))
		body, err := snapshot.ReadFile(cache)
		if err != nil {
			return err
		}
		if err := output.MkdirAll(path.Dir(cache), 0755); err != nil {
			return err
		}
		if err := output.WriteFile(cache, body, 0644); err != nil {
			return err
		}
	}
	if !metadataChanged && !manifestChanged && !cacheChanged && !recipeChanged {
		return nil
	}
	if err := output.MkdirAll(category, 0755); err != nil {
		return err
	}
	staged := filepath.Join(filepath.Base(scratch), filepath.FromSlash(pkg))
	return output.Rename(staged, pkg)
}

func lintGentooCandidate(_, _, _, _ string, ebuild *g2.Ebuild, _ *g2.Manifest, _ *g2.PkgMetadata) ([]g2.InstallLintFinding, error) {
	if ebuild.Vars["LICENSE"] == "" || ebuild.Vars["EAPI"] == "" {
		return nil, fmt.Errorf("ebuild requires LICENSE and EAPI")
	}
	if inherited := ebuild.Vars["INHERITED"]; inherited != "" {
		return nil, fmt.Errorf("cannot verify SRC_URI for inherited eclasses (%s): staged eclass evaluation is required", inherited)
	}
	if !ebuild.IsSrcUriAuthoritative() || len(ebuild.SrcUri) == 0 {
		return nil, fmt.Errorf("ebuild requires a statically authoritative SRC_URI")
	}
	for _, uri := range ebuild.SrcUri {
		if !safeSourceURL(uri.URL) || !namePattern.MatchString(uri.Filename) {
			return nil, fmt.Errorf("invalid Gentoo source URL or distfile name")
		}
	}
	return nil, nil
}

func copyGentooPackage(base fs.FS, snapshot *os.Root, pkg string) error {
	for _, dir := range []string{path.Dir(pkg), pkg} {
		info, err := fs.Lstat(base, dir)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%s is not a regular directory", dir)
		}
	}
	return fs.WalkDir(base, pkg, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return snapshot.MkdirAll(name, 0755)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported file type: %s", name)
		}
		data, err := fs.ReadFile(base, name)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return snapshot.WriteFile(name, data, info.Mode().Perm())
	})
}
