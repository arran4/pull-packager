// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

type Recipe struct{ Filename, Asset string }

var recipes = map[string]Recipe{
	"homebrew":   {"NAME.rb", "NAME.rb"},
	"cask":       {"NAME.rb", "NAME-cask.rb"},
	"scoop":      {"NAME.json", "NAME.json"},
	"chocolatey": {"NAME.nuspec", "NAME-chocolatey.nuspec"},
	"arch":       {"PKGBUILD", "NAME-PKGBUILD"},
	"nix":        {"default.nix", "NAME.nix"},
	"winget":     {"NAME.yaml", "NAME-winget.yaml"},
}
