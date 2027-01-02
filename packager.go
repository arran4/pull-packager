// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"text/template"
	"time"

	"github.com/arran4/g2"
	"golang.org/x/tools/txtar"
)

//go:generate go tool gosubc generate --emit-go-generate=false --timestamp=false --project-provenance=false

const indexName = "pull-packager-index.json"

var repoPattern = regexp.MustCompile("^[-A-Za-z0-9_.]+/[-A-Za-z0-9_.]+$")
var namePattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.+-]*$")

type Asset struct {
	Name       string `json:"name"`
	OS         string `json:"os,omitempty"`
	Arch       string `json:"arch,omitempty"`
	URL        string `json:"url"`
	SHA256     string `json:"sha256"`
	Size       int64  `json:"size,omitempty"`
	Digest     string `json:"digest,omitempty"`
	GentooArch string `json:"-"`
}
type ReleaseInfo struct {
	Tag             string  `json:"tagName"`
	Draft           bool    `json:"isDraft"`
	Prerelease      bool    `json:"isPrerelease"`
	Assets          []Asset `json:"assets"`
	CreatedAt       string  `json:"createdAt"`
	PublishedAt     string  `json:"publishedAt"`
	TargetCommitish string  `json:"targetCommitish"`
}

//go:embed defaults/*
var defaults embed.FS

type Config struct {
	Version     int               `json:"version"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Homepage    string            `json:"homepage"`
	License     string            `json:"license"`
	Targets     map[string]Target `json:"targets"`
	autoTargets bool

	GentooMetadata    *GentooMetadataConfig `json:"gentoo-metadata,omitempty"`
	GentooMaintainers *[]GentooMaintainer   `json:"gentoo-maintainers,omitempty"`
}
type Target struct {
	GentooMetadata    *GentooMetadataConfig `json:"gentoo-metadata,omitempty"`
	GentooMaintainers *[]GentooMaintainer   `json:"gentoo-maintainers,omitempty"`

	Dependencies        []string           `json:"dependencies,omitempty"`
	EAPI                string             `json:"eapi,omitempty"`
	Slot                string             `json:"slot,omitempty"`
	Keywords            []string           `json:"keywords,omitempty"`
	Restrict            *string            `json:"restrict,omitempty"`
	IUSE                string             `json:"iuse,omitempty"`
	BuildDependencies   string             `json:"build-dependencies,omitempty"`
	CompileDependencies string             `json:"compile-dependencies,omitempty"`
	Bindir              string             `json:"bindir,omitempty"`
	Dobin               []string           `json:"dobin,omitempty"`
	Dosbin              []string           `json:"dosbin,omitempty"`
	Dodoc               []string           `json:"dodoc,omitempty"`
	Doman               []string           `json:"doman,omitempty"`
	SourceURL           string             `json:"source-url"`
	RuntimeDependencies string             `json:"runtime-dependencies"`
	ArchiveWrapper      string             `json:"archive-wrapper,omitempty"`
	ARMVariant          string             `json:"arm-variant,omitempty"`
	Name                string             `json:"name"`
	Description         string             `json:"description"`
	Homepage            string             `json:"homepage"`
	License             string             `json:"license"`
	LicenseFiles        []string           `json:"license-files,omitempty"`
	ArchLicenses        []Asset            `json:"-"`
	Assets              []string           `json:"assets"`
	Binary              string             `json:"binary"`
	Binaries            []string           `json:"binaries,omitempty"`
	ID                  string             `json:"id"`
	Asset               string             `json:"asset"`
	Type                string             `json:"type"`
	Category            string             `json:"category"`
	Filename            string             `json:"filename"`
	Branch              string             `json:"branch"`
	ArchiveID           string             `json:"archive-id,omitempty"`
	FlatpakAssets       map[string]string  `json:"flatpak-assets,omitempty"`
	PlatformAssets      map[string]string  `json:"platform-assets,omitempty"`
	NixBroken           bool               `json:"nix-broken,omitempty"`
	NixBrokenPlatforms  []string           `json:"nix-broken-platforms,omitempty"`
	NixSourceProvenance []string           `json:"nix-source-provenance,omitempty"`
	Bundle              *ApplicationBundle `json:"bundle,omitempty"`

	Doexe    []GentooInstallItem `json:"doexe,omitempty"`
	Doconfd  []GentooInstallItem `json:"doconfd,omitempty"`
	Doenvd   []GentooInstallItem `json:"doenvd,omitempty"`
	Doheader []GentooInstallItem `json:"doheader,omitempty"`
	Doinitd  []GentooInstallItem `json:"doinitd,omitempty"`
	Dodir    []string            `json:"dodir,omitempty"`
	Dosym    []GentooInstallItem `json:"dosym,omitempty"`
	Doins    []GentooInstallItem `json:"doins,omitempty"`
	Systemd  []GentooInstallItem `json:"systemd,omitempty"`
}
type TemplateData struct {
	Name, Description, Homepage, License, Repository, Tag, Version string
	Target                                                         Target
	Assets                                                         []Asset
	Asset                                                          Asset
	ReleaseDate                                                    string
}
type File struct {
	Target string `json:"target"`
	Asset  string `json:"asset"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}
