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
		"app-misc/g2-bin/metadata.xml":                            {Data: []byte(`<pkgmetadata><longdescription>Old description</longdescription><use><flag name="legacy">Old flag</flag><flag name="stable">Old text</flag></use></pkgmetadata>`)},
		"dev-util/g2-bin/Manifest":                                {Data: []byte("DIST independent.tar.gz 12 SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n")},
		"app-misc/shineyshot-bin/shineyshot-bin-1.0.10-r1.ebuild": {Data: []byte("old")},
		"app-misc/unchanged/unchanged-1.ebuild":                   {Data: []byte("same")},
	}
	newFS := fstest.MapFS{
		"app-misc/g2-bin/g2-bin-0.0.112.ebuild":                      {Data: []byte("retained")},
		"app-misc/g2-bin/g2-bin-0.0.113.ebuild":                      {Data: []byte("added")},
		"app-misc/g2-bin/Manifest":                                   {Data: []byte("DIST g2-new.tar.gz 12 SHA256 bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\nDIST g2-shared.tar.gz 14 SHA256 efabefabefabefabefabefabefabefabefabefabefabefabefabefabefabefab\n")},
		"app-misc/g2-bin/metadata.xml":                               {Data: []byte(`<pkgmetadata><longdescription>New description</longdescription><use><flag name="gui">New flag</flag><flag name="stable">New text</flag></use></pkgmetadata>`)},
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
		"| app-misc/g2-bin | −0.0.111, 0.0.112, +0.0.113 | files/sample.patch added; USE +gui; USE −legacy; USE stable description changed; description changed; Manifest DIST checksum records changed: g2-shared.tar.gz |",
		"| app-misc/pull-packager-bin | +0.1.18 | Manifest evidence missing |",
		"| app-misc/shineyshot-bin | 1.0.10-r1 | ebuild 1.0.10-r1 edited; Manifest evidence missing |",
		"| dev-util/g2-bin | — | Manifest DIST checksum records changed: independent.tar.gz |",
	} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q in %s", want, buf.String())
		}
	}
	for _, unwanted := range []string{"| Manifest |", "| g2-bin-0.0.113 |", "app-misc/unchanged", "DIST +g2-new.tar.gz", "DIST −g2-old.tar.gz", "Previous version"} {
		if strings.Contains(buf.String(), unwanted) {
			t.Errorf("unexpected %q in %s", unwanted, buf.String())
		}
	}
}

func TestManifestNotes(t *testing.T) {
	valid := "DIST file 8 SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	for _, tc := range []struct {
		name, old, next                                                       string
		oldPresent, nextPresent, oldHasVersions, newHasVersions, versionDelta bool
		want                                                                  string
	}{
		{"new package", "", valid, false, true, false, true, true, ""},
		{"removed package", valid, "", true, false, true, false, true, ""},
		{"missing previous", "", valid, false, true, true, true, true, "Manifest evidence missing"},
		{"invalid", "DIST file invalid SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", valid, true, true, true, true, false, "Manifest DIST record evidence invalid"},
		{"size", valid, "DIST file 9 SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", true, true, true, true, true, "Manifest DIST size changed: file"},
		{"ordinary new record", valid, valid + "\nDIST second 8 SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", true, true, true, true, true, ""},
		{"manifest-only record", valid, valid + "\nDIST second 8 SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", true, true, true, true, false, "Manifest DIST +second"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := strings.Join(manifestNotes([]byte(tc.old), []byte(tc.next), tc.oldPresent, tc.nextPresent, tc.oldHasVersions, tc.newHasVersions, tc.versionDelta), "; ")
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMetadataNotes(t *testing.T) {
	old := []byte(`<pkgmetadata><longdescription lang="en">Old description</longdescription><use><flag name="old">Old flag</flag><flag name="same">Old wording</flag></use></pkgmetadata>`)
	next := []byte(`<pkgmetadata><longdescription lang="en">New description</longdescription><use><flag name="new">New flag</flag><flag name="same">New wording</flag></use></pkgmetadata>`)
	want := "USE +new; USE −old; USE same description changed; description changed"
	if got := strings.Join(metadataNotes(old, next, true, true), "; "); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := strings.Join(metadataNotes(nil, next, false, true), "; "); !strings.HasPrefix(got, "metadata.xml added; USE +new") {
		t.Errorf("added metadata: %s", got)
	}
	if got := strings.Join(metadataNotes(old, nil, true, false), "; "); !strings.HasPrefix(got, "metadata.xml removed; USE −old") {
		t.Errorf("removed metadata: %s", got)
	}
	if got := strings.Join(metadataNotes(old, []byte("<broken"), true, true), "; "); got != "metadata.xml semantic evidence invalid" {
		t.Errorf("invalid metadata: %s", got)
	}
	duplicate := []byte(`<pkgmetadata><use><flag name="x">1</flag><flag name="x">2</flag></use></pkgmetadata>`)
	if got := strings.Join(metadataNotes(old, duplicate, true, true), "; "); !strings.Contains(got, "USE flag evidence ambiguous") {
		t.Errorf("duplicate flags: %s", got)
	}
}
