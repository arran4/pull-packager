// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"sort"
	"strings"
	"testing/fstest"

	"github.com/arran4/g2"
)

// SourceArchiveSupplier is optional; custom source templates may supply their own URL.
type SourceArchiveSupplier interface {
	SourceArchiveURL(repository, tag string) (string, error)
}

//go:embed gentoo-licenses.json
var gentooLicenseData []byte

// Temporary adapter: replace with the released identity validator from
// https://github.com/arran4/g2/issues/650.
// G2's strict repository-qualified atom validator is currently the public
// entry point for category/package syntax. The staging qualifier is never
// emitted; actual category membership is checked by the receiving overlay.
func validGentooIdentity(category, name string) bool {
	atom := category + "/" + name
	qualified, err := g2.QualifyAtomForRepo(atom, "staging")
	return err == nil && qualified == atom+"::staging" &&
		!strings.ContainsAny(atom, ":[]<>!=~") && !strings.ContainsAny(category, "/") && !strings.ContainsAny(name, "/")
}

// Accept stable Gentoo versions, not prerelease suffixes or overlay revisions.
func stableGentooVersion(version string) bool {
	v := g2.ParseGentooVersion(version)
	if !v.IsValid || v.Revision != 0 || v.String() != version {
		return false
	}
	for _, suffix := range v.Suffixes {
		if suffix.Name != "p" {
			return false
		}
	}
	return true
}

func permittedEbuild(p string) bool {
	if !fs.ValidPath(p) || strings.Contains(p, "\\") {
		return false
	}
	parts := strings.Split(p, "/")
	if len(parts) != 3 || !validGentooIdentity(parts[0], parts[1]) {
		return false
	}
	vars := g2.ParseEbuildVariables(parts[2])
	return vars["PN"] == parts[1] && stableGentooVersion(vars["PV"]) &&
		vars["PVR"] == vars["PV"] && parts[2] == vars["PF"]+".ebuild"
}

// An explicit override is already a native Gentoo license expression.
func gentooLicense(spdx, override string) (string, error) {
	if override != "" {
		return override, nil
	}
	var mapping map[string]string
	if err := json.Unmarshal(gentooLicenseData, &mapping); err != nil {
		return "", fmt.Errorf("decode embedded Gentoo license mapping: %w", err)
	}
	if license := mapping[spdx]; license != "" {
		return license, nil
	}
	return "", fmt.Errorf("Gentoo license requires explicit target override for %q", spdx)
}

// The shared decoder also recognises prefixes. Require a complete filename
// token before using its result to advertise a binary architecture or OS.
func gentooFilenameToken(filename, token string) bool {
	if token == "" {
		return false
	}
	for offset := 0; offset < len(filename); {
		i := strings.Index(filename[offset:], token)
		if i < 0 {
			return false
		}
		i += offset
		end := i + len(token)
		if (i == 0 || strings.ContainsRune("-_.", rune(filename[i-1]))) &&
			(end == len(filename) || strings.ContainsRune("-_.", rune(filename[end]))) {
			return true
		}
		offset = i + 1
	}
	return false
}