type Index struct {
	Version    int    `json:"version"`
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
	Files      []File `json:"files"`
}

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func load(fsys fs.FS, filename string) (map[string][]byte, error) {
	raw, err := fs.ReadFile(fsys, filename)
	if err != nil {
		return nil, err
	}
	return parseConfigArchive(raw)
}

func parseConfigArchive(raw []byte) (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, f := range txtar.Parse(raw).Files {
		if !fs.ValidPath(f.Name) || f.Name == "." || strings.Contains(f.Name, "\\") {
			return nil, fmt.Errorf("invalid archive path %q", f.Name)
		}
		if _, ok := files[f.Name]; ok {
			return nil, fmt.Errorf("duplicate %s", f.Name)
		}
		files[f.Name] = f.Data
	}
	return files, nil
}

func destination(target, id, version, filename string) (string, error) {
	if !namePattern.MatchString(id) || !namePattern.MatchString(version) || (!namePattern.MatchString(filename) && !(target == "chocolatey" && filename == "tools/chocolateyInstall.ps1")) {
		return "", fmt.Errorf("invalid package identity or filename")
	}
	switch target {
	case "homebrew":
		return path.Join("Formula", filename), nil
	case "cask":
		return path.Join("Casks", filename), nil
	case "scoop":
		return path.Join("bucket", filename), nil
	case "winget":
		parts := strings.Split(id, ".")
		if len(parts) < 2 {
			return "", fmt.Errorf("WinGet ID requires publisher and package")
		}
		for _, p := range parts {
			if !namePattern.MatchString(p) {
				return "", fmt.Errorf("invalid WinGet ID")
			}
		}
		return path.Join("manifests", strings.ToLower(id[:1]), strings.Join(parts, "/"), version, filename), nil
	case "arch", "nix", "chocolatey":
		return path.Join("packages", id, filename), nil
	case "flatpak":
		return path.Join("bundles", id, filename), nil
	default:
		return "", fmt.Errorf("unsupported target %q", target)
	}
}

// inferAsset only accepts an unambiguous platform-specific match. Explicit selection wins.
func platform(a Asset) Asset {
	// Preserve explicit platform metadata. Only supported architecture aliases
	// are mapped to current templates; all other classifications remain available
	// through DecodeFilename without being advertised as an ARM64 binary.
	for _, part := range DecodeFilename(GroupAndSort(GenerateWordMeanings("", nil, nil)), a.Name) {
		if part.OS != "" && a.OS == "" {
			a.OS = part.OS
			if a.OS == "macosx" {
				a.OS = "macos"
			}
		}
		if a.Arch == "" {
			switch part.Keyword {
			case "~amd64":
				a.Arch = "intel"
			case "~arm64":
				a.Arch = "arm"
			}
		}
	}
	return a
}

// candidateAssets chooses conventional binary archives. Unrecognized assets are never
// advertised as another platform or installer type.
func candidateAssets(assets []Asset, target, kind string) []string {
	var names []string
	for _, a := range assets {
		a = platform(a)
		n := strings.ToLower(a.Name)
		if a.Arch == "" && target != "flatpak" {
			continue
		}
		match := false
		switch target {
		case "cask", "homebrew":
			match = kind == "binary" && (a.OS == "linux" || a.OS == "macos") && strings.HasSuffix(n, ".tar.gz")
		case "scoop", "winget", "chocolatey":
			match = a.OS == "windows" && strings.HasSuffix(n, ".zip")
		case "arch", "nix":
			match = a.OS == "linux" && strings.HasSuffix(n, ".tar.gz")
		case "flatpak":
			match = strings.HasSuffix(n, ".flatpak")
		}
		if match {
			names = append(names, a.Name)
		}
	}
	sort.Strings(names)
	return names
}
func inferAsset(assets []Asset, target string) (string, error) {
	var found []string
	for _, a := range assets {
		n := strings.ToLower(a.Name)
		if a.Name == indexName {
			continue
		}
		archive := strings.HasSuffix(n, ".zip") || strings.HasSuffix(n, ".tar.gz") || strings.HasSuffix(n, ".tgz") || strings.HasSuffix(n, ".tar.xz")
		linux := strings.Contains(n, "linux")
		mac := strings.Contains(n, "darwin") || strings.Contains(n, "macos") || strings.Contains(n, "osx")
		windows := strings.Contains(n, "windows") || strings.Contains(n, "win64") || strings.Contains(n, "win32")
		match := false
		switch target {
		case "flatpak":
			match = strings.HasSuffix(n, ".flatpak")
		case "homebrew":
			match = mac && archive
		case "cask":
			match = mac && (strings.HasSuffix(n, ".dmg") || archive)
		case "scoop", "chocolatey":
			match = windows && (archive || strings.HasSuffix(n, ".exe"))
		case "winget":
			match = windows && strings.HasSuffix(n, ".exe")
		case "arch", "nix":
			match = linux && archive
		}
		if match {
			found = append(found, a.Name)
		}
	}
	if len(found) != 1 {
		return "", fmt.Errorf("%s: expected one matching release asset; found %v; set asset explicitly", target, found)
	}
	return found[0], nil
}

