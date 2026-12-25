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

func TestGentooPackageSummary(t *testing.T) {
	old := fstest.MapFS{
		"app-misc/g2-bin/g2-bin-0.0.112.ebuild":                   {Data: []byte("retained")},
		"app-misc/g2-bin/g2-bin-0.0.111.ebuild":                   {Data: []byte("removed")},
		"app-misc/g2-bin/Manifest":                                {Data: []byte("DIST g2-old.tar.gz 12 SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\nDIST g2-shared.tar.gz 14 SHA256 abcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcd\n")},
		"dev-util/g2-bin/Manifest":                                {Data: []byte("DIST independent.tar.gz 12 SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n")},
		"app-misc/shineyshot-bin/shineyshot-bin-1.0.10-r1.ebuild": {Data: []byte("old")},
		"app-misc/unchanged/unchanged-1.ebuild":                   {Data: []byte("same")},
	}
	newFS := fstest.MapFS{
		"app-misc/g2-bin/g2-bin-0.0.112.ebuild":                      {Data: []byte("retained")},
		"app-misc/g2-bin/g2-bin-0.0.113.ebuild":                      {Data: []byte("added")},
		"app-misc/g2-bin/Manifest":                                   {Data: []byte("DIST g2-new.tar.gz 12 SHA256 bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\nDIST g2-shared.tar.gz 14 SHA256 efabefabefabefabefabefabefabefabefabefabefabefabefabefabefabefab\n")},
		"app-misc/g2-bin/metadata.xml":                               {Data: []byte("metadata")},
		"app-misc/g2-bin/files/sample.patch":                         {Data: []byte("patch")},
		"dev-util/g2-bin/Manifest":                                   {Data: []byte("DIST independent.tar.gz 12 SHA256 bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\n")},
		"app-misc/shineyshot-bin/shineyshot-bin-1.0.10-r1.ebuild":    {Data: []byte("edited")},
		"app-misc/pull-packager-bin/pull-packager-bin-0.1.18.ebuild": {Data: []byte("new")},
		"app-misc/unchanged/unchanged-1.ebuild":                      {Data: []byte("same")},
	}
	body, err := defaults.ReadFile("defaults/summary.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := renderSummary(&buf, old, newFS, string(body)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| app-misc/g2-bin | 0.0.111, 0.0.112 | 0.0.112, 0.0.113 | −0.0.111; 0.0.112 retained; +0.0.113; Manifest: DIST +g2-new.tar.gz, DIST −g2-old.tar.gz, DIST checksum records changed: g2-shared.tar.gz; files/sample.patch added; metadata.xml added |",
		"| app-misc/pull-packager-bin | — | 0.1.18 | +0.1.18; Manifest evidence missing |",
		"| app-misc/shineyshot-bin | 1.0.10-r1 | 1.0.10-r1 | 1.0.10-r1 edited; Manifest evidence missing |",
		"| dev-util/g2-bin | — | — | Manifest: DIST checksum records changed: independent.tar.gz |",
	} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q in %s", want, buf.String())
		}
	}
	for _, unwanted := range []string{"| Manifest |", "| g2-bin-0.0.113 |", "app-misc/unchanged"} {
		if strings.Contains(buf.String(), unwanted) {
			t.Errorf("unexpected %q in %s", unwanted, buf.String())
		}
	}
}

func TestManifestSummaryMissingEvidence(t *testing.T) {
	for _, test := range []struct {
		old, next               string
		oldPresent, nextPresent bool
		want                    string
	}{
		{"", "DIST file 8 SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", false, true, "Manifest changed (before/after evidence missing)"},
		{"DIST file invalid SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "DIST file 8 SHA256 bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", true, true, "Manifest changed (incomplete DIST record evidence)"},
		{"DIST file 8 SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "DIST file 9 SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", true, true, "Manifest: DIST size changed: file"},
		{"DIST file 8 SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "DIST file 8 SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\nAUX patch 8 SHA256 bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", true, true, "Manifest updated (DIST records unchanged)"},
	} {
		if got := manifestSummary([]byte(test.old), []byte(test.next), test.oldPresent, test.nextPresent); got != test.want {
			t.Errorf("got %q, want %q", got, test.want)
		}
	}
}
