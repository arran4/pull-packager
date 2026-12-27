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
	want := `# Package updates

| Package | Previous version | New version | Change |
| --- | --- | --- | --- |
| other | — | 2.0.0 | Added |
| app | 1.0.0 | 1.1.0 | Version changed |
`
	if got := buf.String(); got != want {
		t.Fatalf("summary mismatch:\n%s\nwant:\n%s", got, want)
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
	want := `# Package updates

| Package | Versions | Manifest | Metadata | Notes |
| --- | --- | --- | --- | --- |
| app-misc/g2-bin | −0.0.111, 0.0.112, +0.0.113 | Modified; Manifest DIST checksum records changed: g2-shared.tar.gz | Modified; USE +gui; USE −legacy; USE stable description changed; description changed | files/sample.patch added |
| app-misc/pull-packager-bin | +0.1.18 | Manifest evidence missing | — | — |
| app-misc/shineyshot-bin | 1.0.10-r1 | Manifest evidence missing | — | ebuild 1.0.10-r1 edited |
| dev-util/g2-bin | — | Modified; Manifest DIST checksum records changed: independent.tar.gz | — | — |
`
	if got := buf.String(); got != want {
		t.Fatalf("summary mismatch:\n%s\nwant:\n%s", got, want)
	}
	// Custom templates retain the previous combined Notes and Change fields.
	buf.Reset()
	if err := renderSummary(&buf, old, newFS, "{{range gentooRows .}}{{.Package}}: {{.Notes}} = {{.Change}}\n{{end}}"); err != nil {
		t.Fatal(err)
	}
	wantLegacy := `app-misc/g2-bin: files/sample.patch added; USE +gui; USE −legacy; USE stable description changed; description changed; Manifest DIST checksum records changed: g2-shared.tar.gz = files/sample.patch added; USE +gui; USE −legacy; USE stable description changed; description changed; Manifest DIST checksum records changed: g2-shared.tar.gz
app-misc/pull-packager-bin: Manifest evidence missing = Manifest evidence missing
app-misc/shineyshot-bin: ebuild 1.0.10-r1 edited; Manifest evidence missing = ebuild 1.0.10-r1 edited; Manifest evidence missing
dev-util/g2-bin: Manifest DIST checksum records changed: independent.tar.gz = Manifest DIST checksum records changed: independent.tar.gz
`
	if got := buf.String(); got != wantLegacy {
		t.Fatalf("custom summary mismatch:\n%s\nwant:\n%s", got, wantLegacy)
	}
}

func TestGentooPublication1266Summary(t *testing.T) {
	// Actual #1266 package/version set, with compact valid representative
	// Manifest records preserving the exact observed additions/retentions.
	// Contents of retained ebuilds and metadata remain byte-identical.
	record := func(name string) string {
		return "DIST " + name + " 8 SHA256 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"
	}
	meta := []byte(`<pkgmetadata><maintainer type="person"><email>gentoo@arran4.com</email><name>Arran Ubels</name></maintainer><upstream><remote-id type="github">arran4/phonenumber</remote-id></upstream></pkgmetadata>`)
	old := fstest.MapFS{
		"app-misc/pull-packager-bin/pull-packager-bin-0.1.17.ebuild": {Data: []byte("retained")},
		"app-misc/pull-packager-bin/pull-packager-bin-0.1.18.ebuild": {Data: []byte("retained")},
		"app-misc/pull-packager-bin/Manifest":                        {Data: []byte(record("pull-packager_0.1.17_linux_amd64.tar.gz") + record("pull-packager_0.1.18_linux_amd64.tar.gz"))},
		"app-misc/pull-packager-bin/metadata.xml":                    {Data: []byte("<pkgmetadata/>")},
	}
	next := fstest.MapFS{}
	for name, file := range old {
		next[name] = file
	}
	next["app-misc/pull-packager-bin/pull-packager-bin-0.1.19.ebuild"] = &fstest.MapFile{Data: []byte("added")}
	next["app-misc/pull-packager-bin/Manifest"] = &fstest.MapFile{Data: append(append([]byte(nil), old["app-misc/pull-packager-bin/Manifest"].Data...), []byte(record("pull-packager_0.1.19_linux_amd64.tar.gz"))...)}
	next["media-gfx/phonenumber-bin/phonenumber-bin-1.0.17.ebuild"] = &fstest.MapFile{Data: []byte("added")}
	next["media-gfx/phonenumber-bin/Manifest"] = &fstest.MapFile{Data: []byte(record("phonenumber_1.0.17_linux_amd64.tar.gz") + record("phonenumber_1.0.17_linux_arm64.tar.gz"))}
	next["media-gfx/phonenumber-bin/metadata.xml"] = &fstest.MapFile{Data: meta}
	body, err := defaults.ReadFile("defaults/summary.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := renderSummary(&buf, old, next, string(body)); err != nil {
		t.Fatal(err)
	}
	want := `# Package updates

| Package | Versions | Manifest | Metadata | Notes |
| --- | --- | --- | --- | --- |
| app-misc/pull-packager-bin | 0.1.17, 0.1.18, +0.1.19 | Modified | — | — |
| media-gfx/phonenumber-bin | +1.0.17 | Added | Added; maintainers changed; upstream metadata changed | — |
`
	if got := buf.String(); got != want {
		t.Fatalf("summary mismatch:\n%s\nwant:\n%s", got, want)
	}
	buf.Reset()
	if err := renderSummary(&buf, next, old, string(body)); err != nil {
		t.Fatal(err)
	}
	want = `# Package updates

| Package | Versions | Manifest | Metadata | Notes |
| --- | --- | --- | --- | --- |
| app-misc/pull-packager-bin | 0.1.17, 0.1.18, −0.1.19 | Modified | — | — |
| media-gfx/phonenumber-bin | −1.0.17 | Removed | Removed; maintainers changed; upstream metadata changed | — |
`
	if got := buf.String(); got != want {
		t.Fatalf("reverse summary mismatch:\n%s\nwant:\n%s", got, want)
	}
}

