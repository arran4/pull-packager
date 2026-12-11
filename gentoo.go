// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"testing/fstest"

	"github.com/arran4/g2"
)

// SourceArchiveSupplier is optional; custom source templates may supply their own URL.
type SourceArchiveSupplier interface {
	SourceArchiveURL(repository, tag string) (string, error)
}

var gentooCategoryPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9+_-]*-[a-z0-9][a-z0-9+_-]*$`)
var gentooNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9+_-]*$`)
var gentooStableVersionPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)

func permittedEbuild(p string) bool {
	if !fs.ValidPath(p) || strings.Contains(p, "\\") {
		return false
	}
	parts := strings.Split(p, "/")
	if len(parts) != 3 || !gentooCategoryPattern.MatchString(parts[0]) || !gentooNamePattern.MatchString(parts[1]) {
		return false
	}
	vars := g2.ParseEbuildVariables(parts[2])
	return vars["PN"] == parts[1] && gentooStableVersionPattern.MatchString(vars["PV"]) && vars["PVR"] == vars["PV"]
}

// Convert common SPDX identifiers without guessing an unknown license grant.
// An explicit per-target license may use Gentoo's native license expression.
func gentooLicense(spdx, override string) (string, error) {
	if override != "" {
		spdx = override
	}
	switch spdx {
	case "MIT", "Apache-2.0", "ISC", "MPL-2.0", "CC0-1.0":
		return spdx, nil
	case "GPL-2.0-only":
		return "GPL-2", nil
	case "GPL-2.0-or-later":
		return "GPL-2+", nil
	case "GPL-3.0-only":
		return "GPL-3", nil
	case "GPL-3.0-or-later":
		return "GPL-3+", nil
	case "AGPL-3.0-only":
		return "AGPL-3", nil
	case "AGPL-3.0-or-later":
		return "AGPL-3+", nil
	case "BSD-2-Clause":
		return "BSD-2", nil
	case "BSD-3-Clause":
		return "BSD", nil
	}
	if override != "" {
		return override, nil
	}
	return "", fmt.Errorf("Gentoo license requires explicit target override for %q", spdx)
}

func safeSourceURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(s, " \t\r\n\"'// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"testing/fstest"

	"github.com/arran4/g2"
)

// SourceArchiveSupplier is optional; custom source templates may supply their own URL.
type SourceArchiveSupplier interface {
	SourceArchiveURL(repository, tag string) (string, error)
}

var gentooCategoryPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9+_-]*-[a-z0-9][a-z0-9+_-]*$`)
var gentooNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9+_-]*$`)
var gentooStableVersionPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)

func permittedEbuild(p string) bool {
	if !fs.ValidPath(p) || strings.Contains(p, "\\") {
		return false
	}
	parts := strings.Split(p, "/")
	if len(parts) != 3 || !gentooCategoryPattern.MatchString(parts[0]) || !gentooNamePattern.MatchString(parts[1]) {
		return false
	}
	vars := g2.ParseEbuildVariables(parts[2])
	return vars["PN"] == parts[1] && gentooStableVersionPattern.MatchString(vars["PV"]) && vars["PVR"] == vars["PV"]
}

// Convert common SPDX identifiers without guessing an unknown license grant.
// An explicit per-target license may use Gentoo's native license expression.
func gentooLicense(spdx, override string) (string, error) {
	if override != "" {
		spdx = override
	}
	switch spdx {
	case "MIT", "Apache-2.0", "ISC", "MPL-2.0", "CC0-1.0":
		return spdx, nil
	case "GPL-2.0-only":
		return "GPL-2", nil
	case "GPL-2.0-or-later":
		return "GPL-2+", nil
	case "GPL-3.0-only":
		return "GPL-3", nil
	case "GPL-3.0-or-later":
		return "GPL-3+", nil
	case "AGPL-3.0-only":
		return "AGPL-3", nil
	case "AGPL-3.0-or-later":
		return "AGPL-3+", nil
	case "BSD-2-Clause":
		return "BSD-2", nil
	case "BSD-3-Clause":
		return "BSD", nil
	}
	if override != "" {
		return override, nil
	}
	return "", fmt.Errorf("Gentoo license requires explicit target override for %q", spdx)
}

func safeSourceURL(s string) bool {
	u, err := url.Parse(s)
\\") && u.Fragment == ""
}

func gentooRecipe(ctx context.Context, supplier Supplier, repo string, rel ReleaseInfo, metadata Config, cfg Target, files map[string][]byte, hashes map[string]string) (File, []byte, error) {
	fail := func(err error) (File, []byte, error) { return File{}, nil, err }
	if !gentooCategoryPattern.MatchString(cfg.Category) {
		return fail(fmt.Errorf("Gentoo requires an explicit valid category"))
	}
	if cfg.ID == "" {
		cfg.ID = metadata.Name
		if cfg.Type == "binary" {
			cfg.ID += "-bin"
		}
	}
	version := strings.TrimPrefix(rel.Tag, "v")
	if !gentooNamePattern.MatchString(cfg.ID) || !gentooStableVersionPattern.MatchString(version) || cfg.Filename != "" {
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
	if cfg.Asset != "" && len(cfg.Assets) > 0 {
		return fail(fmt.Errorf("asset and assets are mutually exclusive"))
	}
	names := append([]string(nil), cfg.Assets...)
	if cfg.Asset != "" {
		names = []string{cfg.Asset}
	}
	var assets []Asset
	var body []byte
	if cfg.Type == "source" {
		body = files["ebuild-source/ebuild.tmpl"]
		if len(body) == 0 {
			body = files["ebuild-source.tmpl"]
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
			names = candidateAssets(rel.Assets, "arch", "binary")
		}
		if len(names) == 0 {
			return fail(fmt.Errorf("no compatible Linux binary archives"))
		}
		body = files["ebuild-binary/ebuild.tmpl"]
		if len(body) == 0 {
			body = files["ebuild-binary.tmpl"]
		}
		if len(body) == 0 {
			body, err = defaults.ReadFile("defaults/ebuild-binary/ebuild.tmpl")
			if err != nil {
				return fail(err)
			}
		}
	}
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
		a = platform(a)
		if cfg.Type == "binary" {
			if a.OS != "linux" || (a.Arch != "intel" && a.Arch != "arm") || platforms[a.Arch] || !strings.HasSuffix(a.Name, ".tar.gz") {
				return fail(fmt.Errorf("unsupported or duplicate Gentoo binary asset %s", name))
			}
			platforms[a.Arch] = true
		} else {
			cfg.SourceURL = a.URL
		}
		if hashes[name] == "" {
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
	d := TemplateData{Name: metadata.Name, Description: metadata.Description, Homepage: metadata.Homepage, License: license, Repository: repo, Tag: rel.Tag, Version: version, Target: cfg, Assets: assets}
	if len(assets) != 0 {
		d.Asset = assets[0]
	}
	data, err := render(string(body), d)
	if err != nil {
		return fail(err)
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
