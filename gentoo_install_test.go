// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestGentooAdditionalInstallItems(t *testing.T) {
	rel := ReleaseInfo{Tag: "v1.2.3", Assets: []Asset{{Name: "app_1.2.3_linux_amd64.tar.gz", URL: "https://example.invalid/app.tar.gz"}}}
	supplier := fixtureGentooSupplier(t, rel, "app", "wrapped")
	recipe := func(raw string) ([]byte, error) {
		var cfg Target
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return nil, err
		}
		_, data, err := gentooRecipe(context.Background(), supplier, "owner/app", supplier.rel, Config{Name: "app", License: "MIT"}, cfg, nil, map[string]string{}, "")
		return data, err
	}
	got, err := recipe(`{"type":"binary","category":"app-misc","archive-wrapper":"wrapped","dodir":["/var/lib/app"],"dosym":[{"src":"/usr/bin/app","dst":"/usr/bin/app-alias"}],"doins":[{"src":"README.md","dst":"/etc/app/readme","use":["extras"]}],"systemd":[{"src":"app.1","dst":"/usr/lib/systemd/system/app.service"}],"doexe":[{"src":"unselected","dst":"/usr/libexec/app-helper"}],"doconfd":[{"src":"README.md","dst":"/etc/conf.d/app"}],"doenvd":[{"src":"README.md","dst":"/etc/env.d/50app"}],"doheader":[{"src":"README.md","dst":"/usr/include/app.h"}],"doinitd":[{"src":"README.md","dst":"/etc/init.d/app"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`dodir "/var/lib/app"`, `dosym "/usr/bin/app" "/usr/bin/app-alias"`, `use extras`, `/etc/app`, `newins "wrapped/README.md" "readme"`, `newins "wrapped/app.1" "app.service"`, `newexe "wrapped/unselected" "app-helper"`, `newconfd "wrapped/README.md" "app"`, `newenvd "wrapped/README.md" "50app"`, `newheader "wrapped/README.md" "app.h"`, `newinitd "wrapped/README.md" "app"`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, bad := range []string{`"doins":[{"src":"missing","dst":"/etc/app/config"}]`, `"doins":[{"src":"../etc/passwd","dst":"/etc/app/config"}]`, `"dodir":["/var/../etc"]`, `"dosym":[{"src":"/usr/bin/app","dst":"../alias"}]`, `"doconfd":[{"src":"README.md","dst":"/usr/lib/example"}]`} {
		if _, err := recipe(`{"type":"binary","category":"app-misc","archive-wrapper":"wrapped",` + bad + `}`); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
