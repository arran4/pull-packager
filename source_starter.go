// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
	"time"

	"golang.org/x/tools/txtar"
)

var sourceStarterName = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]+$`)
var sourceStarterVersion = regexp.MustCompile(`^[0-9]+(\.[0-9]+)+$`)
var sourceStarterPackage = regexp.MustCompile(`^[A-Za-z0-9_./+-]+$`)

func isSourceStarter(target string) bool {
	return target == "debian" || target == "rpm"
}

// sourceStarter renders reviewable packaging definitions, not native source
// packages. It never downloads, builds, signs or uploads a source archive.
func sourceStarter(ctx context.Context, supplier Supplier, fsys fs.FS, repo, target string, rel ReleaseInfo, metadata Config, cfg Target, files map[string][]byte) (File, []byte, error) {
	if cfg.Type != "source" {
		return File{}, nil, fmt.Errorf("%s requires explicit -source selection", target)
	}
	if cfg.ID == "" {
		cfg.ID = metadata.Name
	}
	version := strings.TrimPrefix(rel.Tag, "v")
	if !sourceStarterName.MatchString(cfg.ID) || !sourceStarterVersion.MatchString(version) {
		return File{}, nil, fmt.Errorf("%s-source: starter requires a lowercase package name and dotted numeric release version", target)
	}
	if cfg.Binary == "" {
		cfg.Binary = metadata.Name
	}
	if !namePattern.MatchString(cfg.Binary) || len(cfg.Binaries) != 0 || cfg.Asset != "" || len(cfg.Assets) != 0 || cfg.Filename != "" {
		return File{}, nil, fmt.Errorf("%s-source: starter requires a single binary and no binary asset or filename selectors", target)
	}
	if cfg.SourceURL == "" {
		archive, ok := supplier.(SourceArchiveSupplier)
		if !ok {
			return File{}, nil, fmt.Errorf("%s-source: source-url required for this supplier", target)
		}
		var err error
		cfg.SourceURL, err = archive.SourceArchiveURL(repo, rel.Tag)
		if err != nil {
			return File{}, nil, err
		}
	}
	if !safeSourceURL(cfg.SourceURL) {
		return File{}, nil, fmt.Errorf("%s-source: unsafe source URL", target)
	}
	read := func(name string) ([]byte, error) {
		if reader, ok := supplier.(FileSupplier); ok {
			return reader.ReadFile(ctx, repo, rel.Tag, name)
		}
		return fs.ReadFile(fsys, name)
	}
	// The initial profile is Go only; never silently generate Go rules for Flutter.
	if _, err := read("go.mod"); err != nil {
		return File{}, nil, fmt.Errorf("%s-source: Go starter requires go.mod at the release revision: %w", target, err)
	}
	if cfg.SourcePackage == "" {
		cfg.SourcePackage = "."
		dir := path.Join("cmd", cfg.Binary)
		if _, err := read(path.Join(dir, "main.go")); err == nil {
			cfg.SourcePackage = "./" + dir
		} else if !errors.Is(err, fs.ErrNotExist) {
			return File{}, nil, err
		}
	}
	pkg := strings.TrimPrefix(cfg.SourcePackage, "./")
	if !sourceStarterPackage.MatchString(cfg.SourcePackage) || (pkg != "." && !fs.ValidPath(pkg)) || strings.HasPrefix(pkg, "-") {
		return File{}, nil, fmt.Errorf("%s-source: source-package must name a relative Go package directory", target)
	}
	if cfg.SourcePackage != "." {
		cfg.SourcePackage = "./" + pkg
	}
	if knownLicense(metadata.License) == "" {
		return File{}, nil, fmt.Errorf("%s-source: actual license required", target)
	}
	if metadata.Homepage == "" {
		metadata.Homepage = cfg.SourceURL
	}
	// These are single-line control/spec fields, not executable template input.
	// A literal percent could be expanded as an RPM macro.
	for _, value := range []string{metadata.Description, metadata.Homepage, metadata.License, cfg.BuildDependencies, cfg.RuntimeDependencies} {
		if strings.ContainsAny(value, "\r\n\x00") || (target == "rpm" && strings.Contains(value, "%")) {
			return File{}, nil, fmt.Errorf("%s-source: unsupported control character or RPM macro in metadata; use a reviewed template override", target)
		}
	}
	if len(cfg.Dependencies) != 0 {
		return File{}, nil, fmt.Errorf("%s-source: use native runtime-dependencies or a reviewed template override", target)
	}
	date := "REVIEW: supply an RFC 2822 date"
	for _, value := range []string{rel.PublishedAt, rel.CreatedAt} {
		if stamp, err := time.Parse(time.RFC3339, value); err == nil {
			date = stamp.UTC().Format(time.RFC1123Z)
			break
		}
	}
	d := TemplateData{
		Name: cfg.ID, Description: metadata.Description, Homepage: metadata.Homepage,
		License: metadata.License, Repository: repo, Tag: rel.Tag, Version: version,
		Target: cfg, ReleaseDate: date,
	}
	parts := []string{"package.spec"}
	if target == "debian" {
		parts = []string{"debian/control", "debian/rules", "debian/changelog", "debian/copyright", "debian/source/format"}
	}
	prefix := target + "-source/"
	bundle := &txtar.Archive{Comment: []byte(fmt.Sprintf("EXPERIMENTAL / UNVERIFIED Go source packaging starter. Not a native source package or submission.\nSource revision: %s\nSource archive: %s\nReview maintainer, copyright, dependencies, source archive layout, toolchain, build flags and policy before building.\n", rel.Tag, cfg.SourceURL))}
	for _, name := range parts {
		logical := prefix + name
		selected, err := selectPackageTemplate(files, logical)
		if err != nil {
			return File{}, nil, err
		}
		var body []byte
		if selected != "" {
			body, err = renderPackageTemplate(selected, logical, files, d)
		} else {
			body, err = defaults.ReadFile("defaults/" + logical + ".tmpl")
			if err == nil {
				body, err = renderWithFiles(string(body), d, files)
			}
		}
		if err != nil {
			return File{}, nil, fmt.Errorf("%s: %w", logical, err)
		}
		if len(strings.TrimSpace(string(body))) == 0 {
			return File{}, nil, fmt.Errorf("%s: empty starter file", logical)
		}
		if name == "package.spec" {
			name = cfg.ID + ".spec"
		}
		bundle.Files = append(bundle.Files, txtar.File{Name: name, Data: body})
	}
	data := txtar.Format(bundle)
	// Reject member-marker injection in a rendered template or metadata.
	parsed := txtar.Parse(data)
	if len(parsed.Files) != len(bundle.Files) {
		return File{}, nil, fmt.Errorf("%s-source: unexpected TXTAR member marker", target)
	}
	for i, member := range parsed.Files {
		if member.Name != bundle.Files[i].Name {
			return File{}, nil, fmt.Errorf("%s-source: unexpected TXTAR member", target)
		}
	}
	asset := cfg.ID + "-" + target + "-source-starter.txtar"
	return File{Target: target + "-source", Asset: asset, Path: "source-starters/" + target + "/" + asset, SHA256: digest(data)}, data, nil
}
