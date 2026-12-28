// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"testing"
	"testing/fstest"
)

func TestGentooRetirementEvidence(t *testing.T) {
	const producer, pkg = "owner/repo", "app-misc/foo"
	const oldName, incomingName = "foo-1.0-r1.ebuild", "foo-2.0.ebuild"
	const cachePath = "metadata/md5-cache/app-misc/foo-1.0-r1"
	old := []byte(gentooProvenanceLine(producer, pkg) + "EAPI=8\n")
	incoming := []byte(gentooProvenanceLine(producer, pkg) + gentooRetentionPrefix + " v1 1 keep_latest\nEAPI=8\n")
	cache := []byte("IUSE=\n")
	for _, tc := range []struct {
		name   string
		change func(fstest.MapFS, fstest.MapFS, *gentooRetirementEvidence)
		fail   bool
	}{
		{"valid exact evidence", nil, false},
		{"no cache", func(base, _ fstest.MapFS, e *gentooRetirementEvidence) {
			delete(base, cachePath)
			e.CacheSHA256 = ""
		}, false},
		{"manual ebuild", func(base, _ fstest.MapFS, e *gentooRetirementEvidence) {
			body := []byte("EAPI=8\n")
			base[pkg+"/"+oldName] = &fstest.MapFile{Data: body}
			e.RetiredSHA256 = digest(body)
		}, true},
		{"disabled policy", func(_, candidate fstest.MapFS, e *gentooRetirementEvidence) {
			body := []byte(gentooProvenanceLine(producer, pkg) + "EAPI=8\n")
			candidate[pkg+"/"+incomingName] = &fstest.MapFile{Data: body}
			e.IncomingSHA256 = digest(body)
		}, true},
		{"candidate still contains retired recipe", func(_, candidate fstest.MapFS, _ *gentooRetirementEvidence) {
			candidate[pkg+"/"+oldName] = &fstest.MapFile{Data: old}
		}, true},
		{"wrong producer", func(_, _ fstest.MapFS, e *gentooRetirementEvidence) {
			e.Producer = "other/repo"
		}, true},
		{"incoming checksum mismatch", func(_, _ fstest.MapFS, e *gentooRetirementEvidence) {
			e.IncomingSHA256 = ""
		}, true},
		{"retired checksum mismatch", func(_, _ fstest.MapFS, e *gentooRetirementEvidence) {
			e.RetiredSHA256 = ""
		}, true},
		{"cache checksum mismatch", func(_, _ fstest.MapFS, e *gentooRetirementEvidence) {
			e.CacheSHA256 = ""
		}, true},
		{"undeclared absent cache", func(base, _ fstest.MapFS, _ *gentooRetirementEvidence) {
			delete(base, cachePath)
		}, true},
		{"cross package", func(_, _ fstest.MapFS, e *gentooRetirementEvidence) {
			e.Retired = "bar-1.0.ebuild"
		}, true},
		{"incoming cannot delete itself", func(_, _ fstest.MapFS, e *gentooRetirementEvidence) {
			e.Incoming = e.Retired
		}, true},
		{"live recipe", func(_, _ fstest.MapFS, e *gentooRetirementEvidence) {
			e.Retired = "foo-9999.ebuild"
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := fstest.MapFS{
				pkg + "/" + oldName: {Data: old},
				cachePath:           {Data: cache},
			}
			candidate := fstest.MapFS{pkg + "/" + incomingName: {Data: incoming}}
			evidence := gentooRetirementEvidence{
				Producer:       producer,
				Package:        pkg,
				Incoming:       incomingName,
				IncomingSHA256: digest(incoming),
				Retired:        oldName,
				RetiredSHA256:  digest(old),
				CacheSHA256:    digest(cache),
			}
			if tc.change != nil {
				tc.change(base, candidate, &evidence)
			}
			if err := verifyGentooRetirementEvidence(base, candidate, evidence); (err != nil) != tc.fail {
				t.Fatalf("verify evidence: %v, expected failure=%v", err, tc.fail)
			}
		})
	}
}
