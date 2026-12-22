// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/arran4/gentoo-overlay-publisher/config"
	publisherrender "github.com/arran4/gentoo-overlay-publisher/ebuild/render"
	publisherrelease "github.com/arran4/gentoo-overlay-publisher/release"
	"github.com/arran4/gentoo-overlay-publisher/release/archive"
)

type releaseAssetMetadataSupplier interface {
	ReleaseAssetMetadata(context.Context, string, string, string) (Asset, error)
}

// boundedArchiveBuffer limits the download before it reaches the shared
// inspector. Supplier implementations must propagate writer errors.
type boundedArchiveBuffer struct {
	buffer bytes.Buffer
	max    int64
}

func (b *boundedArchiveBuffer) Write(p []byte) (int, error) {
	if int64(len(p)) > b.max-int64(b.buffer.Len()) {
		return 0, fmt.Errorf("release asset exceeds its declared size")
	}
	return b.buffer.Write(p)
}

func verifiedGentooArchive(ctx context.Context, supplier Supplier, repo, tag string, a Asset, wrapper string, binaries []string) (publisherrelease.Archive, error) {
	if a.Size <= 0 || a.Digest == "" {
		if s, ok := supplier.(releaseAssetMetadataSupplier); ok {
			meta, err := s.ReleaseAssetMetadata(ctx, repo, tag, a.Name)
			if err != nil {
				return publisherrelease.Archive{}, err
			}
			if meta.Name != a.Name || (a.Size > 0 && meta.Size != a.Size) || (a.Digest != "" && !strings.EqualFold(meta.Digest, a.Digest)) {
				return publisherrelease.Archive{}, fmt.Errorf("conflicting release archive metadata")
			}
			a.Size, a.Digest = meta.Size, meta.Digest
		}
	}
	if a.Size <= 0 || a.Size > archive.MaxSize || a.Digest == "" {
		return publisherrelease.Archive{}, fmt.Errorf("Gentoo archive %s needs a bounded published size and SHA256 digest", a.Name)
	}
	arch := a.GentooArch
	switch arch {
	case "x86":
		arch = "386"
	case "riscv":
		arch = "riscv64"
	case "loong":
		arch = "loong64"
	case "s390":
		arch = "s390x"
	case "amd64", "arm64", "arm":
	default:
		return publisherrelease.Archive{}, fmt.Errorf("unsupported shared archive architecture %s; use an explicit ebuild override", arch)
	}
	buf := &boundedArchiveBuffer{max: a.Size}
	if err := supplier.Download(ctx, repo, tag, a.Name, buf); err != nil {
		return publisherrelease.Archive{}, err
	}
	strip := false
	return archive.InspectBytes(buf.buffer.Bytes(), archive.Options{
		ID: "default", Name: a.Name, URL: a.URL, Architecture: arch, Format: "tar.gz",
		Size: a.Size, Digest: a.Digest, Wrapper: wrapper, BinaryPaths: binaries,
		StripBinaryDirectory: &strip,
	})
}

// sharedGentooBinary adapts the existing producer metadata to the public
// library. Only explicitly selected binaries are passed to the install planner.
func sharedGentooBinary(ctx context.Context, supplier Supplier, repo, tag string, d TemplateData, hashes map[string]string) ([]byte, error) {
	cfg := d.Target
	advanced, err := gentooInstallItems(cfg)
	if err != nil {
		return nil, err
	}
	binaries := append(slices.Clone(cfg.Dobin), cfg.Dosbin...)
	slices.Sort(binaries)
	binaries = slices.Compact(binaries)
	inspect := binaries
	if len(inspect) == 0 {
		// An explicitly empty install list is still a binary archive, but
		// the verified executable must not be installed automatically.
		inspect = []string{cfg.Binary}
	}
	published := publisherrelease.Release{Identity: publisherrelease.Identity{Repository: repo, Tag: tag, Version: d.Version}}
	for _, asset := range d.Assets {
		verified, err := verifiedGentooArchive(ctx, supplier, repo, tag, asset, cfg.ArchiveWrapper, inspect)
		if err != nil {
			return nil, fmt.Errorf("verify %s: %w", asset.Name, err)
		}
		hash := verified.Hashes["SHA256"]
		if previous := hashes[asset.Name]; previous != "" && previous != hash {
			return nil, fmt.Errorf("release asset changed between target downloads")
		}
		hashes[asset.Name] = hash
		for _, item := range append(slices.Clone(cfg.Dodoc), cfg.Doman...) {
			if !slices.Contains(verified.Members, item) {
				return nil, fmt.Errorf("archive %s does not contain installation member %s", asset.Name, item)
			}
		}
		if len(binaries) == 0 {
			verified.Binaries = nil
		}
		published.Archives = append(published.Archives, verified)
	}
	items := func(names []string) []config.InstallItem {
		var result []config.InstallItem
		for _, name := range names {
			result = append(result, config.InstallItem{SrcID: "default", Src: name})
		}
		return result
	}
	wrappedPaths := func(names []string) []string {
		var result []string
		for _, name := range names {
			result = append(result, path.Join(cfg.ArchiveWrapper, name))
		}
		return result
	}
	description := d.Description
	if description == "" {
		description = d.Name
	}
	metadata := config.MetadataPolicy{Description: description, Homepage: d.Homepage}
	for _, flag := range strings.Fields(cfg.IUSE) {
		metadata.UseFlags = append(metadata.UseFlags, config.UseFlag{Flag: flag})
	}
	dobin := items(cfg.Dobin)
	var doexe []config.InstallItem
	if cfg.Bindir != "/usr/bin" {
		// dobin always installs into /usr/bin. Use the shared explicit
		// executable installer for the overlay-specific destination.
		doexe, dobin = dobin, nil
	}
	policy := config.Resolved{GentooOverlay: config.GentooOverlay{
		Name: cfg.ID, Category: cfg.Category, License: d.License, Keywords: cfg.Keywords,
		MetadataPolicy: metadata,
		InstallPolicy: config.InstallPolicy{
			Slot: cfg.Slot, Restrict: cfg.Restrict, BuildDependencies: cfg.BuildDependencies,
			CompileDependencies: cfg.CompileDependencies, RuntimeDependencies: cfg.RuntimeDependencies,
			Bindir: cfg.Bindir, Dobin: dobin, Doexe: append(doexe, advanced.Doexe...), Dosbin: items(cfg.Dosbin),
			Dodoc: wrappedPaths(cfg.Dodoc), Doman: wrappedPaths(cfg.Doman),
			Dodir: advanced.Dodir, Dosym: advanced.Dosym, Doins: advanced.Doins, Systemd: advanced.Systemd,
			Doconfd: advanced.Doconfd, Doenvd: advanced.Doenvd, Doheader: advanced.Doheader, Doinitd: advanced.Doinitd,
		},
	}}
	candidate, err := publisherrender.Generate(policy, published, d.Version, nil)
	if err != nil {
		return nil, err
	}
	return []byte(candidate.Ebuild), nil
}
