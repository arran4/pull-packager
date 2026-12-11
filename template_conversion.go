// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"gopkg.in/yaml.v3"
)

// templateFormats includes the requested output format followed by the
// intermediate formats, in filename order (execution is right to left).
func templateFormats(name, output string) []string {
	suffix := strings.TrimSuffix(strings.TrimPrefix(name, output), ".tmpl")
	return append([]string{strings.TrimPrefix(path.Ext(output), ".")}, strings.Split(strings.TrimPrefix(suffix, "."), ".")...)
}

func validTemplateChain(name, output string) bool {
	if !strings.HasPrefix(name, output+".") || !strings.HasSuffix(name, ".tmpl") {
		return false
	}
	if name == output+".tmpl" {
		return true
	}
	formats := templateFormats(name, output)
	for i := len(formats) - 1; i > 0; i-- {
		from, to := formats[i], formats[i-1]
		if from == "" || to == "" || (from != to && !(from == "yaml" && to == "json")) || from == "tmpl" || to == "tmpl" {
			return false
		}
	}
	return true
}

// selectPackageTemplate resolves a logical output name to exactly one input
// template. A conversion suffix is explicit, never a fallback on parse failure.
func selectPackageTemplate(files map[string][]byte, output string) (string, error) {
	var selected string
	for name, body := range files {
		if !strings.HasPrefix(name, output+".") || !strings.HasSuffix(name, ".tmpl") {
			continue
		}
		if !validTemplateChain(name, output) {
			return "", fmt.Errorf("unsupported template extension chain %q for %q", name, output)
		}
		if selected != "" || len(bytes.TrimSpace(body)) == 0 {
			return "", fmt.Errorf("expected exactly one nonempty template for %q", output)
		}
		selected = name
	}
	return selected, nil
}

// renderPackageTemplate processes the input from the rightmost suffix inward:
// render .tmpl, decode .yaml (if present), then encode the .json output.
// The final destination is supplied by the package recipe, not inferred from
// arbitrary filename components; .metainfo.xml.tmpl is ordinary text.
func renderPackageTemplate(name, output string, files map[string][]byte, d TemplateData) ([]byte, error) {
	body, ok := files[name]
	if !ok {
		return nil, fmt.Errorf("missing template %q", name)
	}
	if !validTemplateChain(name, output) {
		return nil, fmt.Errorf("unsupported template extension chain %q for %q", name, output)
	}
	raw, err := renderWithFiles(string(body), d, files)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if name == output+".tmpl" {
		return raw, nil
	}
	formats := templateFormats(name, output)
	for i := len(formats) - 1; i > 0; i-- {
		if formats[i] == formats[i-1] {
			continue
		}
		raw, err = convertYAMLToJSON(name, raw)
		if err != nil {
			return nil, err
		}
	}
	return raw, nil
}

func convertYAMLToJSON(name string, raw []byte) ([]byte, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: expected exactly one YAML document", name)
	}
	if value == nil {
		return nil, fmt.Errorf("%s: expected a non-null YAML document", name)
	}
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("%s: cannot encode YAML as JSON: %w", name, err)
	}
	return append(b, '\n'), nil
}
