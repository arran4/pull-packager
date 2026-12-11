// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestSourceRepositories(t *testing.T) {
	var warnings bytes.Buffer
	got, err := sourceRepositories(map[string][]byte{
		"sources.txt":        []byte("https://github.com/Owner/app.git\nowner/old\n"),
		"github-sources.txt": []byte("owner/app\nowner/new\n"),
	}, &warnings)
	if err != nil || !reflect.DeepEqual(got, []string{"Owner/app", "owner/old", "owner/new"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if !strings.Contains(warnings.String(), "duplicate source") || !strings.Contains(warnings.String(), "legacy GitHub shorthand") {
		t.Fatal(warnings.String())
	}
	if got, err := sourceRepositories(nil, &warnings); err != nil || len(got) != 0 {
		t.Fatalf("empty sources: %v %v", got, err)
	}
	if _, err := sourceRepositories(map[string][]byte{"sources.txt": []byte("https://gitlab.com/owner/app")}, &warnings); err == nil {
		t.Fatal("unsupported host silently accepted")
	}
}
