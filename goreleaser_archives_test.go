// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import "testing"

func TestGoReleaserArchiveSelection(t *testing.T) {
	h := goReleaserHints{
		Project: "abcjustinrss",
		Builds: []goReleaserBuild{
			{ID: "abcjustinrss", Binary: "abcjustinrss"},
			{ID: "abcjustinrss-cgi", Binary: "abcjustinrss-cgi"},
		},
		Archives: []goReleaserArchive{
			{ID: "default", Builds: []string{"abcjustinrss"}},
			{ID: "cgi", Builds: []string{"abcjustinrss-cgi"}, NameTemplate: "{{ .ProjectName }}-cgi_{{ .Version }}_{{ .Os }}_{{ .Arch }}"},
		},
	}
	assets := []Asset{
		{Name: "abcjustinrss_0.0.17_linux_amd64.tar.gz"},
		{Name: "abcjustinrss-cgi_0.0.17_linux_amd64.tar.gz"},
	}
	for _, tc := range []struct {
		id     string
		binary string
		asset  int
	}{
		{"", "abcjustinrss", 0},
		{"cgi", "abcjustinrss-cgi", 1},
	} {
		cfg := Target{ArchiveID: tc.id}
		got, selected, err := selectGoReleaserArchive(h, "abc-justin-rss", cfg, assets)
		if err != nil || len(selected) != 1 || selected[0] != assets[tc.asset] {
			t.Fatalf("%s: %+v %v", tc.id, selected, err)
		}
		if err := resolveBinaries(got, h.Project, &cfg); err != nil || cfg.Binary != tc.binary {
			t.Fatalf("%s: %+v %v", tc.id, cfg, err)
		}
	}
	if _, _, err := selectGoReleaserArchive(h, h.Project, Target{Asset: assets[1].Name}, assets); err == nil {
		t.Fatal("accepted CGI asset as default archive")
	}
	if _, _, err := selectGoReleaserArchive(h, h.Project, Target{ArchiveID: "missing"}, assets); err == nil {
		t.Fatal("accepted unknown archive")
	}
	h.Archives[1].NameTemplate = "{{ .ProjectName }}_cgi_{{ .Version }}"
	if _, _, err := selectGoReleaserArchive(h, h.Project, Target{}, assets); err == nil {
		t.Fatal("accepted overlapping families")
	}
}
