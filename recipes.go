// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

// These deliberately small starters require user review and platform-specific overrides.
type Recipe struct { Filename, Asset, Body string }

var recipes = map[string]Recipe{
 "homebrew": {"NAME.rb","NAME.rb",`class {{ rubyClass .Target.ID }} < Formula
  desc {{ json .Description }}
  homepage {{ json .Homepage }}
  url {{ json .Asset.URL }}
  sha256 {{ json .Asset.SHA256 }}
  version {{ json .Version }}
  def install
    bin.install "{{ .Name }}"
  end
end
`},
 "cask": {"NAME.rb","NAME-cask.rb",`cask {{ json .Target.ID }} do
  version {{ json .Version }}
  sha256 {{ json .Asset.SHA256 }}
  url {{ json .Asset.URL }}
  name {{ json .Name }}
  desc {{ json .Description }}
  homepage {{ json .Homepage }}
  app "{{ .Name }}.app"
end
`},
 "scoop": {"NAME.json","NAME.json",`{
 "version": {{ json .Version }},
 "description": {{ json .Description }},
 "homepage": {{ json .Homepage }},
 "license": {{ json .License }},
 "url": {{ json .Asset.URL }},
 "hash": {{ json .Asset.SHA256 }},
 "bin": "{{ .Name }}.exe"
}
`},
 "arch": {"PKGBUILD","NAME-PKGBUILD",`# Starter: adjust architecture, archive layout and dependencies.
pkgname={{ .Target.ID }}
pkgver={{ .Version }}
pkgrel=1
pkgdesc={{ json .Description }}
arch=('x86_64')
url={{ json .Homepage }}
license=({{ json .License }})
source=({{ json .Asset.URL }})
sha256sums=('{{ .Asset.SHA256 }}')
package() {
  install -Dm755 "$srcdir/{{ .Name }}" "$pkgdir/usr/bin/{{ .Name }}"
}
`},
 "nix": {"default.nix","NAME.nix",`{ stdenvNoCC, fetchurl }:
stdenvNoCC.mkDerivation {
  pname = {{ json .Name }};
  version = {{ json .Version }};
  src = fetchurl {
    url = {{ json .Asset.URL }};
    sha256 = {{ json .Asset.SHA256 }};
  };
  installPhase = ''
    mkdir -p "$out/bin"
    install -m755 {{ .Name }} "$out/bin/{{ .Name }}"
  '';
}
`},
 "winget": {"NAME.yaml","NAME-winget.yaml",`# Starter singleton: verify installer type, architecture and required schema fields.
PackageIdentifier: {{ .Target.ID }}
PackageVersion: {{ json .Version }}
PackageLocale: en-US
Publisher: {{ json .Target.ID }}
PackageName: {{ json .Name }}
License: {{ json .License }}
ShortDescription: {{ json .Description }}
Installers:
  - Architecture: x64
    InstallerType: portable
    InstallerUrl: {{ json .Asset.URL }}
    InstallerSha256: {{ .Asset.SHA256 }}
ManifestType: singleton
ManifestVersion: 1.6.0
`},
}