// Gentoo uses the original filename decoder's keywords, not the reduced
// cross-platform aliases used by Homebrew and other package generators.
func gentooPlatform(a Asset, project, tag string) (Asset, error) {
	meanings := GenerateWordMeanings(project, []string{strings.TrimPrefix(tag, "v")}, []string{tag})
	// Go release architecture spellings that are not exact decoder aliases.
	meanings["386"] = &FilenamePartMeaning{Keyword: "~x86"}
	meanings["armv5"] = &FilenamePartMeaning{Keyword: "~arm"}
	meanings["riscv64"] = &FilenamePartMeaning{Keyword: "~riscv"}
	var osName, keyword string
	for _, part := range DecodeFilename(GroupAndSort(meanings), a.Name) {
		if part.ProjectName || part.Version || part.Tag || !gentooFilenameToken(a.Name, part.Captured) {
			continue
		}
		if part.OS != "" {
			if osName != "" && osName != part.OS {
				return a, fmt.Errorf("ambiguous OS in Gentoo asset %s", a.Name)
			}
			osName = part.OS
		}
		if part.Keyword != "" {
			if keyword != "" && keyword != part.Keyword {
				return a, fmt.Errorf("ambiguous architecture in Gentoo asset %s", a.Name)
			}
			keyword = part.Keyword
		}
	}
	if a.OS == "" {
		a.OS = osName
	} else if osName != "" && a.OS != osName {
		return a, fmt.Errorf("conflicting OS in Gentoo asset %s", a.Name)
	}
	if a.Arch != "" {
		// Legacy generic aliases are accepted only for matching metadata.
		arch := a.Arch
		if arch == "intel" {
			arch = "amd64"
		}
		if arch == "arm" && keyword == "~arm64" {
			arch = "arm64"
		}
		meaning := meanings[arch]
		if meaning == nil || meaning.Keyword == "" || (keyword != "" && keyword != meaning.Keyword) {
			return a, fmt.Errorf("conflicting or unknown architecture in Gentoo asset %s", a.Name)
		}
		keyword = meaning.Keyword
	}
	a.GentooArch = strings.TrimPrefix(keyword, "~")
	return a, nil
}

func gentooCandidateAssets(assets []Asset, project, tag string) []string {
	var names []string
	for _, asset := range assets {
		a, err := gentooPlatform(asset, project, tag)
		if err == nil && a.OS == "linux" && a.GentooArch != "" && strings.HasSuffix(a.Name, ".tar.gz") {
			names = append(names, a.Name)
		}
	}
	return names
}

// Resolve Pull Packager defaults and validate the compatibility contract before
// delegating default binary rendering to the shared library.
func gentooBinaryDefaults(cfg *Target, assets []Asset) error {
	if cfg.EAPI == "" {
		cfg.EAPI = "8"
	}
	if cfg.EAPI != "8" {
		return fmt.Errorf("default binary ebuild supports EAPI 8")
	}
	if cfg.Bindir == "" {
		cfg.Bindir = "/usr/bin"
	}
	if cfg.Bindir != "/usr/bin" && cfg.Bindir != "/opt/bin" {
		return fmt.Errorf("Gentoo bindir must be /usr/bin or /opt/bin; other layouts require a custom template")
	}
	if cfg.Slot == "" {
		cfg.Slot = "0"
	}
	if cfg.Restrict == nil {
		value := "strip test"
		cfg.Restrict = &value
	}
	available := map[string]bool{}
	for _, asset := range assets {
		available[asset.GentooArch] = true
	}
	if len(cfg.Keywords) == 0 {
		for arch := range available {
			cfg.Keywords = append(cfg.Keywords, "~"+arch)
		}
		sort.Strings(cfg.Keywords)
	} else {
		seen := map[string]bool{}
		for _, keyword := range cfg.Keywords {
			arch := strings.TrimPrefix(keyword, "~")
			if !available[arch] || seen[arch] {
				return fmt.Errorf("Gentoo keyword %q does not identify a unique selected architecture", keyword)
			}
			seen[arch] = true
		}
		if len(seen) != len(available) {
			return fmt.Errorf("Gentoo keywords must cover every selected architecture")
		}
	}
	if cfg.Dobin == nil {
		cfg.Dobin = append([]string(nil), cfg.BinaryNames()...)
	}
	for _, items := range [][]string{cfg.Dobin, cfg.Dosbin, cfg.Dodoc, cfg.Doman} {
		for _, item := range items {
			if !fs.ValidPath(item) || item == "." || strings.HasPrefix(item, "-") || strings.ContainsAny(item, "\\\r\n") {
				return fmt.Errorf("invalid Gentoo installation source %q", item)
			}
		}
	}
	return nil
}

func safeSourceURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(s, " \t\r\n\"'$`\\") && u.Fragment == ""
}

