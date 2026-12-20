// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"crypto/md5"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/arran4/g2"
)

// gentooCacheEvaluator must return native Portage metadata for the exact
// installed ebuild in an isolated, read-only-credential staging environment.
// G2's current static evaluator does not supply authoritative phase metadata.
type gentooCacheEvaluator func(*os.Root, g2.CacheIdentity) ([]byte, error)

// stageGentooCache stages a verified exact-revision entry without changing
// unrelated cache files. The receiver must not call this until it can provide
// an isolated native evaluator and publish the resulting candidate safely.
func stageGentooCache(base fs.FS, snapshot, output *os.Root, pkg, filename string, layout *g2.LayoutConf, evaluate gentooCacheEvaluator) error {
	managed := false
	for _, format := range layout.GetValuesAsSlice("cache-formats") {
		if format == "md5-dict" {
			managed = true
		}
	}
	if !managed {
		return nil
	}
	rel := path.Join(pkg, filename)
	cat, pn, _ := strings.Cut(pkg, "/")
	vars := g2.ParseEbuildVariables(filename)
	identity := g2.GetCacheIdentity(".", "", "md5-dict", cat, pn, g2.VersionData{
		Version: vars["PV"], PVR: strings.TrimSuffix(strings.TrimPrefix(filename, pn+"-"), ".ebuild"),
	})
	if identity.EbuildPath != rel || identity.CachePath != path.Join("metadata/md5-cache", cat, strings.TrimSuffix(filename, ".ebuild")) {
		return fmt.Errorf("cache identity does not match %s", rel)
	}
	if evaluate == nil {
		return fmt.Errorf("isolated Portage cache evaluator required for %s", rel)
	}
	expected, err := evaluate(snapshot, identity)
	if err != nil {
		return fmt.Errorf("compute Portage cache for %s: %w", rel, err)
	}
	ebuild, err := snapshot.ReadFile(rel)
	if err != nil {
		return err
	}
	wantMD5 := fmt.Sprintf("_md5_=%x", md5.Sum(ebuild))
	var phases, checksum int
	for _, entry := range strings.Split(string(expected), "\n") {
		if strings.HasPrefix(entry, "DEFINED_PHASES=") && len(entry) > len("DEFINED_PHASES=") {
			phases++
		}
		if strings.HasPrefix(entry, "_md5_=") {
			checksum++
			if entry != wantMD5 {
				return fmt.Errorf("stale Portage cache for %s", rel)
			}
		}
	}
	if phases != 1 || checksum != 1 {
		return fmt.Errorf("incomplete Portage cache for %s", rel)
	}

	// Reject symlinks and non-regular input, including at ancestor paths.
	for _, dir := range []string{"metadata", "metadata/md5-cache", path.Dir(identity.CachePath)} {
		info, err := fs.Lstat(base, dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err == nil && !info.IsDir() {
			return fmt.Errorf("cache directory %s is not a regular directory", dir)
		}
	}
	if info, err := fs.Lstat(base, identity.CachePath); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("cache entry %s is not a regular file", identity.CachePath)
		}
		old, err := fs.ReadFile(base, identity.CachePath)
		if err != nil {
			return err
		}
		if bytes.Equal(old, expected) {
			return nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := output.MkdirAll(path.Dir(identity.CachePath), 0755); err != nil {
		return err
	}
	return output.WriteFile(identity.CachePath, expected, 0644)
}
