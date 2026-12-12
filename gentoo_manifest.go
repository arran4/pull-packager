// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha3"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/arran4/g2"
	"golang.org/x/crypto/blake2b"
	"golang.org/x/crypto/blake2s"
	"golang.org/x/crypto/ripemd160"
)

// G2 v0.0.110 looks up records by name alone. Give its DIST reconciliation
// only DIST records so an AUX, MISC or EBUILD with the same name cannot shadow one.
func stageGentooDistManifest(snapshot *os.Root, pkg string, hashes []string) ([]byte, *g2.Manifest, error) {
	name := path.Join(pkg, "Manifest")
	original, err := snapshot.ReadFile(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	previous, err := g2.ParseManifestContent(string(original))
	if err != nil {
		return nil, nil, err
	}
	dist, local := &g2.Manifest{}, &g2.Manifest{}
	for _, entry := range previous.Entries {
		if entry.Type == "DIST" {
			dist.Entries = append(dist.Entries, entry)
		} else {
			local.Entries = append(local.Entries, entry)
		}
	}
	if len(local.Entries) != 0 {
		if issues := g2.ValidateManifest(local, hashes); len(issues) != 0 {
			return nil, nil, fmt.Errorf("invalid local Manifest record: %s", issues[0].Message)
		}
		if err := snapshot.WriteFile(name, []byte(dist.String()), 0644); err != nil {
			return nil, nil, err
		}
	}
	return original, previous, nil
}

func applyGentooManifestPolicy(snapshot *os.Root, pkg string, manifest, previous *g2.Manifest, original []byte, thin bool, hashes []string) (bool, error) {
	localRecords := map[string]map[string]*g2.ManifestEntry{}
	for _, entry := range previous.Entries {
		if entry.Type == "DIST" {
			continue
		}
		if localRecords[entry.Type] == nil {
			localRecords[entry.Type] = map[string]*g2.ManifestEntry{}
		}
		localRecords[entry.Type][entry.Filename] = entry
	}
	if !thin {
		if err := fs.WalkDir(snapshot.FS(), pkg, func(name string, entry fs.DirEntry, err error) error {
			if err != nil || name == pkg {
				return err
			}
			relative := strings.TrimPrefix(name, pkg+"/")
			if strings.HasPrefix(entry.Name(), ".") || entry.Name() == "CVS" {
				if entry.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if entry.IsDir() {
				if relative == "files" || strings.HasPrefix(relative, "files/") {
					return nil
				}
				return fs.SkipDir
			}
			kind := "MISC"
			switch {
			case strings.HasPrefix(relative, "files/"):
				kind = "AUX"
				relative = strings.TrimPrefix(relative, "files/")
			case relative == "Manifest":
				return nil
			case strings.HasSuffix(relative, ".ebuild"):
				kind = "EBUILD"
			}
			if strings.ContainsAny(relative, " \t\r\n\\") {
				return fmt.Errorf("invalid Manifest filename %q", relative)
			}
			f, err := snapshot.Open(name)
			if err != nil {
				return err
			}
			defer f.Close()
			old := localRecords[kind][relative]
			algorithms := hashes
			if old != nil {
				algorithms = slices.Clone(hashes)
				for _, h := range old.Hashes {
					algorithms = append(algorithms, h.Type)
				}
			}
			record, err := hashGentooLocalFile(f, kind, relative, algorithms)
			if err != nil {
				return err
			}
			if old != nil && old.Size == record.Size && len(old.Hashes) == len(record.Hashes) &&
				!g2.ManifestEntriesConflict(old, record) {
				record = old
			}
			manifest.Entries = append(manifest.Entries, record)
			return nil
		}); err != nil {
			return false, err
		}
	}
	// Compare records so an unchanged existing Manifest retains its formatting.
	previous.Sort()
	manifest.Sort()
	next := []byte(manifest.String())
	changed := !bytes.Equal([]byte(previous.String()), next)
	if !changed {
		next = original
	}
	return changed, snapshot.WriteFile(path.Join(pkg, "Manifest"), next, 0644)
}

func hashGentooLocalFile(reader io.Reader, kind, filename string, algorithms []string) (*g2.ManifestEntry, error) {
	names := slices.Clone(algorithms)
	slices.Sort(names)
	names = slices.Compact(names)
	hashers := make([]hash.Hash, 0, len(names))
	writers := make([]io.Writer, 0, len(names))
	for _, name := range names {
		var h hash.Hash
		switch name {
		case g2.HashBlake2b:
			h, _ = blake2b.New512(nil)
		case g2.HashBlake2s:
			h, _ = blake2s.New256(nil)
		case g2.HashMd5:
			h = md5.New()
		case g2.HashRmd160:
			h = ripemd160.New() //nolint:staticcheck
		case g2.HashSha1:
			h = sha1.New()
		case g2.HashSha256:
			h = sha256.New()
		case g2.HashSha3_256:
			h = sha3.New256()
		case g2.HashSha3_512:
			h = sha3.New512()
		case g2.HashSha512:
			h = sha512.New()
		default:
			return nil, fmt.Errorf("unsupported Manifest hash %q", name)
		}
		hashers = append(hashers, h)
		writers = append(writers, h)
	}
	size, err := io.Copy(io.MultiWriter(writers...), reader)
	if err != nil {
		return nil, err
	}
	entry := g2.NewManifestEntry(kind, filename, size)
	for i, h := range hashers {
		entry.AddHash(names[i], hex.EncodeToString(h.Sum(nil)))
	}
	return entry, nil
}
