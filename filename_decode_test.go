// SPDX-License-Identifier: AGPL-3.0-only
// Imported with the copyright owner's permission from arrans_overlay_workflow_builder.
package pullpackager

import (
	"reflect"
	"testing"
)

func TestDecodeFilename(t *testing.T) {
	tests := []struct {
		name           string
		groupedWordMap map[string][]*GroupedFilenamePartMeaning
		filename       string
		want           []*FilenamePartMeaning
	}{
		{
			name:           "jan-linux-x86_64-0.5.1.AppImage",
			groupedWordMap: GroupAndSort(GenerateWordMeanings("jan", []string{"0.5.1"}, []string{"v0.5.1"})),
			filename:       "jan-linux-x86_64-0.5.1.AppImage",
			want: []*FilenamePartMeaning{
				{ProjectName: true, CaseInsensitive: true, Captured: "jan"},
				{Separator: true, Captured: "-"},
				{OS: "linux", Captured: "linux", CaseInsensitive: true},
				{Separator: true, Captured: "-"},
				{Keyword: "~amd64", Captured: "x86_64"},
				{Separator: true, Captured: "-"},
				{Version: true, Captured: "0.5.1"},
				{Separator: true, Captured: "."},
				{AppImage: true, SuffixOnly: true, OS: "linux", Captured: "AppImage"},
			},
		},
		{
			name:           "appimaged-838-aarch64.AppImage",
			groupedWordMap: GroupAndSort(GenerateWordMeanings("go-appimage", []string{"0"}, []string{"v0"})),
			filename:       "appimaged-838-aarch64.AppImage",
			want: []*FilenamePartMeaning{
				{Unmatched: true, Captured: "appimaged-838"},
				{Separator: true, Captured: "-"},
				{Keyword: "~arm64", Captured: "aarch64"},
				{Separator: true, Captured: "."},
				{AppImage: true, SuffixOnly: true, OS: "linux", Captured: "AppImage"},
			},
		},
		{
			name:           "appimaged-838-aarch64.AppImage.zsync",
			groupedWordMap: GroupAndSort(GenerateWordMeanings("go-appimage", []string{"0"}, []string{"v0"})),
			filename:       "appimaged-838-aarch64.AppImage.zsync",
			want: []*FilenamePartMeaning{
				{Unmatched: true, Captured: "appimaged-838"},
				{Separator: true, Captured: "-"},
				{Keyword: "~arm64", Captured: "aarch64"},
				{Separator: true, Captured: "."},
				{AppImage: true, SuffixOnly: true, OS: "linux", Captured: "AppImage"},
				{Separator: true, Captured: "."},
				{Unmatched: true, Captured: "zsync", SuffixOnly: true},
			},
		},
		{
			name:           "LocalSend-1.14.0-linux-x86-64.AppImage",
			groupedWordMap: GroupAndSort(GenerateWordMeanings("localsend", []string{"1.14.0"}, []string{"v1.14.0"})),
			filename:       "LocalSend-1.14.0-linux-x86-64.AppImage",
			want: []*FilenamePartMeaning{
				{ProjectName: true, CaseInsensitive: true, Captured: "LocalSend"},
				{Separator: true, Captured: "-"},
				//{ProgramName: "LocalSend"},
				{Version: true, Captured: "1.14.0"},
				{Separator: true, Captured: "-"},
				{OS: "linux", Captured: "linux", CaseInsensitive: true},
				{Separator: true, Captured: "-"},
				{Keyword: "~amd64", Captured: "x86-64"},
				{Separator: true, Captured: "."},
				{AppImage: true, SuffixOnly: true, OS: "linux", Captured: "AppImage"},
			},
		},
		{
			name:           "StabilityMatrix-linux-x64.zip",
			groupedWordMap: GroupAndSort(GenerateWordMeanings("StabilityMatrix", []string{"2.11.4"}, []string{"v2.11.4"})),
			filename:       "StabilityMatrix-linux-x64.zip",
			want: []*FilenamePartMeaning{
				{ProjectName: true, CaseInsensitive: true, Captured: "StabilityMatrix"},
				{Separator: true, Captured: "-"},
				//{ProgramName: "LocalSend"},
				{OS: "linux", Captured: "linux", CaseInsensitive: true},
				{Separator: true, Captured: "-"},
				{Keyword: "~amd64", Captured: "x64"},
				{Separator: true, Captured: "."},
				{Container: "zip", SuffixOnly: true, Captured: "zip"},
			},
		},
		{
			name:           "goreleaser.1.gz",
			groupedWordMap: GroupAndSort(GenerateWordMeanings("goreleaser", []string{"2.11.4"}, []string{"v2.11.4"})),
			filename:       "goreleaser.1.gz",
			want: []*FilenamePartMeaning{
				{ProjectName: true, CaseInsensitive: true, Captured: "goreleaser"},
				{Separator: true, Captured: "."},
				{ManualPage: 1, SuffixOnly: true, Captured: "1"},
				{Separator: true, Captured: "."},
				{Container: "gz", SuffixOnly: true, Captured: "gz"},
			},
		},
		{
			name:           "example.AppImage.tgz",
			groupedWordMap: GroupAndSort(GenerateWordMeanings("example", []string{"1.0.0"}, []string{"v1.0.0"})),
			filename:       "example.AppImage.tgz",
			want: []*FilenamePartMeaning{
				{ProjectName: true, CaseInsensitive: true, Captured: "example"},
				{Separator: true, Captured: "."},
				{AppImage: true, SuffixOnly: true, OS: "linux", Captured: "AppImage"},
				{Separator: true, Captured: "."},
				{Container: "tgz", SuffixOnly: true, Captured: "tgz"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DecodeFilename(tt.groupedWordMap, tt.filename)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("DecodeFilename() = %#v; want %#v", got, tt.want)
			}
		})
	}
}

func TestPlatformProjectPrefixes(t *testing.T) {
	for _, name := range []string{
		"txtar_0.0.9_linux_amd64.tar.gz",
		"md2png_0.5.22_Linux_x86_64.tar.gz",
		"shineyshot_1.0.9_Linux_x86_64.tar.gz",
	} {
		a := platform(Asset{Name: name})
		if a.OS != "linux" || a.Arch != "intel" {
			t.Errorf("%s: got %+v", name, a)
		}
	}
	for _, name := range []string{
		"txtar_0.0.9_linux_arm64.tar.gz",
		"md2png_0.5.22_Linux_arm64.tar.gz",
		"shineyshot_1.0.9_Linux_arm64.tar.gz",
	} {
		a := platform(Asset{Name: name})
		if a.OS != "linux" || a.Arch != "arm" {
			t.Errorf("%s: got %+v", name, a)
		}
	}
	for _, name := range []string{
		"md2png_0.5.22_Linux_armv6.tar.gz",
		"shineyshot_1.0.9_Linux_armv7.tar.gz",
		"md2png_0.5.22_Linux_i386.tar.gz",
	} {
		if a := platform(Asset{Name: name}); a.Arch != "" {
			t.Errorf("%s: unsupported architecture misclassified: %+v", name, a)
		}
	}
}
