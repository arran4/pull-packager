// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGentooRetentionHeaderRoundTrip(t *testing.T) {
	for _, policy := range []gentooRetentionPolicy{
		{}, {1, gentooKeepLatest}, {3, gentooKeepPrereleases},
	} {
		line, err := gentooRetentionLine(policy)
		if err != nil {
			t.Fatal(err)
		}
		recipe := gentooProvenanceLine("owner/repo", "app-misc/foo") + line + "EAPI=8\n"
		got, err := gentooRecipeRetention([]byte(recipe))
		if err != nil || got != policy {
			t.Fatalf("got %+v, %v; want %+v", got, err, policy)
		}
	}
}

func TestGentooRetentionRejectsInvalidHeader(t *testing.T) {
	line, err := gentooRetentionLine(gentooRetentionPolicy{1, gentooKeepLatest})
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		line + line,
		"EAPI=8\n" + line,
		strings.Replace(line, "v1", "v2", 1),
		strings.Replace(line, "1 keep", "-1 keep", 1),
		strings.Replace(line, "1 keep", "0 keep", 1),
		strings.Replace(line, "1 keep", "01 keep", 1),
		strings.Replace(line, "keep_latest", "unknown", 1),
		strings.TrimSpace(line) + " extra\n",
	} {
		if _, err := gentooRecipeRetention([]byte(body)); err == nil {
			t.Errorf("accepted invalid header %q", body)
		}
	}
}

func TestGentooRetentionProducerConfigFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		config string
		fail   bool
	}{
		{`{}`, false},
		{`{"keep-versions":0,"version-retention-strategy":"keep_latest"}`, false},
		{`{"keep-versions":1,"version-retention-strategy":"keep_latest"}`, true},
		{`{"keep-versions":-1,"version-retention-strategy":"keep_latest"}`, true},
		{`{"keep-versions":0,"version-retention-strategy":"typo"}`, true},
	} {
		var target Target
		if err := json.Unmarshal([]byte(tc.config), &target); err != nil {
			t.Fatal(err)
		}
		if err := validateGentooProducerRetention(target); (err != nil) != tc.fail {
			t.Fatalf("%s: %v", tc.config, err)
		}
	}
}
