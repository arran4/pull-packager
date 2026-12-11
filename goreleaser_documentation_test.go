// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestGoReleaserDocumentationIntent(t *testing.T) {
	var h goReleaserHints
	err := yaml.Unmarshal([]byte(`
project_name: mostcomm
archives:
  - files:
      - mostcomm.1
      - README.md
      - archive-only.1
      - src: doc/guide.txt
        dst: manual
        strip_parent: true
      - src: docs/*
        dst: doc
nfpms:
  - contents:
      - src: mostcomm.1
        dst: /usr/share/man/man1/mostcomm.1
      - src: README.md
        dst: /usr/share/doc/mostcomm/README.md
      - src: doc/guide.txt
        dst: /usr/share/doc/mostcomm/guide.txt
      - src: missing.1
        dst: /usr/share/man/man1/missing.1
      - src: docs/*
        dst: /usr/share/doc/mostcomm/
      - src: archive-only.1
        dst: /usr/share/man/man1/renamed.1
      - src: archive-only.1
        dst: /usr/share/man/man1/archive-only.1
        packager: deb
`), &h)
	if err != nil {
		t.Fatal(err)
	}
	var cfg Target
	applyGoReleaserDocumentation(h, "mostcomm", &cfg)
	if !reflect.DeepEqual(cfg.Doman, []string{"mostcomm.1"}) ||
		!reflect.DeepEqual(cfg.Dodoc, []string{"README.md", "manual/guide.txt"}) {
		t.Fatalf("%+v", cfg)
	}
	cfg = Target{Doman: []string{}, Dodoc: []string{"explicit.txt"}}
	applyGoReleaserDocumentation(h, "mostcomm", &cfg)
	if cfg.Doman == nil || len(cfg.Doman) != 0 || !reflect.DeepEqual(cfg.Dodoc, []string{"explicit.txt"}) {
		t.Fatalf("override changed: %+v", cfg)
	}
}
