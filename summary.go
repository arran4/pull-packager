// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"text/template"
)

type PackageChange struct {
	Package, Before, After, Change string
	Versions, Notes                string
	Manifest, Metadata, OtherNotes string
	Gentoo                         bool
}

var versionPatterns = map[string]*regexp.Regexp{
	".rb":      regexp.MustCompile(`(?m)^\s*version\s+["']([^"']+)["']`),
	"PKGBUILD": regexp.MustCompile(`(?m)^\s*pkgver=["']?([^"'\s]+)`),
	".nix":     regexp.MustCompile(`(?m)^\s*version\s*=\s*"([^"]+)"`),
	".yaml":    regexp.MustCompile(`(?m)^PackageVersion:\s*"?([^"\s]+)`),
}

func packageVersion(name string, data []byte) string {
	if strings.HasSuffix(name, ".json") {
		var manifest struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(data, &manifest) == nil {
			return manifest.Version
		}
		return ""
	}
	key := path.Ext(name)
	if path.Base(name) == "PKGBUILD" {
		key = "PKGBUILD"
	}
	if re := versionPatterns[key]; re != nil {
		if m := re.FindSubmatch(data); len(m) == 2 {
			return string(m[1])
		}
	}
	return ""
}

func packageName(name string) string {
	if strings.HasPrefix(name, "packages/") {
		parts := strings.Split(name, "/")
		if len(parts) > 2 {
			return parts[1]
		}
	}
	return strings.TrimSuffix(path.Base(name), path.Ext(name))
}

func changes(before, after fs.FS) ([]PackageChange, error) {
	paths := map[string]bool{}
	for _, tree := range []fs.FS{before, after} {
		if err := fs.WalkDir(tree, ".", func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() {
				if !d.Type().IsRegular() {
					return fmt.Errorf("not a regular file: %s", name)
				}
				paths[name] = true
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	names := make([]string, 0, len(paths))
	for name := range paths {
		names = append(names, name)
	}
	sort.Strings(names)
	var result []PackageChange
	gentoo, err := gentooSummary(before, after, names)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if _, ok := gentoo[summaryPackagePath(name)]; ok || gentooCacheSummaryPath(name) {
			continue
		}
		old, oldErr := fs.ReadFile(before, name)
		newData, newErr := fs.ReadFile(after, name)
		if oldErr != nil && !os.IsNotExist(oldErr) {
			return nil, oldErr
		}
		if newErr != nil && !os.IsNotExist(newErr) {
			return nil, newErr
		}
		if oldErr == nil && newErr == nil && bytes.Equal(old, newData) {
			continue
		}
		change := PackageChange{Package: packageName(name), Before: packageVersion(name, old), After: packageVersion(name, newData)}
		switch {
		case os.IsNotExist(oldErr):
			change.Change = "Added"
		case os.IsNotExist(newErr):
			change.Change = "Removed"
		case change.Before != "" && change.After != "" && change.Before != change.After:
			change.Change = "Version changed"
		default:
			change.Change = "Package metadata changed"
		}
		result = append(result, change)
	}
	for _, pkg := range gentoo {
		if pkg.Versions != "" || pkg.Notes != "" || pkg.Manifest != "" || pkg.Metadata != "" {
			result = append(result, pkg)
		}
	}
	// Preserve the original order for other package managers.
	if len(gentoo) > 0 {
		sort.SliceStable(result, func(i, j int) bool { return result[i].Package < result[j].Package })
	}
	return result, nil
}

func summaryCell(value string) string {
	if value == "" {
		return "—"
	}
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "|", "&#124;", "`", "&#96;", "\n", " ", "\r", " ").Replace(value)
}

func filterSummaryRows(rows []PackageChange, gentoo bool) []PackageChange {
	var result []PackageChange
	for _, row := range rows {
		if row.Gentoo == gentoo {
			result = append(result, row)
		}
	}
	return result
}

func renderSummary(out io.Writer, before, after fs.FS, body string) error {
	rows, err := changes(before, after)
	if err != nil {
		return err
	}
	t, err := template.New("summary").Funcs(template.FuncMap{"cell": summaryCell, "gentooRows": func(all []PackageChange) []PackageChange { return filterSummaryRows(all, true) }, "otherRows": func(all []PackageChange) []PackageChange { return filterSummaryRows(all, false) }}).Parse(body)
	if err != nil {
		return err
	}
	return t.Execute(out, rows)
}

// Summarize is a subcommand `pull-packager summarize` -- Render a package change summary.
// Flags:
//
//	before: --before (required)
//	after: --after (required)
//	output: --output (required)
//	templateFile: --template-file
func Summarize(before, after, output, templateFile string) error {
	body, err := defaults.ReadFile("defaults/summary.tmpl")
	if templateFile != "" {
		body, err = os.ReadFile(templateFile)
	}
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := renderSummary(&buf, os.DirFS(before), os.DirFS(after), string(body)); err != nil {
		return err
	}
	return os.WriteFile(output, buf.Bytes(), 0644)
}