func chooseAsset(assets []Asset, name string) (Asset, error) {
	var found []Asset
	for _, a := range assets {
		if a.Name == name {
			found = append(found, a)
		}
	}
	if len(found) != 1 {
		return Asset{}, fmt.Errorf("expected exactly one asset named %q", name)
	}
	return found[0], nil
}
func rubyClass(name string) string {
	var result strings.Builder
	for _, part := range strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == '.' || r == '+' }) {
		if part != "" {
			result.WriteString(strings.ToUpper(part[:1]) + part[1:])
		}
	}
	return result.String()
}

// nixQuote quotes a Nix string without permitting string interpolation.
func nixQuote(value string) (string, error) {
	for _, r := range value {
		if r < 32 && r != '\n' && r != '\r' && r != '\t' {
			return "", fmt.Errorf("Nix string contains unsupported control character U+%04X", r)
		}
	}
	return "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "${", "\\${", "\n", "\\n", "\r", "\\r", "\t", "\\t").Replace(value) + "\"", nil
}

func render(text string, d TemplateData) ([]byte, error) {
	return renderWithFiles(text, d, nil)
}

func renderWithFiles(text string, d TemplateData, files map[string][]byte) ([]byte, error) {
	t, err := template.New("package").Option("missingkey=error").Funcs(template.FuncMap{"file": func(name string) (string, error) {
		b, ok := files[name]
		if !ok || !fs.ValidPath(name) || name == "." {
			return "", fmt.Errorf("unknown template resource %q", name)
		}
		return string(b), nil
	}, "renderFile": func(name string) (string, error) {
		b, ok := files[name]
		if !ok || !fs.ValidPath(name) || !strings.HasSuffix(name, ".tmpl") {
			return "", fmt.Errorf("unknown template resource %q", name)
		}
		raw, err := render(string(b), d)
		return string(raw), err
	}, "nuspec": nuspecXML, "nixQuote": nixQuote, "nixBroken": nixBroken, "nixSourceProvenance": nixSourceProvenance, "rubyClass": rubyClass, "join": strings.Join, "shellQuote": func(v string) string {
		return "\u0027" + strings.ReplaceAll(v, "\u0027", "\u0027\"\u0027\"\u0027") + "\u0027"
	}, "xml": func(v string) (string, error) {
		var b bytes.Buffer
		e := xml.EscapeText(&b, []byte(v))
		return b.String(), e
	}, "psQuote": func(v string) string { return "\u0027" + strings.ReplaceAll(v, "\u0027", "\u0027\u0027") + "\u0027" }, "json": func(v any) (string, error) { b, e := json.Marshal(v); return string(b), e }, "asset": func(name string) (Asset, error) { return chooseAsset(d.Assets, name) }}).Parse(text)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	err = t.Execute(&b, d)
	return b.Bytes(), err
}
func writeOutput(root *os.Root, p string, b []byte) error {
	if !fs.ValidPath(p) || p == "." || strings.Contains(p, "\\") {
		return fmt.Errorf("unsafe output path %q", p)
	}
	if err := root.MkdirAll(path.Dir(p), 0755); err != nil {
		return err
	}
	return root.WriteFile(p, b, 0644)
}
func openOutput(output string) (*os.Root, error) {
	if err := os.Mkdir(output, 0755); err != nil {
		return nil, fmt.Errorf("output must be a new directory: %w", err)
	}
	return os.OpenRoot(output)
}

// Release is a subcommand `pull-packager release` -- Render and upload package definitions to an existing release.
// Flags:
//
//	config: --config (default: ".pull-packaging.txtar")
//	tag: --tag
//	output: --output (default: "candidate")
//	upload: --upload
//	targets: --targets Comma-separated target selection; empty uses configuration or automatic defaults
func Release(config, tag, output string, upload bool, targets string) error {
	return release(context.Background(), githubSupplier{}, os.DirFS("."), os.Getenv("GITHUB_REPOSITORY"), config, tag, output, upload, targets, os.Getenv("PULL_PACKAGER_SOURCE_REF"))
}

// releaseDate uses the published release timestamp, or its creation timestamp
// when the producer is preparing a draft. Never substitute the receiver's date.
func releaseDate(rel ReleaseInfo) string {
	for _, value := range []string{rel.PublishedAt, rel.CreatedAt} {
		if stamp, err := time.Parse(time.RFC3339, value); err == nil {
			return stamp.UTC().Format("2006-01-02")
		}
	}
	return ""
}

func release(ctx context.Context, supplier Supplier, fsys fs.FS, repo, config, tag, output string, upload bool, targets string, requestedSourceRef ...string) error {
	if tag == "" {
		tag = os.Getenv("GITHUB_REF_NAME")
	}
	if tag == "" {
		return fmt.Errorf("release tag required")
	}
	rel, err := supplier.Release(ctx, repo, tag)
	if err != nil {
		return err
	}
	if rel.Tag != tag {
		return fmt.Errorf("supplier returned a different release tag")
	}
	requestedRef := ""
	if len(requestedSourceRef) > 0 {
		requestedRef = requestedSourceRef[0]
	}
	sourceRef, err := releaseSourceRef(ctx, supplier, repo, rel, requestedRef)
	if err != nil {
		return err
	}
	files, err := sourceConfig(ctx, supplier, fsys, repo, sourceRef, config, requestedRef != "")
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	c, err := readConfig(files)
	if err != nil {
		return err
	}
	var hints goReleaserHints
	// Where an explicitly named, source-only release uses independently
	// selected GoReleaser maintainer files, general binary/archive hints
	// are unnecessary. Never use that selection for other release assets.
	if !usesOnlySourceMaintainerHints(c, targets) {
		hints, err = readGoReleaserHints(ctx, supplier, fsys, repo, sourceRef)
		if err != nil {
			return err
		}
	}
	if c.Name == "" {
		c.Name = hints.Project
	}
	if err := resolveMetadata(ctx, supplier, repo, &c); err != nil {
		return err
	}
	if c.Name == "" {
		c.Name = path.Base(repo)
	}
	if !namePattern.MatchString(c.Name) {
		return fmt.Errorf("invalid application name")
	}
	if c.Description == "" {
		c.Description = c.Name
	}
	if c.License == "" {
		c.License, err = resolveLicense(ctx, supplier, repo, sourceRef)
		if err != nil {
			return err
		}
	}
	if upload && !rel.Draft {
		return fmt.Errorf("initial uploader requires a draft release; publish after uploading")
	}
	for _, a := range rel.Assets {
		if a.Name == indexName {
			return fmt.Errorf("release already has a completed package index")
		}
	}
	root, err := openOutput(output)
	if err != nil {
		return err
	}
	defer root.Close()
	index := Index{Version: 1, Repository: repo, Tag: rel.Tag}
	automatic := c.autoTargets && strings.TrimSpace(targets) == ""
	autoAdded := map[string]bool{}
	if c.Targets == nil {
		c.Targets = map[string]Target{}
	}
	if strings.TrimSpace(targets) != "" {
		selected := map[string]Target{}
		for _, t := range strings.Split(targets, ",") {
			t = strings.TrimSpace(t)
			if t != "" {
				key, e := matchingTargetKey(c.Targets, t)
				if e != nil {
					return e
				}
				if key == "" {
					key = t
				}
				selected[key] = c.Targets[key]
			}
		}
		c.Targets = selected
	} else if automatic {
		for _, t := range []string{"cask", "scoop", "arch", "nix", "winget", "chocolatey"} {
			key, e := matchingTargetKey(c.Targets, t)
			if e != nil {
				return e
			}
			if key == "" && len(candidateAssets(rel.Assets, t, "binary")) > 0 {
				c.Targets[t] = Target{}
				autoAdded[t] = true
			}
		}
	}
	keys := make([]string, 0, len(c.Targets))
	for k := range c.Targets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return fmt.Errorf("no compatible targets found")
	}
	used := map[string]bool{}
	hashes := map[string]string{}
	for _, target := range keys {
		implicit := autoAdded[target]
		cfg := c.Targets[target]
		target, kind, e := targetVariant(target, cfg.Type)
		if e != nil {
			return e
		}
		cfg.Type = kind
		if len(cfg.PlatformAssets) != 0 && (target == "flatpak" || target == "ebuild" || kind != "binary" || cfg.Asset != "" || len(cfg.Assets) != 0 || len(cfg.FlatpakAssets) != 0) {
			return fmt.Errorf("platform-assets requires a non-Flatpak, non-Gentoo binary target and is mutually exclusive with other selectors")
		}
		targetRel := rel
		if kind == "binary" {
			selectedHints, selectedAssets, e := selectGoReleaserArchive(hints, c.Name, cfg, rel.Assets)
			if e != nil {
				return fmt.Errorf("%s: %w", target, e)
			}
			targetRel.Assets = selectedAssets
			if e := resolveBinaries(selectedHints, c.Name, &cfg); e != nil {
				return fmt.Errorf("%s: %w", target, e)
			}
			if target == "ebuild" && len(files["ebuild-binary/ebuild.tmpl"]) == 0 && len(files["ebuild-binary.tmpl"]) == 0 {
				applyGoReleaserDocumentation(selectedHints, c.Name, &cfg)
			}
			if target == "flatpak" && len(cfg.BinaryNames()) != 1 {
				return fmt.Errorf("flatpak requires an explicit command for multi-binary archives")
			}
		}
		cfg.Dependencies, e = nativeDependencies(target, cfg.Dependencies)
		if e != nil {
			return e
		}
		metadata := targetMetadata(c, cfg)
		if target == "ebuild" {
			maintainers, err := discoverGentooMaintainers(ctx, supplier, fsys, repo, sourceRef, c, cfg, hints)
			if err != nil {
				return err
			}
			verifiedSource := ""
			if requestedRef != "" {
				verifiedSource = sourceRef
			}
			f, data, err := gentooRecipe(ctx, supplier, repo, targetRel, metadata, cfg, files, hashes, verifiedSource)
			if err != nil {
				return err
			}
			if used[f.Asset] {
				return fmt.Errorf("duplicate output asset %s", f.Asset)
			}
			if _, err := chooseAsset(rel.Assets, f.Asset); err == nil {
				return fmt.Errorf("release asset already exists: %s", f.Asset)
			}
			if err := writeOutput(root, f.Asset, data); err != nil {
				return err
			}
			used[f.Asset] = true
			index.Files = append(index.Files, f)
			if maintainers != nil {
				mf, body, err := gentooProducerMetadata(f, repo, *maintainers)
				if err != nil {
					return err
				}
				if used[mf.Asset] {
					return fmt.Errorf("duplicate output asset %s", mf.Asset)
				}
				if _, err := chooseAsset(rel.Assets, mf.Asset); err == nil {
					return fmt.Errorf("release asset already exists: %s", mf.Asset)
				}
				if err := writeOutput(root, mf.Asset, body); err != nil {
					return err
				}
				used[mf.Asset] = true
				index.Files = append(index.Files, mf)
			}
			continue
		}
		if kind == "source" {
			return fmt.Errorf("%s-source: source packaging is not supported yet", target)
		}
		if target == "flatpak" && !flatpakID.MatchString(cfg.ID) {
			return fmt.Errorf("flatpak requires an explicit reverse-DNS application id")
		}
		if cfg.ID == "" {
			cfg.ID = metadata.Name
			if target == "winget" {
				cfg.ID = strings.Split(repo, "/")[0] + "." + metadata.Name
			}
		}
		if cfg.Binary == "" {
			cfg.Binary = c.Name
		}
		if !namePattern.MatchString(cfg.Binary) {
			return fmt.Errorf("invalid binary name")
		}
		flatpakTemplate, err := selectPackageTemplate(files, "flatpak-binary/manifest.json")
		if target == "flatpak" && err != nil {
			return err
		}
		names := cfg.Assets
		var explicitFlatpakPlatforms map[string]string
		var explicitPlatforms map[string]Asset
		if len(cfg.PlatformAssets) != 0 {
			names, explicitPlatforms, err = selectPlatformAssets(targetRel.Assets, cfg.PlatformAssets, target)
			if err != nil {
				return err
			}
		}
		if len(cfg.FlatpakAssets) != 0 {
			if target != "flatpak" || len(names) != 0 || cfg.Asset != "" {
				return fmt.Errorf("flatpak-assets requires Flatpak and is mutually exclusive with asset/assets")
			}
			names, explicitFlatpakPlatforms, err = selectFlatpakAssets(rel.Assets, cfg.FlatpakAssets)
			if err != nil {
				return err
			}
		}
		if cfg.Asset != "" {
			if len(names) > 0 {
				return fmt.Errorf("asset and assets are mutually exclusive")
			}
			names = []string{cfg.Asset}
		}
		if len(names) == 0 {
			if target == "flatpak" && flatpakTemplate != "" {
				names = candidateAssets(targetRel.Assets, "arch", "binary")
				if len(names) == 0 {
					return fmt.Errorf("flatpak manifest requires Linux release assets")
				}
			} else if cfg.Type == "binary" {
				names = candidateAssets(targetRel.Assets, target, cfg.Type)
			}
			if len(names) == 0 {
				n, e := inferAsset(targetRel.Assets, target)
				if e != nil {
					return e
				}
				names = []string{n}
			}
		}
		if len(names) == 0 {
			return fmt.Errorf("no matching assets for %s", target)
		}
		sort.Strings(names)
		var selectedAssets []Asset
		platforms := map[string]bool{}
		for _, n := range names {
			a, e := chooseAsset(rel.Assets, n)
			if e != nil {
				return e
			}
			a = platform(a)
			if declared, ok := explicitPlatforms[a.Name]; ok {
				a.OS, a.Arch = declared.OS, declared.Arch
			}
			if arch, ok := explicitFlatpakPlatforms[a.Name]; ok {
				if a.OS != "" && a.OS != "linux" {
					return fmt.Errorf("Flatpak asset %s is not Linux", a.Name)
				}
				if a.Arch != "" {
					detected, e := flatpakArchitecture(a)
					if e != nil || detected != arch {
						return fmt.Errorf("Flatpak asset %s architecture conflicts with %s", a.Name, arch)
					}
				}
				a.OS, a.Arch = "linux", arch
			}
			if target == "nix" && cfg.Type == "binary" && a.Arch != "intel" && a.Arch != "arm" {
				return fmt.Errorf("unsupported Nix architecture %q", a.Arch)
			}
			if cfg.Type == "binary" && target != "flatpak" {
				valid := (target == "cask" || target == "homebrew") && (a.OS == "macos" || a.OS == "linux") || (target == "scoop" || target == "winget" || target == "chocolatey") && a.OS == "windows" || (target == "arch" || target == "nix") && a.OS == "linux"
				key := a.OS + "/" + a.Arch
				if !valid || a.Arch == "" || platforms[key] {
					return fmt.Errorf("unsupported or duplicate %s platform %s", target, key)
				}
				platforms[key] = true
			}
			if hashes[a.Name] == "" {
				h := sha256.New()
				if err = supplier.Download(ctx, repo, rel.Tag, a.Name, h); err != nil {
					return err
				}
				hashes[a.Name] = hex.EncodeToString(h.Sum(nil))
			}
			a.SHA256 = hashes[a.Name]
			selectedAssets = append(selectedAssets, a)
		}
		if err := validateApplicationBundle(target, cfg, metadata, selectedAssets); err != nil {
			return err
		}
		selected := selectedAssets[0]
		if len(selectedAssets) > 1 && cfg.Type != "binary" {
			return fmt.Errorf("multiple assets require binary target")
		}
		if (target == "arch" || target == "winget" || target == "chocolatey") && metadata.License == "" {
			if implicit {
				fmt.Fprintf(os.Stderr, "Skipping %s: license not detected\n", target)
				continue
			}
			return fmt.Errorf("%s: license not detected; specify the actual license", target)
		}
		if target == "flatpak" {
			d := TemplateData{metadata.Name, metadata.Description, metadata.Homepage, metadata.License, repo, rel.Tag, strings.TrimPrefix(rel.Tag, "v"), cfg, selectedAssets, selected, releaseDate(rel)}
			generated, err := flatpakRecipe(root, repo, rel, d, flatpakTemplate, files, used)
			if err != nil {
				return err
			}
			index.Files = append(index.Files, generated...)
			continue
		}
		d := TemplateData{metadata.Name, metadata.Description, metadata.Homepage, metadata.License, repo, rel.Tag, strings.TrimPrefix(rel.Tag, "v"), cfg, selectedAssets, selected, releaseDate(rel)}
		// The selected assets are hashed before template rendering.

		recipe, ok := recipes[target]
		if !ok {
			return fmt.Errorf("no starter recipe for %s", target)
		}
		templateName := target + ".tmpl"
		if cfg.Type == "binary" && (target == "cask" || target == "scoop" || target == "homebrew" || target == "arch" || target == "nix" || target == "winget") {
			templateName = target + "-binary.tmpl"
		}
		parts := []struct {
			Template, Filename, Asset string
		}{{templateName, recipe.Filename, recipe.Asset}}
		if target == "winget" {
			if cfg.Filename != "" {
				return fmt.Errorf("winget uses fixed manifest filenames")
			}
			parts = []struct {
				Template, Filename, Asset string
			}{
				{"winget-version.tmpl", "NAME.yaml", "NAME-winget.yaml"},
				{"winget-installer.tmpl", "NAME.installer.yaml", "NAME-winget.installer.yaml"},
				{"winget-locale.tmpl", "NAME.locale.en-US.yaml", "NAME-winget.locale.en-US.yaml"},
			}
		}
		if target == "chocolatey" {
			if cfg.Filename != "" {
				return fmt.Errorf("chocolatey uses fixed package filenames")
			}
			parts = []struct {
				Template, Filename, Asset string
			}{
				{"chocolatey-binary/package.nuspec.tmpl", "NAME.nuspec", "NAME-chocolatey.nuspec"},
				{"chocolatey-binary/tools/chocolateyInstall.ps1.tmpl", "tools/chocolateyInstall.ps1", "NAME-chocolatey-install.ps1"},
			}
		}
		for _, part := range parts {
			bodyBytes, err := defaults.ReadFile("defaults/" + part.Template)
			if err != nil {
				return err
			}
			if target != "winget" && target != "chocolatey" {
				if b, ok := files[target+".tmpl"]; ok {
					bodyBytes = b
				}
			}
			if b, ok := files[part.Template]; ok {
				bodyBytes = b
			}
			outputTemplate := strings.TrimSuffix(prefixedTemplate(target, kind, part.Template, part.Filename), ".tmpl")
			selectedTemplate, err := selectPackageTemplate(files, outputTemplate)
			if err != nil {
				return err
			}
			if selectedTemplate != "" {
				bodyBytes = files[selectedTemplate]
			}
			filename := strings.ReplaceAll(part.Filename, "NAME", cfg.ID)
			if cfg.Filename != "" {
				filename = cfg.Filename
			}
			dest, err := destination(target, cfg.ID, d.Version, filename)
			if err != nil {
				return err
			}
			// Default Arch recipes carry the original tagged license text as indexed
			// local sources. Full template overrides retain control of their sources.
			if target == "arch" && cfg.Type == "binary" && selectedTemplate == "" && files[target+".tmpl"] == nil && files[part.Template] == nil {
				licenses, err := archLicenseFiles(ctx, supplier, repo, sourceRef, cfg.LicenseFiles)
				if err != nil {
					return fmt.Errorf("arch: %w", err)
				}
				for i, license := range licenses {
					name := fmt.Sprintf("upstream-license-%d.txt", i+1)
					asset := cfg.ID + "-arch-" + name
					if used[asset] {
						return fmt.Errorf("duplicate output asset %s", asset)
					}
					for _, existing := range rel.Assets {
						if existing.Name == asset {
							return fmt.Errorf("release asset already exists: %s", asset)
						}
					}
					dest, err := destination(target, cfg.ID, d.Version, name)
					if err != nil {
						return err
					}
					if err := writeOutput(root, asset, license); err != nil {
						return err
					}
					used[asset] = true
					hash := digest(license)
					index.Files = append(index.Files, File{target, asset, dest, hash})
					d.Target.ArchLicenses = append(d.Target.ArchLicenses, Asset{Name: name, SHA256: hash})
				}
			}
			var b []byte
			if selectedTemplate != "" {
				b, err = renderPackageTemplate(selectedTemplate, outputTemplate, files, d)
			} else {
				b, err = renderWithFiles(string(bodyBytes), d, files)
			}
			if err != nil {
				return fmt.Errorf("%s: %w", target, err)
			}
			assetName := strings.ReplaceAll(part.Asset, "NAME", cfg.ID)
			if assetName == indexName || used[assetName] {
				return fmt.Errorf("reserved or duplicate output asset %s", assetName)
			}
			used[assetName] = true
			for _, a := range rel.Assets {
				if a.Name == assetName {
					return fmt.Errorf("release asset already exists: %s", assetName)
				}
			}
			if err = writeOutput(root, assetName, b); err != nil {
				return err
			}
			index.Files = append(index.Files, File{target, assetName, dest, digest(b)})
		}
	}
	if len(index.Files) == 0 {
		return fmt.Errorf("no package files generated")
	}
	b, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return err
	}
	if err = writeOutput(root, indexName, append(b, '\n')); err != nil {
		return err
	}
	if !upload {
		return nil
	}
	uploader, ok := supplier.(AssetUploader)
	if !ok {
		return fmt.Errorf("supplier does not support release uploads")
	}
	for _, f := range index.Files {
		if err = uploader.Upload(ctx, repo, rel.Tag, path.Join(output, f.Asset)); err != nil {
			return err
		}
	}
	return uploader.Upload(ctx, repo, rel.Tag, path.Join(output, indexName))
}

