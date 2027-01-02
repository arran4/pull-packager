// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/arran4/g2"
)

func metadataConfigTestFiles(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	result := map[string][]byte{}
	fsys := os.DirFS(dir)
	if err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		result[p] = body
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return result
}

// The two TXTAR locations really produce and place the same complete native
// package. Include an unrelated invalid producer configuration in the receiver
// main object to ensure receiver metadata decoding does not invoke readConfig.
func TestGentooMetadataConfigFormsTXTAR(t *testing.T) {
	ctx := context.Background()
	fixture, err := load(os.DirFS("."), "testdata/gentoo-producer-metadata.txtar")
	if err != nil {
		t.Fatal(err)
	}
	const repo = "owner/app"
	const pkg = "app-misc/app"
	produce := func(main, dedicated string) map[string][]byte {
		t.Helper()
		config := "-- config.json --\n" + string(fixture[main]) + "\n-- ebuild-source/ebuild.tmpl --\n" + string(fixture["producer/ebuild-source/ebuild.tmpl"])
		if dedicated != "" {
			config += "-- gentoo-metadata.json --\n" + string(fixture[dedicated])
		}
		out := filepath.Join(t.TempDir(), "producer")
		if err := release(ctx, fixtureGentooSupplier(t, ReleaseInfo{Tag: "v1.2.3"}, "app", ""), fstest.MapFS{"config": {Data: []byte(config)}}, repo, "config", "v1.2.3", out, false, ""); err != nil {
			t.Fatal(err)
		}
		return metadataConfigTestFiles(t, out)
	}
	inline := produce("producer/config-inline.json", "")
	dedicated := produce("producer/config-without-metadata.json", "producer/gentoo-metadata.json")
	both := produce("producer/config-inline.json", "producer/gentoo-metadata.json")
	legacy := produce("producer/config.json", "")
	for name, result := range map[string]map[string][]byte{"dedicated": dedicated, "both": both, "legacy": legacy} {
		if !reflect.DeepEqual(inline, result) {
			for filename, want := range inline {
				if !reflect.DeepEqual(want, result[filename]) {
					t.Errorf("%s %s:\nwant %s\ngot %s", name, filename, want, result[filename])
				}
			}
			t.Fatalf("whole producer output differs across metadata declaration forms (%s: %d files versus %d)", name, len(inline), len(result))
		}
	}
	if got := string(inline["app-1.2.3.ebuild.metadata.xml"]); got != string(fixture["expected/metadata.xml"]) {
		t.Fatalf("unexpected native XML:\n%s", got)
	}

	// The forms also agree exactly for explicit empty and unspecified
	// declarations; explicit empty generates the native comment companion.
	emptyInline := produce("producer/config-inline-unmaintained.json", "")
	emptyDedicated := produce("producer/config-without-metadata.json", "producer/gentoo-metadata-unmaintained.json")
	if !reflect.DeepEqual(emptyInline, emptyDedicated) ||
		!strings.Contains(string(emptyInline["app-1.2.3.ebuild.metadata.xml"]), "<!-- maintainer-needed -->") {
		t.Fatal("explicit unmaintained declarations differ or lost the native comment")
	}
	// Old releases with no companion use the receiver's scoped fallback.
	assets := produce("producer/config-without-metadata.json", "")
	if unspecified := produce("producer/config-inline-unspecified.json", ""); !reflect.DeepEqual(assets, unspecified) {
		t.Fatal("null must omit the sidecar just as an absent declaration does")
	}
	var idx Index
	if err := json.Unmarshal(assets[indexName], &idx); err != nil || len(idx.Files) != 1 {
		t.Fatalf("legacy index: %+v %v", idx, err)
	}
	f := receiverFixture{release: ReleaseInfo{Tag: idx.Tag}, assets: assets}
	for name := range assets {
		f.release.Assets = append(f.release.Assets, Asset{Name: name})
	}
	fetcher := receiverFetcher(func(url string, hashes []string) (*g2.Checksums, error) {
		record, err := hashGentooLocalFile(strings.NewReader(url), "DIST", path.Base(url), hashes)
		if err != nil {
			return nil, err
		}
		cs := &g2.Checksums{Size: record.Size, Hashes: map[string]string{}}
		for _, h := range record.Hashes {
			cs.Hashes[h.Type] = h.Value
		}
		return cs, nil
	})
	stage := func(files map[string][]byte) map[string][]byte {
		t.Helper()
		policy, err := parseGentooMetadataPolicy(files)
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(t.TempDir(), "receiver")
		base := fstest.MapFS{"metadata/layout.conf": {Data: fixture["base/metadata/layout.conf"]}}
		if err := pullGentoo(ctx, f, base, []string{repo}, dst, fetcher, nil, policy); err != nil {
			t.Fatal(err)
		}
		return metadataConfigTestFiles(t, dst)
	}
	receiverInline := stage(map[string][]byte{"config.json": fixture["receiver/config-inline.json"]})
	receiverDedicated := stage(map[string][]byte{"gentoo-metadata.json": fixture["receiver/gentoo-metadata.json"]})
	receiverBoth := stage(map[string][]byte{"config.json": fixture["receiver/config-inline.json"], "gentoo-metadata.json": fixture["receiver/gentoo-metadata.json"]})
	if !reflect.DeepEqual(receiverInline, receiverDedicated) || !reflect.DeepEqual(receiverInline, receiverBoth) {
		t.Fatal("whole staged ebuild, Manifest or metadata differs across receiver declaration forms")
	}
	if got := string(receiverInline[pkg+"/metadata.xml"]); got != string(fixture["expected/fallback.xml"]) {
		t.Fatalf("unexpected fallback XML:\n%s", got)
	}
	if !strings.Contains(string(receiverInline[pkg+"/Manifest"]), "MISC metadata.xml ") {
		t.Fatal("missing metadata in thick Manifest")
	}

	pluralFiles := map[string][]byte{
		"config.json":          fixture["receiver/config-inline-packages.json"],
		"gentoo-metadata.json": fixture["receiver/gentoo-metadata-packages-split.json"],
	}
	if got := stage(pluralFiles); !reflect.DeepEqual(receiverInline, got) {
		t.Fatal("plural scope changed native receiver ebuild, Manifest or XML")
	}
	policy, err := parseGentooMetadataPolicy(pluralFiles)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const second = "app-misc/app-bin"
	if changed, err := stageGentooMetadata(fstest.MapFS{}, root, second, repo, policy, nil); err != nil || !changed {
		t.Fatalf("second scoped package: changed=%v, err=%v", changed, err)
	}
	if got := mustReadReceiverFile(t, root.FS(), second+"/metadata.xml"); got != string(fixture["expected/fallback.xml"]) {
		t.Fatalf("second package received wrong metadata: %s", got)
	}
	// Neither a list fallback nor a producer companion replaces existing XML.
	existing := fstest.MapFS{pkg + "/metadata.xml": {Data: []byte("operator owned XML")}}
	if changed, err := stageGentooMetadata(existing, root, pkg, repo, policy, fixture["expected/metadata.xml"]); err != nil || changed {
		t.Fatalf("existing XML not preserved: changed=%v, err=%v", changed, err)
	}
	if _, err := root.Stat(pkg + "/metadata.xml"); !os.IsNotExist(err) {
		t.Fatalf("unexpected staged replacement: %v", err)
	}
	if changed, err := stageGentooMetadata(fstest.MapFS{}, root, pkg, repo, policy, fixture["expected/metadata.xml"]); err != nil || !changed {
		t.Fatalf("producer first-registration metadata: changed=%v, err=%v", changed, err)
	}
	if got := mustReadReceiverFile(t, root.FS(), pkg+"/metadata.xml"); got != string(fixture["expected/metadata.xml"]) {
		t.Fatalf("producer metadata was overridden: %s", got)
	}
}

