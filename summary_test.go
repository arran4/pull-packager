// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"strings"
	"testing"
	"testing/fstest"
)

func TestPackageSummary(t *testing.T) {
	old := fstest.MapFS{"bucket/app.json": {Data: []byte(`{"version":"1.0.0"}`)}}
	newFS := fstest.MapFS{"bucket/app.json": {Data: []byte(`{"version":"1.1.0"}`)}, "Casks/other.rb": {Data: []byte("version \"2.0.0\"\n")}}
	body, err := defaults.ReadFile("defaults/summary.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := renderSummary(&buf, old, newFS, string(body)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"| app | 1.0.0 | 1.1.0 | Version changed |", "| other | — | 2.0.0 | Added |"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q in %s", want, buf.String())
		}
	}
}
