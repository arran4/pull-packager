// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"slices"
	"testing"
)

func TestSelectGentooARMVariant(t *testing.T) {
	v6 := "mostcomm_1.2.10_linux_armv6.tar.gz"
	v7 := "mostcomm_1.2.10_linux_armv7.tar.gz"
	a64 := "mostcomm_1.2.10_linux_arm64.tar.gz"
	names := []string{v7, a64, v6}
	assets := []Asset{{Name: v7}, {Name: a64}, {Name: v6}}
	for _, tc := range []struct {
		preference string
		want       string
	}{
		{"", ""},
		{"armv7", v7},
		{"armv6", v6},
		{"armv5", ""},
		{"arm64", ""},
	} {
		got, err := selectGentooARMVariant(assets, names, "mostcomm", "v1.2.10", tc.preference)
		if tc.want == "" {
			if err == nil {
				t.Fatalf("%q unexpectedly accepted: %v", tc.preference, got)
			}
		} else if err != nil || len(got) != 2 || !slices.Contains(got, tc.want) || !slices.Contains(got, a64) {
			t.Fatalf("%q: %v, %v", tc.preference, got, err)
		}
	}
	got, err := selectGentooARMVariant(assets, names, "mostcomm", "v1.2.10", "ignore")
	if err != nil || !slices.Equal(got, []string{a64}) {
		t.Fatalf("ignore must preserve ARM64: %v, %v", got, err)
	}
	for _, tc := range []struct {
		name       string
		preference string
		want       []string
	}{
		{v6, "", []string{v6}},
		{v6, "ignore", nil},
		{a64, "ignore", []string{a64}},
	} {
		got, err := selectGentooARMVariant([]Asset{{Name: tc.name}}, []string{tc.name}, "mostcomm", "v1.2.10", tc.preference)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Fatalf("%s %q: %v, %v", tc.name, tc.preference, got, err)
		}
	}
	other := "mostcomm-cgi_1.2.10_linux_armv7.tar.gz"
	if _, err := selectGentooARMVariant([]Asset{{Name: v6}, {Name: other}}, []string{v6, other}, "mostcomm", "v1.2.10", ""); err == nil {
		t.Fatal("selected between different builds")
	}
}