func TestGentooMetadataConfigConflictsAndRoles(t *testing.T) {
	const named = `[{"type":"person","email":"contact@example.invalid"}]`
	for _, tc := range []struct {
		name, main, special string
		receiver, wantErr   bool
	}{
		{"producer inline", `{"gentoo-metadata":{"maintainers":` + named + `}}`, "", false, false},
		{"producer dedicated", "{}", `{"maintainers":` + named + `}`, false, false},
		{"producer alias plus identical dedicated", `{"gentoo-maintainers":` + named + `}`, `{"maintainers":` + named + `}`, false, false},
		{"producer conflict", `{"gentoo-metadata":{"maintainers":` + named + `}}`, `{"maintainers":[]}`, false, true},
		{"producer same-layer alias conflict", `{"gentoo-metadata":{"maintainers":` + named + `},"gentoo-maintainers":[]}`, "", false, true},
		{"producer same-layer alias equal", `{"gentoo-metadata":{"maintainers":` + named + `},"gentoo-maintainers":` + named + `}`, "", false, false},
		{"producer receiver-only field", `{"gentoo-metadata":{"fallbacks":[]}}`, "", false, true},
		{"producer receiver-only dedicated", "{}", `{"fallbacks":[]}`, false, true},
		{"receiver legacy standalone", "", `{"fallbacks":[{"repository":"owner/app","maintainers":[]}]}`, true, false},
		{"receiver inline doesn't validate producer version", `{"version":9,"targets":false,"gentoo-metadata":{"fallbacks":[{"repository":"owner/app","maintainers":[]}]}}`, "", true, false},
		{"receiver fallback conflict", `{"gentoo-metadata":{"fallbacks":[]}}`, `{"fallbacks":[{"repository":"owner/app","maintainers":[]}]}`, true, true},
		{"receiver nonempty global inline", `{"gentoo-metadata":{"maintainers":` + named + `}}`, "", true, true},
		{"receiver nonempty legacy alias", `{"gentoo-maintainers":` + named + `}`, "", true, true},
		{"receiver legacy empty standalone", "", `{"maintainers":[]}`, true, false},
		{"receiver duplicate field", `{"gentoo-metadata":{"fallbacks":[],"fallbacks":[]}}`, "", true, true},
		{"producer duplicate canonical field", `{"gentoo-metadata":{},"Gentoo-Metadata":{}}`, "", false, true},
		{"producer duplicate nested field", "{}", `{"maintainers":[],"maintainers":null}`, false, true},
		{"producer duplicate contact field", "{}", `{"maintainers":[{"type":"person","email":"a@example.invalid","Email":"b@example.invalid"}]}`, false, true},
		{"receiver duplicate fallback field", "", `{"fallbacks":[{"repository":"owner/app","repository":"other/app","maintainers":[]}]}`, true, true},
		{"producer unknown field", "{}", `{"typo":[]}`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string][]byte{}
			if tc.main != "" {
				files["config.json"] = []byte(tc.main)
			}
			if tc.special != "" {
				files["gentoo-metadata.json"] = []byte(tc.special)
			}
			var err error
			if tc.receiver {
				_, err = parseGentooMetadataPolicy(files)
			} else {
				_, err = readConfig(files)
			}
			if (err != nil) != tc.wantErr {
				t.Fatalf("error = %v; expected failure=%v", err, tc.wantErr)
			}
		})
	}
}

