// SPDX-License-Identifier: AGPL-3.0-only

// Package overlaybundle encodes and validates partial Gentoo overlay trees.
// It does not authenticate releases or execute recipes.
package overlaybundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/tools/txtar"
)

type Format string

const (
	TXTAR    Format = "txtar"
	TarGzip  Format = "tar.gz"
	Schema          = 1
	MaxSize         = 8 << 20
	MaxFiles        = 256
)

type File struct {
	Path string
	Data []byte
}

var component = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+-]*$`)
var revision = regexp.MustCompile(`^[0-9][A-Za-z0-9_.+-]*$`)

func allowed(name string, eclass bool) bool {
	parts := strings.Split(name, "/")
	if len(name) > 240 {
		return false
	}
	for _, p := range parts {
		if !component.MatchString(p) {
			return false
		}
	}
	if parts[0] == "eclass" {
		return eclass && len(parts) == 2 && strings.HasSuffix(parts[1], ".eclass")
	}
	switch parts[0] {
	case "metadata", "profiles", "licenses", "distfiles", "packages":
		return false
	}
	if len(parts) < 3 {
		return false
	}
	if len(parts) == 3 {
		v, ok := strings.CutPrefix(parts[2], parts[1]+"-")
		v, suffix := strings.CutSuffix(v, ".ebuild")
		return ok && suffix && revision.MatchString(v)
	}
	return parts[2] == "files"
}

func validate(files []File, eclass bool) ([]File, error) {
	if len(files) == 0 || len(files) > MaxFiles {
		return nil, fmt.Errorf("invalid overlay bundle file count: %d", len(files))
	}
	names, recipes := map[string]bool{}, map[string]bool{}
	var size int
	for _, f := range files {
		if !allowed(f.Path, eclass) {
			return nil, fmt.Errorf("unsupported overlay bundle path %q", f.Path)
		}
		if names[f.Path] {
			return nil, fmt.Errorf("duplicate overlay bundle path %q", f.Path)
		}
		names[f.Path] = true
		if strings.Count(f.Path, "/") == 2 && strings.HasSuffix(f.Path, ".ebuild") {
			recipes[path.Dir(f.Path)] = true
		}
		if len(f.Data) > MaxSize-size {
			return nil, fmt.Errorf("overlay bundle data exceeds %d bytes", MaxSize)
		}
		size += len(f.Data)
	}
	if len(recipes) == 0 {
		return nil, fmt.Errorf("overlay bundle has no ebuild")
	}
	for _, f := range files {
		for parent := path.Dir(f.Path); parent != "."; parent = path.Dir(parent) {
			if names[parent] {
				return nil, fmt.Errorf("overlay bundle path is also a directory: %q", parent)
			}
		}
		p := strings.Split(f.Path, "/")
		if len(p) > 3 && !recipes[strings.Join(p[:2], "/")] {
			return nil, fmt.Errorf("auxiliary file has no bundled recipe: %q", f.Path)
		}
	}
	out := slices.Clone(files)
	slices.SortFunc(out, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// Encode produces a deterministic archive. Preamble is documentation only.
// A tar archive uses a reserved documentation member that Decode strips.
func Encode(format Format, preamble []byte, files []File, eclass bool) ([]byte, error) {
	sorted, err := validate(files, eclass)
	if err != nil {
		return nil, err
	}
	if len(preamble) > MaxSize || !utf8.Valid(preamble) || bytes.IndexByte(preamble, 0) >= 0 {
		return nil, fmt.Errorf("invalid overlay bundle preamble")
	}
	var out []byte
	switch format {
	case TXTAR:
		a := &txtar.Archive{Comment: preamble}
		for _, f := range sorted {
			if !utf8.Valid(f.Data) || bytes.IndexByte(f.Data, 0) >= 0 {
				return nil, fmt.Errorf("file %q is not TXTAR text; use tar.gz", f.Path)
			}
			a.Files = append(a.Files, txtar.File{Name: f.Path, Data: f.Data})
		}
		out = txtar.Format(a)
		b := txtar.Parse(out)
		if len(b.Files) != len(a.Files) {
			return nil, fmt.Errorf("ambiguous TXTAR marker; use tar.gz for file contents")
		}
		for i, f := range a.Files {
			if b.Files[i].Name != f.Name || !bytes.Equal(b.Files[i].Data, f.Data) {
				return nil, fmt.Errorf("file %q does not round trip in TXTAR; use tar.gz", f.Name)
			}
		}
	case TarGzip:
		remaining := MaxSize - len(preamble)
		for _, f := range sorted {
			if len(f.Data) > remaining {
				return nil, fmt.Errorf("overlay bundle uncompressed data exceeds %d bytes", MaxSize)
			}
			remaining -= len(f.Data)
		}
		var b bytes.Buffer
		g := gzip.NewWriter(&b)
		t := tar.NewWriter(g)
		if len(preamble) > 0 {
			sorted = append([]File{{".pull-packager-instructions", preamble}}, sorted...)
		}
		for _, f := range sorted {
			err := t.WriteHeader(&tar.Header{Name: f.Path, Mode: 0644, Size: int64(len(f.Data)), Typeflag: tar.TypeReg, Format: tar.FormatUSTAR})
			if err != nil {
				return nil, err
			}
			if _, err = t.Write(f.Data); err != nil {
				return nil, err
			}
		}
		if err := t.Close(); err != nil {
			return nil, err
		}
		if err := g.Close(); err != nil {
			return nil, err
		}
		out = b.Bytes()
	default:
		return nil, fmt.Errorf("unsupported overlay bundle format %q", format)
	}
	if len(out) > MaxSize {
		return nil, fmt.Errorf("overlay bundle exceeds %d transport bytes", MaxSize)
	}
	return out, nil
}

// Decode checks the schema and explicit format from the caller; suffixes
// do not determine release authority. No filesystem is touched.
func Decode(schema int, format Format, in io.Reader, eclass bool) ([]File, error) {
	if schema != Schema {
		return nil, fmt.Errorf("unsupported overlay bundle schema %d", schema)
	}
	data, err := io.ReadAll(io.LimitReader(in, MaxSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxSize {
		return nil, fmt.Errorf("overlay bundle exceeds %d transport bytes", MaxSize)
	}
	var files []File
	switch format {
	case TXTAR:
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return nil, fmt.Errorf("invalid TXTAR text")
		}
		for _, f := range txtar.Parse(data).Files {
			files = append(files, File{f.Name, f.Data})
		}
	case TarGzip:
		raw := bytes.NewReader(data)
		g, err := gzip.NewReader(raw)
		if err != nil {
			return nil, err
		}
		defer g.Close()
		g.Multistream(false)
		const limit = MaxSize + MaxFiles*1024 + 1024
		ex := &io.LimitedReader{R: g, N: limit + 1}
		t := tar.NewReader(ex)
		remaining := int64(MaxSize)
		seenInstructions := false
		for {
			h, err := t.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if h.Typeflag != tar.TypeReg || h.Format != tar.FormatUSTAR || h.Size < 0 || h.Size > remaining || (len(files) == MaxFiles && h.Name != ".pull-packager-instructions") {
				return nil, fmt.Errorf("unsupported or oversized overlay tar member %q", h.Name)
			}
			body, err := io.ReadAll(t)
			if err != nil {
				return nil, err
			}
			remaining -= int64(len(body))
			if h.Name == ".pull-packager-instructions" {
				if seenInstructions || !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
					return nil, fmt.Errorf("invalid or duplicate overlay bundle instructions")
				}
				seenInstructions = true
				continue
			}
			files = append(files, File{h.Name, body})
		}
		n, err := io.Copy(io.Discard, ex)
		if err != nil {
			return nil, err
		}
		if n != 0 || ex.N <= 0 || raw.Len() != 0 {
			return nil, fmt.Errorf("trailing or oversized overlay tar data")
		}
	default:
		return nil, fmt.Errorf("unsupported overlay bundle format %q", format)
	}
	return validate(files, eclass)
}
