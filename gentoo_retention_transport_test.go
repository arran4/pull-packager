// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

func TestGentooRetirementPlanIndependentVerification(t *testing.T) {
	const producer, pkg = "owner/repo", "app-misc/foo"
	const oldName, newName, manualName = "foo-1.0.ebuild", "foo-2.0.ebuild", "foo-0.9.ebuild"
	const cachePath = "metadata/md5-cache/app-misc/foo-1.0"
	baseSHA := strings.Repeat("a", 40)
	recipe := []byte("EAPI=8\nSLOT=0\nKEYWORDS=\"~amd64\"\nLICENSE=MIT\nSRC_URI=\"https://example.invalid/source.tar.gz\"\n")
	old := append([]byte(gentooProvenanceLine(producer, pkg)), recipe...)
	incoming := append([]byte(gentooProvenanceLine(producer, pkg)+gentooRetentionPrefix+" v1 1 keep_latest\n"), recipe...)
	manifest, cache := []byte("manifest"), []byte("cache")
	for _, tc := range []struct {
		name   string
		change func(fstest.MapFS, fstest.MapFS, *gentooRetirementPlan)
		fail   bool
	}{
		{"valid", nil, false},
		{"wrong base", func(_, _ fstest.MapFS, p *gentooRetirementPlan) { p.Base = strings.Repeat("b", 40) }, true},
		{"duplicate retirement", func(_, _ fstest.MapFS, p *gentooRetirementPlan) {
			p.Retirements = append(p.Retirements, p.Retirements[0])
		}, true},
		{"manual recipe deleted", func(_, candidate fstest.MapFS, _ *gentooRetirementPlan) { delete(candidate, pkg+"/"+manualName) }, true},
		{"manual recipe altered", func(_, candidate fstest.MapFS, _ *gentooRetirementPlan) {
			candidate[pkg+"/"+manualName] = &fstest.MapFile{Data: []byte("changed")}
		}, true},
		{"unexpected file", func(_, candidate fstest.MapFS, _ *gentooRetirementPlan) {
			candidate[pkg+"/files/added"] = &fstest.MapFile{Data: []byte("added")}
		}, true},
		{"missing declared delete", func(_, candidate fstest.MapFS, _ *gentooRetirementPlan) {
			candidate[pkg+"/"+oldName] = &fstest.MapFile{Data: old, Mode: 0644}
		}, true},
		{"manifest altered", func(_, candidate fstest.MapFS, _ *gentooRetirementPlan) {
			candidate[pkg+"/Manifest"] = &fstest.MapFile{Data: []byte("changed")}
		}, true},
		{"cache drift", func(base, _ fstest.MapFS, _ *gentooRetirementPlan) {
			base[cachePath] = &fstest.MapFile{Data: []byte("changed")}
		}, true},
		{"retired cache still staged", func(_, candidate fstest.MapFS, _ *gentooRetirementPlan) {
			candidate[cachePath] = &fstest.MapFile{Data: cache}
		}, true},
		{"missing required incoming cache", func(base, _ fstest.MapFS, _ *gentooRetirementPlan) {
			base["metadata/layout.conf"] = &fstest.MapFile{Data: []byte("cache-formats = md5-dict\n")}
		}, true},
		{"existing metadata preserved", func(base, candidate fstest.MapFS, _ *gentooRetirementPlan) {
			xml := []byte("<pkgmetadata><!-- human --></pkgmetadata>")
			base[pkg+"/metadata.xml"] = &fstest.MapFile{Data: xml, Mode: 0644}
			candidate[pkg+"/metadata.xml"] = &fstest.MapFile{Data: xml, Mode: 0644}
		}, false},
		{"unauthorized metadata replacement", func(base, candidate fstest.MapFS, _ *gentooRetirementPlan) {
			base[pkg+"/metadata.xml"] = &fstest.MapFile{Data: []byte("<pkgmetadata><!-- human --></pkgmetadata>"), Mode: 0644}
			candidate[pkg+"/metadata.xml"] = &fstest.MapFile{Data: []byte("<pkgmetadata><maintainer type=\"person\"><email>producer@example.invalid</email></maintainer></pkgmetadata>"), Mode: 0644}
		}, true},
		{"approved metadata replacement", func(base, candidate fstest.MapFS, _ *gentooRetirementPlan) {
			before := []byte("<pkgmetadata><!-- previous --></pkgmetadata>")
			after := []byte("<pkgmetadata><upstream><remote-id type=\"github\">owner/repo</remote-id></upstream></pkgmetadata>")
			base[pkg+"/metadata.xml"] = &fstest.MapFile{Data: before, Mode: 0644}
			base["metadata/pull-packager/"+pkg+"/before.xml"] = &fstest.MapFile{Data: before, Mode: 0644}
			base["metadata/pull-packager/"+pkg+"/after.xml"] = &fstest.MapFile{Data: after, Mode: 0644}
			candidate[pkg+"/metadata.xml"] = &fstest.MapFile{Data: after, Mode: 0644}
		}, false},

		{"substituted incoming", func(_, candidate fstest.MapFS, p *gentooRetirementPlan) {
			b := append([]byte{}, incoming...)
			b = append(b, []byte("# changed\n")...)
			candidate[pkg+"/"+newName] = &fstest.MapFile{Data: b, Mode: 0644}
			p.Retirements[0].IncomingSHA256 = digest(b)
		}, true},
		{"retirement would remove still-needed version", func(base, _ fstest.MapFS, p *gentooRetirementPlan) {
			b := []byte(strings.Replace(string(old), "SLOT=0", "SLOT=1", 1))
			base[pkg+"/"+oldName] = &fstest.MapFile{Data: b, Mode: 0644}
			p.Retirements[0].RetiredSHA256 = digest(b)
		}, true},
		{"incoming overwrites base", func(base, _ fstest.MapFS, _ *gentooRetirementPlan) {
			base[pkg+"/"+newName] = &fstest.MapFile{Data: recipe, Mode: 0644}
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := fstest.MapFS{"metadata/layout.conf": {Data: []byte("thin-manifests = true\ncache-formats =\n")}, pkg + "/" + oldName: {Data: old, Mode: 0644}, pkg + "/" + manualName: {Data: recipe, Mode: 0644}, cachePath: {Data: cache, Mode: 0644}}
			candidate := fstest.MapFS{pkg + "/" + newName: {Data: incoming}, pkg + "/" + manualName: {Data: recipe, Mode: 0644}, pkg + "/Manifest": {Data: manifest}}
			plan := gentooRetirementPlan{Version: 1, Base: baseSHA, Producer: producer, Package: pkg, Incoming: newName, ManifestSHA256: digest(manifest), Retirements: []gentooRetirementEvidence{{Producer: producer, Package: pkg, Incoming: newName, IncomingSHA256: digest(incoming), Retired: oldName, RetiredSHA256: digest(old), CacheSHA256: digest(cache)}}}
			if tc.change != nil {
				tc.change(base, candidate, &plan)
			}
			encoded, err := json.Marshal(plan)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := decodeGentooRetirementPlan(encoded)
			if err != nil {
				t.Fatal(err)
			}
			scratch, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer scratch.Close()
			err = verifyGentooRetirementPlan(base, candidate, scratch, baseSHA, producer, pkg, newName, digest(incoming), decoded)
			if (err != nil) != tc.fail {
				t.Fatalf("verify: %v, want failure %v", err, tc.fail)
			}
			if _, err := base.Stat(pkg + "/" + oldName); err != nil {
				t.Fatal("base changed:", err)
			}
		})
	}
}

func TestGentooRetirementPlanRejectsMalformedTransport(t *testing.T) {
	for _, data := range []string{
		"{}",
		"{\"version\":2,\"base\":\"" + strings.Repeat("a", 40) + "\",\"retirements\":[{}]}",
		"{\"version\":1,\"base\":\"" + strings.Repeat("a", 40) + "\",\"retirements\":[{}],\"remove\":[\"arbitrary\"]}",
		"{\"version\":1,\"base\":\"" + strings.Repeat("a", 40) + "\",\"retirements\":[{}]} {}",
	} {
		if _, err := decodeGentooRetirementPlan([]byte(data)); err == nil {
			t.Fatalf("accepted %s", data)
		}
	}
}