func TestGentooMetadataTargetOverrideForms(t *testing.T) {
	const named = `[{"type":"person","email":"contact@example.invalid"}]`
	const other = `[{"type":"person","email":"other@example.invalid"}]`
	for _, tc := range []struct {
		name, main, fragment, special string
		want                          string
		wantErr                       bool
	}{
		{"canonical overrides legacy in target fragment", `{"targets":{"ebuild-binary":{"category":"app-misc","gentoo-maintainers":` + named + `}}}`, `{"gentoo-metadata":{"maintainers":[]}}`, "", "empty", false},
		{"legacy overrides canonical in target fragment", `{"targets":{"ebuild-binary":{"category":"app-misc","gentoo-metadata":{"maintainers":` + named + `}}}}`, `{"gentoo-maintainers":[]}`, "", "empty", false},
		{"canonical overrides legacy profile", `{"profiles":{"custom":{"gentoo-maintainers":` + named + `}},"targets":{"ebuild-binary":{"category":"app-misc","extends":"custom","gentoo-metadata":{"maintainers":[]}}}}`, "", "", "empty", false},
		{"legacy overrides canonical profile", `{"profiles":{"custom":{"gentoo-metadata":{"maintainers":` + named + `}}},"targets":{"ebuild-binary":{"category":"app-misc","extends":"custom","gentoo-maintainers":[]}}}`, "", "", "empty", false},
		{"canonical overrides legacy group", `{"target-groups":[{"targets":["ebuild-binary"],"defaults":{"category":"app-misc","gentoo-maintainers":` + named + `}}],"targets":{"ebuild-binary":{"gentoo-metadata":{"maintainers":[]}}}}`, "", "", "empty", false},
		{"null resets profile to common", `{"gentoo-metadata":{"maintainers":` + named + `},"profiles":{"custom":{"gentoo-maintainers":` + other + `}},"targets":{"ebuild-binary":{"category":"app-misc","extends":"custom","gentoo-metadata":null}}}`, "", "", "contact@example.invalid", false},
		{"omitted target inherits dedicated", `{"targets":{"ebuild-binary":{"category":"app-misc"}}}`, "", `{"maintainers":` + named + `}`, "contact@example.invalid", false},
		{"explicit empty target overrides dedicated", `{"targets":{"ebuild-binary":{"category":"app-misc","gentoo-metadata":{"maintainers":[]}}}}`, "", `{"maintainers":` + named + `}`, "empty", false},
		{"omitted everywhere", `{"targets":{"ebuild-binary":{"category":"app-misc"}}}`, "", "", "omitted", false},
		{"same-layer alias conflict", `{"targets":{"ebuild-binary":{"category":"app-misc","gentoo-maintainers":` + named + `,"gentoo-metadata":{"maintainers":[]}}}}`, "", "", "", true},
		{"target receiver-only fallback", `{"targets":{"ebuild-binary":{"category":"app-misc","gentoo-metadata":{"fallbacks":[]}}}}`, "", "", "", true},
		{"duplicate target field", `{"targets":{"ebuild-binary":{"category":"app-misc","gentoo-metadata":{},"gentoo-metadata":{}}}}`, "", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string][]byte{"config.json": []byte(tc.main)}
			if tc.fragment != "" {
				files["ebuild-binary-config.json"] = []byte(tc.fragment)
			}
			if tc.special != "" {
				files["gentoo-metadata.json"] = []byte(tc.special)
			}
			c, err := readConfig(files)
			if (err != nil) != tc.wantErr {
				t.Fatalf("error = %v; expected failure=%v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			maintainers := effectiveGentooMaintainers(c, c.Targets["ebuild-binary"])
			got := "omitted"
			if maintainers != nil {
				got = "empty"
				if len(*maintainers) != 0 {
					got = (*maintainers)[0].Email
				}
			}
			if got != tc.want {
				t.Fatalf("effective maintainers = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestGentooMetadataPackageScopes(t *testing.T) {
	const defaults = `{"repository":"owner/tool","maintainers":[{"type":"person","email":"default@example.invalid"}]}`
	const both = `{"repository":"OWNER/Tool","packages":["app-misc/tool-bin","app-misc/tool"],"maintainers":[{"type":"person","email":"specific@example.invalid"}]}`
	const empty = `{"repository":"owner/tool","packages":["app-misc/other"],"maintainers":[]}`
	const splitA = `{"repository":"owner/tool","package":"app-misc/tool","maintainers":[{"type":"person","email":"specific@example.invalid"}]}`
	const splitB = `{"repository":"owner/tool","package":"app-misc/tool-bin","maintainers":[{"type":"person","email":"specific@example.invalid"}]}`
	policyJSON := func(entries ...string) string { return `{"fallbacks":[` + strings.Join(entries, ",") + `]}` }
	for _, entries := range [][]string{{defaults, both, empty}, {empty, both, defaults}, {splitA, empty, defaults, splitB}} {
		policy, err := parseGentooMetadataPolicy(map[string][]byte{"gentoo-metadata.json": []byte(policyJSON(entries...))})
		if err != nil {
			t.Fatal(err)
		}
		for pkg, want := range map[string]string{"app-misc/tool": "specific@example.invalid", "app-misc/tool-bin": "specific@example.invalid", "app-misc/other": "", "app-misc/unmatched": "default@example.invalid"} {
			got := policy.fallback(pkg, "owner/tool")
			if want == "" {
				if got == nil || len(got) != 0 {
					t.Fatalf("explicit empty scope lost: %+v", got)
				}
			} else if len(got) != 1 || got[0].Email != want {
				t.Fatalf("%s: %+v, want %s", pkg, got, want)
			}
		}
		if got := policy.fallback("app-misc/tool", "other/tool"); got != nil {
			t.Fatalf("scope escaped producer: %+v", got)
		}
	}
	// The same semantic scope can be grouped, split, and reordered across the
	// two TXTAR locations without a conflict.
	inline := `{"gentoo-metadata":` + policyJSON(defaults, both, empty) + `}`
	files := map[string][]byte{
		"config.json":          []byte(inline),
		"gentoo-metadata.json": []byte(policyJSON(splitB, empty, splitA, defaults)),
	}
	if _, err := parseGentooMetadataPolicy(files); err != nil {
		t.Fatal(err)
	}
	files["gentoo-metadata.json"] = []byte(policyJSON(splitA, empty, defaults))
	if _, err := parseGentooMetadataPolicy(files); err == nil {
		t.Fatal("missing scope accepted as equal")
	}
}

func TestGentooMetadataPackageScopesRejectAmbiguity(t *testing.T) {
	for _, entry := range []string{
		`"package":"app-misc/tool","packages":["app-misc/tool"],"maintainers":[]`,
		`"package":null,"maintainers":[]`,
		`"package":"","maintainers":[]`,
		`"packages":null,"maintainers":[]`,
		`"packages":[],"maintainers":[]`,
		`"packages":[""],"maintainers":[]`,
		`"packages":[null],"maintainers":[]`,
		`"packages":["app-misc/tool","app-misc/tool"],"maintainers":[]`,
		`"packages":["app-misc/*"],"maintainers":[]`,
		`"packages":["../tool"],"maintainers":[]`,
		`"packages":["app-misc/tool"],"maintainers":null`,
		`"packages":["app-misc/tool"]`,
		`"Packages":["app-misc/tool"],"packages":["app-misc/tool-bin"],"maintainers":[]`,
	} {
		t.Run(entry, func(t *testing.T) {
			d := `{"fallbacks":[{"repository":"owner/tool",` + entry + `}]}`
			if _, err := parseGentooMetadataPolicy(map[string][]byte{"gentoo-metadata.json": []byte(d)}); err == nil {
				t.Fatal("accepted malformed or ambiguous receiver scope")
			}
		})
	}
	for _, second := range []string{
		`"package":"app-misc/tool"`,
		`"packages":["app-misc/tool-bin","app-misc/other"]`,
	} {
		d := `{"fallbacks":[{"repository":"owner/tool","packages":["app-misc/tool","app-misc/tool-bin"],"maintainers":[]},{"repository":"OWNER/tool",` + second + `,"maintainers":[]}]}`
		if _, err := parseGentooMetadataPolicy(map[string][]byte{"gentoo-metadata.json": []byte(d)}); err == nil {
			t.Fatal("accepted overlapping fallback scopes")
		}
	}
	// The invalid inline list must not disappear by comparing with an
	// otherwise valid repository-wide declaration.
	if _, err := parseGentooMetadataPolicy(map[string][]byte{
		"config.json":          []byte(`{"gentoo-metadata":{"fallbacks":[{"repository":"owner/tool","packages":[""],"maintainers":[]}]}}`),
		"gentoo-metadata.json": []byte(`{"fallbacks":[{"repository":"owner/tool","maintainers":[]}]}`),
	}); err == nil {
		t.Fatal("invalid inline scope hidden by alternate declaration")
	}
}

func TestGentooReceiverIndependentRepositoryFallbackXML(t *testing.T) {
	fixture, err := load(os.DirFS("."), "testdata/gentoo-producer-metadata.txtar")
	if err != nil {
		t.Fatal(err)
	}
	policy, err := parseGentooMetadataPolicy(map[string][]byte{"gentoo-metadata.json": fixture["receiver/multi-repository.json"]})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		repo, pkg, want, unwanted string
	}{
		{"example/tool", "app-misc/tool", "tool@example.invalid", "general@example.invalid"},
		{"example/tool", "app-misc/tool-bin", "tool@example.invalid", "general@example.invalid"},
		{"example/tool", "app-misc/tool-other", "general@example.invalid", "tool@example.invalid"},
		{"example/tool", "app-misc/tool-experimental", "<!-- maintainer-needed -->", "general@example.invalid"},
		{"other/app", "app-misc/tool", "app-team@example.invalid", "tool@example.invalid"},
		{"other/app", "app-misc/app", "app-team@example.invalid", "general@example.invalid"},
		{"unknown/app", "app-misc/tool", "<!-- maintainer-needed -->", "tool@example.invalid"},
	} {
		t.Run(tc.repo+"/"+tc.pkg, func(t *testing.T) {
			root, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			if changed, err := stageGentooMetadata(fstest.MapFS{}, root, tc.pkg, tc.repo, policy, nil); err != nil || !changed {
				t.Fatalf("stage metadata: changed=%v err=%v", changed, err)
			}
			got := mustReadReceiverFile(t, root.FS(), tc.pkg+"/metadata.xml")
			if !strings.Contains(string(got), tc.want) || strings.Contains(string(got), tc.unwanted) || !strings.Contains(string(got), ">"+tc.repo+"</remote-id>") {
				t.Fatalf("wrong scoped metadata: %s", got)
			}
		})
	}
}
