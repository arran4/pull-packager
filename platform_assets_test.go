// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import "testing"

func TestPlatformAssetSelectors(t *testing.T) {
	for _, version := range []string{"0.1.51", "0.1.52"} {
		name := "flutter_google_datastore-" + version + "-windows-setup.exe"
		names, assets, err := selectPlatformAssets([]Asset{{Name: name}, {Name: "flutter_google_datastore-" + version + "-windows.zip"}}, map[string]string{"windows/x86_64": "*-windows-setup.exe"}, "winget")
		if err != nil || len(names) != 1 || names[0] != name || assets[name].Arch != "intel" || assets[name].OS != "windows" {
			t.Fatalf("unexpected selection: %v %v %v", names, assets, err)
		}
	}
	for _, tc := range []struct {
		target, key, pattern string
		assets               []Asset
	}{
		{"scoop", "windows/x86_64", "*.zip", []Asset{{Name: "one-windows.zip"}, {Name: "two-windows.zip"}}},
		{"scoop", "windows/x86_64", "*.zip", []Asset{{Name: "app-linux.zip"}}},
		{"scoop", "windows/x86_64", "*.zip", []Asset{{Name: "app-windows-arm64.zip"}}},
		{"arch", "linux/x86_64", "*.tar.gz", []Asset{{Name: "app-linux-riscv64gc.tar.gz"}}},
		{"nix", "linux/x86_64", "*.tar.gz", nil},
		{"cask", "macos/universal", "*.dmg", []Asset{{Name: "app.dmg"}}},
		{"winget", "linux/x86_64", "*.zip", []Asset{{Name: "app-linux.zip"}}},
	} {
		if _, _, err := selectPlatformAssets(tc.assets, map[string]string{tc.key: tc.pattern}, tc.target); err == nil {
			t.Errorf("accepted invalid selector %+v", tc)
		}
	}
	if _, _, err := selectPlatformAssets([]Asset{{Name: "mlocate_explorer.dmg"}}, map[string]string{"macos/x86_64": "*.dmg", "macos/aarch64": "*.dmg"}, "cask"); err == nil {
		t.Fatal("accepted one asset for two platforms")
	}
}
