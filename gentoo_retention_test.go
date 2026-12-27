// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"slices"
	"testing"
)

func retentionItem(pvr string, incoming bool) gentooRetentionItem {
	return gentooRetentionItem{
		Name: "foo-bin-" + pvr + ".ebuild", PVR: pvr,
		Slot: "0", Keywords: "~amd64 ~arm64", Owned: true, Incoming: incoming,
	}
}

func TestGentooRetentionPolicy(t *testing.T) {
	for _, tc := range []struct {
		policy gentooRetentionPolicy
		valid  bool
	}{
		{gentooRetentionPolicy{}, true},
		{gentooRetentionPolicy{0, gentooKeepLatest}, true},
		{gentooRetentionPolicy{1, gentooKeepLatest}, true},
		{gentooRetentionPolicy{3, gentooKeepPrereleases}, true},
		{gentooRetentionPolicy{-1, gentooKeepLatest}, false},
		{gentooRetentionPolicy{1, ""}, false},
		{gentooRetentionPolicy{0, "typo"}, false},
	} {
		if err := tc.policy.validate(); (err == nil) != tc.valid {
			t.Errorf("%+v: %v, expected valid=%v", tc.policy, err, tc.valid)
		}
	}
}

func TestGentooRetentionGoReleaserParity(t *testing.T) {
	for _, tc := range []struct {
		name     string
		existing []string
		incoming string
		keep     int
		strategy string
		want     []string
	}{
		{"disabled", []string{"1.0", "2.0"}, "3.0", 0, gentooKeepLatest, nil},
		{"older backfill", []string{"2.0"}, "1.0", 1, gentooKeepLatest, nil},
		{"newer release", []string{"1.0"}, "2.0", 1, gentooKeepLatest, []string{"foo-bin-1.0.ebuild"}},
		{"combined latest N", []string{"1.0", "2.0", "3.0"}, "2.5", 2, gentooKeepLatest, []string{"foo-bin-1.0.ebuild", "foo-bin-2.0.ebuild"}},
		{"revision", []string{"1.0"}, "1.0-r1", 1, gentooKeepLatest, []string{"foo-bin-1.0.ebuild"}},
		{"rc to stable", []string{"2.0_rc1"}, "2.0", 1, gentooKeepPrereleases, []string{"foo-bin-2.0_rc1.ebuild"}},
		{"alpha to beta", []string{"2.0_alpha1"}, "2.0_beta1", 1, gentooKeepPrereleases, []string{"foo-bin-2.0_alpha1.ebuild"}},
		{"mixed alpha rc remains rc", []string{"2.0_alpha1_rc1"}, "2.0_beta1", 1, gentooKeepPrereleases, nil},
		{"mixed alpha patch remains stable", []string{"2.0_alpha1_p1"}, "2.1_rc1", 1, gentooKeepPrereleases, nil},
		{"mixed rc alpha superseded by newer beta", []string{"2.0_rc1_alpha2"}, "3.0_beta1", 1, gentooKeepPrereleases, []string{"foo-bin-2.0_rc1_alpha2.ebuild"}},
		{"future prerelease", []string{"3.0_rc1"}, "2.0", 1, gentooKeepPrereleases, nil},
		{"pre to newer pre", []string{"1.0_pre1"}, "2.0_pre1", 1, gentooKeepPrereleases, []string{"foo-bin-1.0_pre1.ebuild"}},
		{"pre backfill", []string{"2.0_pre1"}, "1.0_pre1", 1, gentooKeepPrereleases, nil},
		{"rc backfill", []string{"2.0_rc1"}, "1.0_rc1", 1, gentooKeepPrereleases, nil},
		{"beta backfill", []string{"2.0_beta1"}, "1.0_beta1", 1, gentooKeepPrereleases, nil},
		{"alpha backfill", []string{"2.0_alpha1"}, "1.0_alpha1", 1, gentooKeepPrereleases, nil},
		{"stable backfill", []string{"2.0"}, "1.0", 1, gentooKeepPrereleases, nil},
		{"alpha update", []string{"1.0_alpha1"}, "2.0_alpha1", 1, gentooKeepPrereleases, []string{"foo-bin-1.0_alpha1.ebuild"}},
		{"beta update", []string{"1.0_beta1"}, "2.0_beta1", 1, gentooKeepPrereleases, []string{"foo-bin-1.0_beta1.ebuild"}},
		{"rc update", []string{"1.0_rc1"}, "2.0_rc1", 1, gentooKeepPrereleases, []string{"foo-bin-1.0_rc1.ebuild"}},
		{"stable update", []string{"1.0"}, "2.0", 1, gentooKeepPrereleases, []string{"foo-bin-1.0.ebuild"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := []gentooRetentionItem{retentionItem(tc.incoming, true)}
			for _, version := range tc.existing {
				items = append(items, retentionItem(version, false))
			}
			got, err := planGentooRetention(gentooRetentionPolicy{tc.keep, tc.strategy}, items)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("deletes=%v error=%v want=%v", got, err, tc.want)
			}
		})
	}
}

func TestGentooRetentionPreservesUnownedLiveAndOtherCoverage(t *testing.T) {
	manual := retentionItem("0.1", false)
	manual.Owned = false
	live := retentionItem("9999", false)
	live.Live = true
	otherSlot := retentionItem("0.2", false)
	otherSlot.Slot = "1"
	stable := retentionItem("0.3", false)
	stable.Keywords = "amd64 arm64"
	unknown := retentionItem("0.4", false)
	unknown.Slot = ""
	old := retentionItem("1.0", false)
	old.Keywords = "~arm64 ~amd64"
	incoming := retentionItem("2.0", true)
	items := []gentooRetentionItem{manual, live, otherSlot, stable, unknown, old, incoming}
	got, err := planGentooRetention(gentooRetentionPolicy{1, gentooKeepLatest}, items)
	if err != nil || !slices.Equal(got, []string{old.Name}) {
		t.Fatalf("deletes=%v error=%v", got, err)
	}
	got, err = planGentooRetention(gentooRetentionPolicy{1, gentooKeepLatest}, slices.DeleteFunc(items, func(item gentooRetentionItem) bool { return item.Name == old.Name }))
	if err != nil || len(got) != 0 {
		t.Fatalf("replay deletes=%v error=%v", got, err)
	}
}