func TestGentooCacheSummary(t *testing.T) {
	old := fstest.MapFS{
		"app-misc/foo/foo-1.0.ebuild":                  {Data: []byte("old")},
		"app-misc/foo/foo-1.1.ebuild":                  {Data: []byte("retained")},
		"metadata/md5-cache/app-misc/foo-1.0":          {Data: []byte("old")},
		"metadata/md5-cache/app-misc/foo-1.1":          {Data: []byte("previous")},
		"app-misc/cache-only/cache-only-2.3-r1.ebuild": {Data: []byte("same")},
		"dev-util/foo/foo-1.1.ebuild":                  {Data: []byte("same")},
		"metadata/md5-cache/dev-util/foo-1.1":          {Data: []byte("same")},
	}
	next := fstest.MapFS{
		"app-misc/foo/foo-1.1.ebuild":                   {Data: []byte("retained")},
		"app-misc/foo/foo-1.2.ebuild":                   {Data: []byte("new")},
		"metadata/md5-cache/app-misc/foo-1.1":           {Data: []byte("corrected")},
		"metadata/md5-cache/app-misc/foo-1.2":           {Data: []byte("new")},
		"app-misc/cache-only/cache-only-2.3-r1.ebuild":  {Data: []byte("same")},
		"metadata/md5-cache/app-misc/cache-only-2.3-r1": {Data: []byte("repaired")},
		"dev-util/foo/foo-1.1.ebuild":                   {Data: []byte("same")},
		"metadata/md5-cache/dev-util/foo-1.1":           {Data: []byte("same")},
	}
	body, err := defaults.ReadFile("defaults/summary.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := renderSummary(&buf, old, next, string(body)); err != nil {
		t.Fatal(err)
	}
	want := `# Package updates

| Package | Versions | Manifest | Metadata | Notes |
| --- | --- | --- | --- | --- |
| app-misc/cache-only | 2.3-r1 | Manifest evidence missing | — | md5-cache 2.3-r1 added |
| app-misc/foo | −1.0, 1.1, +1.2 | Manifest evidence missing | — | md5-cache 1.1 modified |
`
	if got := buf.String(); got != want {
		t.Fatalf("summary mismatch:\n%s\nwant:\n%s", got, want)
	}
	buf.Reset()
	if err := renderSummary(&buf, next, old, string(body)); err != nil {
		t.Fatal(err)
	}
	want = `# Package updates

| Package | Versions | Manifest | Metadata | Notes |
| --- | --- | --- | --- | --- |
| app-misc/cache-only | 2.3-r1 | Manifest evidence missing | — | md5-cache 2.3-r1 removed |
| app-misc/foo | +1.0, 1.1, −1.2 | Manifest evidence missing | — | md5-cache 1.1 modified |
`
	if got := buf.String(); got != want {
		t.Fatalf("reverse summary mismatch:\n%s\nwant:\n%s", got, want)
	}
	next["metadata/md5-cache/app-misc/unknown-1.0"] = &fstest.MapFile{Data: []byte("orphan")}
	if err := renderSummary(&buf, old, next, string(body)); err == nil || err.Error() != "Gentoo cache summary has no exact recipe: metadata/md5-cache/app-misc/unknown-1.0" {
		t.Fatalf("unexpected orphan-cache diagnostic: %v", err)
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