func permitted(target, p string) bool {
	if target == gentooMetadataTarget {
		return permittedGentooMetadata(p)
	}
	if target == "ebuild" {
		return permittedEbuild(p)
	}
	if target == "flatpak" {
		return flatpakPath(p)
	}
	prefixes := map[string]string{"homebrew": "Formula/", "cask": "Casks/", "scoop": "bucket/", "winget": "manifests/", "arch": "packages/", "nix": "packages/", "chocolatey": "packages/", "flatpak": "bundles/"}
	prefix := prefixes[target]
	return prefix != "" && strings.HasPrefix(p, prefix) && fs.ValidPath(p) && !strings.Contains(p, "\\") && !strings.Contains(p, "/.")
}

// Pull is a subcommand `pull-packager pull` -- Stage package files from trusted repositories.
// Flags:
//
//	config: --config (default: ".pull-packaging.txtar")
//	target: --target (required)
//	output: --output (default: "candidate")
func Pull(config, target, output string) error {
	return pull(context.Background(), githubSupplier{}, os.DirFS("."), config, target, output)
}
func pull(ctx context.Context, supplier Supplier, fsys fs.FS, config, target, output string) error {
	if target == gentooMetadataTarget {
		return fmt.Errorf("Gentoo metadata is an ebuild companion, not an independent receiver target")
	}
	files, err := load(fsys, config)
	if err != nil {
		return err
	}
	sources, err := sourceRepositories(files, os.Stderr)
	if err != nil {
		return err
	}
	if target == "ebuild" {
		owners, err := gentooReceiverOwners(files, sources)
		if err != nil {
			return err
		}
		metadataPolicy, err := parseGentooMetadataPolicy(files)
		if err != nil {
			return err
		}
		return pullGentoo(ctx, supplier, fsys, sources, output, g2.DefaultManifestFetcher{}, owners, metadataPolicy)
	}
	root, err := openOutput(output)
	if err != nil {
		return err
	}
	defer root.Close()
	seen := map[string]string{}
	flatpakOwners := map[string]string{}
	flatpakManifests := map[string]string{}
	for _, repo := range sources {
		rel, idx, err := receiverIndex(ctx, supplier, repo)
		if err != nil {
			return err
		}
		for _, f := range idx.Files {
			if f.Target != target && !(target == "homebrew" && f.Target == "cask") {
				continue
			}
			if !permitted(f.Target, f.Path) {
				return fmt.Errorf("invalid destination %s", f.Path)
			}
			if old, ok := seen[f.Path]; ok {
				return fmt.Errorf("collision %s: %s and %s", f.Path, old, repo)
			}
			seen[f.Path] = repo
			if f.Target == "flatpak" {
				id := strings.TrimSuffix(path.Base(f.Path), ".json")
				if f.Path == flatpakEntryPath(id) {
					flatpakOwners[id] = repo
				} else {
					flatpakManifests[id] = repo
				}
			}
			if _, err = chooseAsset(rel.Assets, f.Asset); err != nil {
				return err
			}
			h := sha256.New()
			if err = root.MkdirAll(path.Dir(f.Path), 0755); err != nil {
				return err
			}
			out, err := root.OpenFile(f.Path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
			if err != nil {
				return err
			}
			err = supplier.Download(ctx, repo, rel.Tag, f.Asset, io.MultiWriter(out, h))
			closeErr := out.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
			if hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
				return fmt.Errorf("checksum mismatch: %s", f.Asset)
			}
			if f.Target == "flatpak" && strings.HasPrefix(f.Path, "flatpak/apps/") {
				b, err := root.ReadFile(f.Path)
				if err != nil {
					return err
				}
				var entry flatpakEntry
				if err = json.Unmarshal(b, &entry); err != nil {
					return err
				}
				for _, bundle := range entry.App.Bundles {
					found := false
					for _, asset := range rel.Assets {
						if strings.HasSuffix(asset.Name, ".flatpak") && bundle.URL == flatpakAssetURL(repo, rel.Tag, asset.Name) {
							found = true
							break
						}
					}
					if !found {
						return fmt.Errorf("bundle URL is not an asset of the indexed release")
					}
				}
			}
		}
	}
	for id, repo := range flatpakManifests {
		if flatpakOwners[id] != repo {
			return fmt.Errorf("manifest without matching producer entry: %s", id)
		}
	}
	return reconcileFlatpak(fsys, root, flatpakOwners)
}

