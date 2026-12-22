// SPDX-License-Identifier: AGPL-3.0-only

package overlaybundle

import (
	"bytes"
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"text/template"

	"golang.org/x/tools/txtar"
)

//go:embed preamble.tmpl
var defaultPreamble string

type InventoryItem struct{ Path, Purpose string }
type PreambleData struct {
	Generator, Version, Repository, Tag, Commit, SourceURL, ReleaseURL, IndexURL string
	Format                                                                       Format
	Packages                                                                     []string
	Files                                                                        []InventoryItem
}

type limitedPreamble struct{ bytes.Buffer }

func (w *limitedPreamble) Write(p []byte) (int, error) {
	if len(p) > MaxSize-w.Len() {
		return 0, fmt.Errorf("overlay bundle preamble too large")
	}
	return w.Buffer.Write(p)
}

// RenderPreamble renders documentation only. A nil override selects the
// embedded default; a pointer to an empty override deliberately omits prose.
func RenderPreamble(data PreambleData, override *string) ([]byte, error) {
	source := defaultPreamble
	if override != nil {
		source = *override
	}
	data.Packages = slices.Clone(data.Packages)
	data.Files = slices.Clone(data.Files)
	slices.Sort(data.Packages)
	slices.SortFunc(data.Files, func(a, b InventoryItem) int { return strings.Compare(a.Path, b.Path) })
	t, err := template.New("gentoo-overlay-preamble").Option("missingkey=error").Parse(source)
	if err != nil {
		return nil, err
	}
	var out limitedPreamble
	if err = t.Execute(&out, data); err != nil {
		return nil, err
	}
	if len(txtar.Parse(out.Bytes()).Files) != 0 {
		return nil, fmt.Errorf("overlay bundle preamble contains a TXTAR file marker")
	}
	return out.Bytes(), nil
}