func gentooRecipe(ctx context.Context, supplier Supplier, repo string, rel ReleaseInfo, metadata Config, cfg Target, files map[string][]byte, hashes map[string]string, sourceCommit string) (File, []byte, error) {
	fail := func(err error) (File, []byte, error) { return File{}, nil, err }
	if !repoPattern.MatchString(repo) {
		return fail(fmt.Errorf("invalid Gentoo producer repository"))
	}
	if cfg.Category == "" {
		return fail(fmt.Errorf("Gentoo requires an explicit valid category"))
	}
	if cfg.ID == "" {
		cfg.ID = metadata.Name
		if cfg.Type == "binary" {
			cfg.ID += "-bin"
		}
	}
	version := strings.TrimPrefix(rel.Tag, "v")
	if !validGentooIdentity(cfg.Category, cfg.ID) || !stableGentooVersion(version) || cfg.Filename != "" {
		return fail(fmt.Errorf("invalid Gentoo identity or non-stable version"))
	}
	filename := cfg.ID + "-" + version + ".ebuild"
	dest := path.Join(cfg.Category, cfg.ID, filename)
	if !permittedEbuild(dest) {
		return fail(fmt.Errorf("invalid Gentoo destination %s", dest))
	}
	license, err := gentooLicense(metadata.License, cfg.License)
	if err != nil {
		return fail(err)
	}
	if cfg.Binary == "" {
		cfg.Binary = metadata.Name
	}
	if !namePattern.MatchString(cfg.Binary) {
		return fail(fmt.Errorf("invalid binary name"))
	}
	if cfg.ARMVariant != "" && (cfg.Type != "binary" || cfg.Asset != "" || len(cfg.Assets) != 0) {
		return fail(fmt.Errorf("arm-variant requires automatic Gentoo binary asset selection"))
	}
	if cfg.Asset != "" && len(cfg.Assets) > 0 {
		return fail(fmt.Errorf("asset and assets are mutually exclusive"))
	}
	names := append([]string(nil), cfg.Assets...)
	if cfg.Asset != "" {
		names = []string{cfg.Asset}
	}
	var assets []Asset
	var body []byte
	var renderer string
	if cfg.Type == "source" {
		renderer = "ebuild-source/ebuild.tmpl"
		body = files[renderer]
		if len(body) == 0 {
			renderer = "ebuild-source.tmpl"
			body = files[renderer]
		}
		if len(body) == 0 {
			return fail(fmt.Errorf("ebuild-source requires an application-specific template"))
		}
		if len(names) > 1 || (len(names) == 1 && cfg.SourceURL != "") {
			return fail(fmt.Errorf("select one source asset or source-url"))
		}
		if len(names) == 0 && cfg.SourceURL == "" {
			if s, ok := supplier.(SourceArchiveSupplier); ok {
				cfg.SourceURL, err = s.SourceArchiveURL(repo, rel.Tag)
				if err != nil {
					return fail(err)
				}
			}
		}
	} else {
		if cfg.SourceURL != "" {
			return fail(fmt.Errorf("source-url is for source ebuilds"))
		}
		if len(names) == 0 {
			names = gentooCandidateAssets(rel.Assets, metadata.Name, rel.Tag)
			names, err = selectGentooARMVariant(rel.Assets, names, metadata.Name, rel.Tag, cfg.ARMVariant)
			if err != nil {
				return fail(err)
			}
		}
		if len(names) == 0 {
			return fail(fmt.Errorf("no compatible Linux binary archives"))
		}
		renderer = "ebuild-binary/ebuild.tmpl"
		body = files[renderer]
		if len(body) == 0 {
			renderer = "ebuild-binary.tmpl"
			body = files[renderer]
		}
	}
	shared := cfg.Type == "binary" && len(body) == 0
	sort.Strings(names)
	platforms := map[string]bool{}
	for _, name := range names {
		a, err := chooseAsset(rel.Assets, name)
		if err != nil {
			return fail(err)
		}
		if !namePattern.MatchString(a.Name) || !safeSourceURL(a.URL) {
			return fail(fmt.Errorf("invalid Gentoo asset name or URL"))
		}
		if cfg.Type == "binary" {
			a, err = gentooPlatform(a, metadata.Name, rel.Tag)
			if err != nil {
				return fail(err)
			}
			if a.OS != "linux" || a.GentooArch == "" || platforms[a.GentooArch] || !strings.HasSuffix(a.Name, ".tar.gz") {
				return fail(fmt.Errorf("unsupported or duplicate Gentoo binary asset %s", name))
			}
			platforms[a.GentooArch] = true
			// Preserve the generic aliases for existing custom templates.
			a = platform(a)
		} else {
			a = platform(a)
			cfg.SourceURL = a.URL
		}
		if !shared && hashes[name] == "" {
			h := sha256.New()
			if err := supplier.Download(ctx, repo, rel.Tag, name, h); err != nil {
				return fail(err)
			}
			hashes[name] = hex.EncodeToString(h.Sum(nil))
		}
		a.SHA256 = hashes[name]
		assets = append(assets, a)
	}
	if cfg.SourceURL != "" && !safeSourceURL(cfg.SourceURL) {
		return fail(fmt.Errorf("invalid source URL"))
	}
	if cfg.Type == "binary" {
		if err := gentooBinaryDefaults(&cfg, assets); err != nil {
			return fail(err)
		}
	}
	if len(cfg.Dependencies) > 0 {
		cfg.RuntimeDependencies = strings.TrimSpace(cfg.RuntimeDependencies + " " + strings.Join(cfg.Dependencies, " "))
	}
	d := TemplateData{Name: metadata.Name, Description: metadata.Description, Homepage: metadata.Homepage, License: license, Repository: repo, Tag: rel.Tag, Version: version, Target: cfg, Assets: assets}
	if len(assets) != 0 {
		d.Asset = assets[0]
	}
	var data []byte
	if shared {
		renderer = gentooRendererModule
		data, err = sharedGentooBinary(ctx, supplier, repo, rel.Tag, d, hashes)
	} else {
		data, err = render(string(body), d)
	}
	if err != nil {
		return fail(err)
	}
	// The shared renderer owns the recipe body, but Pull Packager owns
	// attribution for the indexed package artifact. Replace only its known
	// leading banner, never arbitrary comments or a licensing statement.
	if shared {
		data = []byte(strings.TrimPrefix(string(data), "# This file was generated by Gentoo Overlay Publisher. DO NOT EDIT.\n"))
	}
	if owner, _, err := gentooRecipeProvenance(data); err != nil || owner != "" {
		return fail(fmt.Errorf("template must not declare reserved Pull Packager ebuild provenance"))
	}
	// Keep the v1 ownership marker unchanged. Descriptive lineage is
	// informational; the receiver verifies the entire indexed recipe.
	if containsGentooLineage(data) {
		return fail(fmt.Errorf("template must not declare reserved Pull Packager lineage"))
	}
	provenance, err := currentGentooLineageHeader(repo, path.Dir(dest), rel.Tag, sourceCommit, renderer)
	if err != nil {
		return fail(err)
	}
	if first, rest, ok := strings.Cut(string(data), "\n"); ok && strings.HasPrefix(first, "# SPDX-License-Identifier:") {
		data = []byte(first + "\n" + provenance + rest)
	} else {
		data = append([]byte(provenance), data...)
	}
	// The released G2 parser verifies the actual rendered shell syntax and
	// identity. Manifest reconciliation is a receiver responsibility.
	ebuild, err := g2.ParseEbuild(fstest.MapFS{filename: {Data: data}}, filename, g2.ParseFull)
	if err != nil {
		return fail(err)
	}
	if _, err := ebuild.ParsedSyntax(); err != nil {
		return fail(err)
	}
	if ebuild.Vars["LICENSE"] == "" || ebuild.Vars["EAPI"] == "" {
		return fail(fmt.Errorf("ebuild requires LICENSE and EAPI"))
	}
	if cfg.Type == "binary" && !ebuild.IsSrcUriAuthoritative() {
		return fail(fmt.Errorf("binary SRC_URI is not statically authoritative"))
	}
	return File{Target: "ebuild", Asset: filename, Path: dest, SHA256: digest(data)}, data, nil
}