// receiverIndex loads the index of a stable release that advertises one.
func receiverIndex(ctx context.Context, supplier Supplier, repo string) (ReleaseInfo, Index, error) {
	rel, err := supplier.Release(ctx, repo, "")
	var idx Index
	if err != nil || rel.Draft || rel.Prerelease {
		return rel, idx, err
	}
	if _, err := chooseAsset(rel.Assets, indexName); err != nil {
		return rel, idx, nil
	}
	buf := &boundedArchiveBuffer{max: 1024 * 1024}
	if err := supplier.Download(ctx, repo, rel.Tag, indexName, buf); err != nil {
		return rel, idx, err
	}
	if err := json.Unmarshal(buf.buffer.Bytes(), &idx); err != nil {
		return rel, idx, err
	}
	if idx.Version != 1 || !strings.EqualFold(idx.Repository, repo) || idx.Tag != rel.Tag {
		return rel, idx, fmt.Errorf("index identity mismatch")
	}
	return rel, idx, nil
}

// targetVariant separates the distribution target from the package's build kind.
func targetVariant(key, kind string) (string, string, error) {
	for _, suffix := range []string{"binary", "source"} {
		if strings.HasSuffix(key, "-"+suffix) {
			key = strings.TrimSuffix(key, "-"+suffix)
			if kind != "" && kind != suffix {
				return "", "", fmt.Errorf("conflicting target type for %s", key)
			}
			kind = suffix
			break
		}
	}
	if kind == "" {
		kind = "binary"
	}
	if kind != "binary" && kind != "source" {
		return "", "", fmt.Errorf("unknown package type %q", kind)
	}
	if key == "" {
		return "", "", fmt.Errorf("empty target")
	}
	return key, kind, nil
}
func readConfig(files map[string][]byte) (Config, error) {
	var c Config
	b, err := defaults.ReadFile("defaults/config.json")
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	if b, ok := files["config.json"]; ok {
		if err = json.Unmarshal(b, &c); err != nil {
			return c, err
		}
	}
	if c.Version != 1 {
		return c, fmt.Errorf("unsupported configuration version %d", c.Version)
	}
	c.autoTargets = len(c.Targets) == 0
	if err := applyTargetOverlays(&c, files); err != nil {
		return c, err
	}
	c.GentooMetadata, err = readGentooMetadataConfig(files)
	if err != nil {
		return c, err
	}
	if err := c.GentooMetadata.validateProducer(); err != nil {
		return c, fmt.Errorf("gentoo-metadata: %w", err)
	}
	seen := map[string]bool{}
	for key, cfg := range c.Targets {
		target, kind, err := targetVariant(key, cfg.Type)
		if err != nil {
			return c, err
		}
		if cfg.GentooMetadata != nil && (cfg.GentooMetadata.Maintainers != nil || cfg.GentooMetadata.MaintainerDiscovery != nil) && target != "ebuild" {
			return c, fmt.Errorf("%s: gentoo-metadata maintainers requires an ebuild target", key)
		}
		if err := cfg.GentooMetadata.validateProducer(); err != nil {
			return c, fmt.Errorf("%s gentoo-metadata: %w", key, err)
		}
		id := target + "-" + kind
		if seen[id] {
			return c, fmt.Errorf("duplicate target variant %s", id)
		}
		seen[id] = true
	}
	return c, nil
}

