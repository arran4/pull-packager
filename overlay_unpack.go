// SPDX-License-Identifier: AGPL-3.0-only

package pullpackager

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/arran4/pull-packager/internal/overlaybundle"
)

// Unpack is a subcommand `pull-packager unpack` -- Preview or unpack a local recipe bundle.
func Unpack() {}

// Bootstrap is a subcommand `pull-packager bootstrap` -- Initialize a standalone packaging repository.
func Bootstrap() {}

// UnpackGentooOverlay is a subcommand `pull-packager unpack gentoo-overlay` -- Preview or add a local Gentoo recipe bundle.
//
// Flags:
//
//	bundle: --bundle (required) Recipe bundle filename.
//	format: --format (default: "txtar") Explicit transport format: txtar or tar.gz.
//	output: --output (required) Existing destination overlay directory.
//	apply: --apply (default: false) Add absent files after preflighting the whole bundle.
func UnpackGentooOverlay(bundle, format, output string, apply bool) error {
	f, err := os.Open(bundle)
	if err != nil {
		return err
	}
	defer f.Close()
	root, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer root.Close()
	return unpackGentooOverlay(f, overlaybundle.Format(format), root.FS(), os.Stdout, overlayWriter(root, apply))
}

func unpackGentooOverlay(in io.Reader, format overlaybundle.Format, base fs.FS, out io.Writer, write func([]overlaybundle.File) error) error {
	files, err := overlaybundle.Decode(overlaybundle.Schema, format, in, false)
	if err != nil {
		return err
	}
	changes, err := overlaybundle.PlanAdditions(base, files, false)
	if err != nil {
		return err
	}
	return previewOverlay(out, changes, write)
}

// BootstrapGentooOverlay is a subcommand `pull-packager bootstrap gentoo-overlay` -- Preview or initialize a standalone Gentoo overlay.
//
// Flags:
//
//	output: --output (required) Existing empty destination directory.
//	name: --name (required) Standalone repository name.
//	masters: --masters (default: "gentoo") Comma-separated ordered masters; an empty string means none.
//	apply: --apply (default: false) Write repository identity and layout after preflight.
func BootstrapGentooOverlay(output, name, masters string, apply bool) error {
	root, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer root.Close()
	return bootstrapGentooOverlay(name, masters, root.FS(), os.Stdout, overlayWriter(root, apply))
}

func bootstrapGentooOverlay(name, masters string, base fs.FS, out io.Writer, write func([]overlaybundle.File) error) error {
	var ordered []string
	if masters != "" {
		ordered = strings.Split(masters, ",")
	}
	files, err := overlaybundle.BootstrapFiles(name, ordered)
	if err != nil {
		return err
	}
	entries, err := fs.ReadDir(base, ".")
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("standalone bootstrap requires an empty directory")
	}
	return previewOverlay(out, files, write)
}

func overlayWriter(root *os.Root, apply bool) func([]overlaybundle.File) error {
	if !apply {
		return nil
	}
	return func(files []overlaybundle.File) error {
		return applyOverlayAdditions(root, files)
	}
}

func previewOverlay(w io.Writer, changes []overlaybundle.File, write func([]overlaybundle.File) error) error {
	if len(changes) == 0 {
		_, err := fmt.Fprintln(w, "No files to add.")
		return err
	}
	for _, f := range changes {
		if _, err := fmt.Fprintf(w, "add %s\n", f.Path); err != nil {
			return err
		}
	}
	if write == nil {
		return nil
	}
	return write(changes)
}

// Stage every file before creating overlay paths. Hard links are no-replace:
// a destination that appears after preview cannot be silently overwritten.
// Run against a quiescent checkout; concurrent edits to directories are not
// supported and a crash can leave a partial operation.
func applyOverlayAdditions(root *os.Root, files []overlaybundle.File) (result error) {
	staging, err := os.MkdirTemp(root.Name(), ".pull-packager-unpack-")
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, root.RemoveAll(filepath.Base(staging))) }()
	staged := filepath.Base(staging)
	for i, f := range files {
		if err := root.WriteFile(path.Join(staged, fmt.Sprint(i)), f.Data, 0644); err != nil {
			return err
		}
	}
	var createdFiles, createdDirs []string
	defer func() {
		if result == nil {
			return
		}
		for i := len(createdFiles) - 1; i >= 0; i-- {
			result = errors.Join(result, root.Remove(createdFiles[i]))
		}
		for i := len(createdDirs) - 1; i >= 0; i-- {
			result = errors.Join(result, root.Remove(createdDirs[i]))
		}
	}()
	for i, f := range files {
		parts := strings.Split(path.Dir(f.Path), "/")
		for j := range parts {
			dir := strings.Join(parts[:j+1], "/")
			info, err := root.Lstat(dir)
			if errors.Is(err, fs.ErrNotExist) {
				if err := root.Mkdir(dir, 0755); err != nil {
					return err
				}
				createdDirs = append(createdDirs, dir)
				continue
			}
			if err != nil {
				return err
			}
			if !info.IsDir() {
				return fmt.Errorf("overlay directory conflict at %q", dir)
			}
		}
		if err := root.Link(path.Join(staged, fmt.Sprint(i)), f.Path); err != nil {
			return err
		}
		createdFiles = append(createdFiles, f.Path)
	}
	return nil
}
