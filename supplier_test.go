// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"io"
	"io/fs"
	"testing"
)

type testSupplier struct{}

func (testSupplier) Release(context.Context, string, string) (ReleaseInfo, error) {
	return ReleaseInfo{}, nil
}
func (testSupplier) Download(context.Context, string, string, string, io.Writer) error {
	return nil
}

type testFileSupplier struct {
	testSupplier
}

func (testFileSupplier) ReadFile(_ context.Context, _, ref, filename string) ([]byte, error) {
	if ref == "v1.0.0" && filename == "LICENSE.md" {
		return []byte("SPDX-License-Identifier: Apache-2.0\n"), nil
	}
	return nil, fs.ErrNotExist
}

type testLicenseSupplier struct {
	testFileSupplier
}

func (testLicenseSupplier) License(context.Context, string, string) (string, error) {
	return "MIT", nil
}

func TestSupplierLicense(t *testing.T) {
	for _, tc := range []struct {
		supplier Supplier
		want     string
	}{
		{testSupplier{}, ""},
		{testFileSupplier{}, "Apache-2.0"},
		{testLicenseSupplier{}, "MIT"},
	} {
		got, err := resolveLicense(context.Background(), tc.supplier, "owner/project", "v1.0.0")
		if err != nil || got != tc.want {
			t.Fatalf("got %q, %v; want %q", got, err, tc.want)
		}
	}
	if detectLicense([]byte("GNU GENERAL PUBLIC LICENSE Version 2")) != "" {
		t.Fatal("guessed a license grant")
	}
}