// HydrateConfig is a subcommand `pull-packager hydrate config` -- Write an embedded configuration example to stdout.
// Flags:
//
//	kind: --kind (default: "producer")
func HydrateConfig(kind string) error {
	name := "defaults/" + kind + ".txtar"
	if kind == "defaults" {
		name = "defaults/config.json"
	} else if kind != "producer" && kind != "receiver" {
		return fmt.Errorf("unknown example %q", kind)
	}
	b, err := defaults.ReadFile(name)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(b)
	return err
}

// HydratePackage is a subcommand `pull-packager hydrate package` -- Write an embedded package template to stdout.
// Flags:
//
//	target: --target (required)
func HydratePackage(target string) error {
	if !namePattern.MatchString(target) {
		return fmt.Errorf("invalid target")
	}
	filename := "defaults/" + target + ".tmpl"
	if target == "ebuild-binary" {
		filename = "defaults/ebuild-binary/ebuild.tmpl"
	}
	b, err := defaults.ReadFile(filename)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(b)
	return err
}

var dependencyName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+/-]*$`)
var nixDependencyName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// nativeDependencies accepts native package names, not shell or Nix code.
func nativeDependencies(target string, names []string) ([]string, error) {
	var result []string
	seen := map[string]bool{}
	for _, name := range names {
		valid := dependencyName.MatchString(name) && !strings.Contains(name, "..")
		if target == "nix" {
			valid = nixDependencyName.MatchString(name)
			switch name {
			case "stdenvNoCC", "fetchurl", "lib", "makeWrapper", "if", "then", "else", "let", "in", "with", "assert", "rec", "inherit", "or", "true", "false", "null":
				valid = false
			}
		}
		if target == "ebuild" {
			valid = validGentooIdentityParts(name)
		}
		if target == "flatpak" || !valid {
			return nil, fmt.Errorf("%s: unsupported dependency %q", target, name)
		}
		if !seen[name] {
			result = append(result, name)
			seen[name] = true
		}
	}
	return result, nil
}

func validGentooIdentityParts(name string) bool {
	category, pkg, ok := strings.Cut(name, "/")
	return ok && validGentooIdentity(category, pkg)
}
