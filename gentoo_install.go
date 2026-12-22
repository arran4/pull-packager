// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/arran4/gentoo-overlay-publisher/config"
)

// GentooInstallItem declares a specific release archive member (or literal
// symlink target), destination and optional native USE/architecture guards.
type GentooInstallItem struct {
	Src   string   `json:"src"`
	Dst   string   `json:"dst"`
	Use   []string `json:"use,omitempty"`
	Archs []string `json:"archs,omitempty"`
}

func gentooInstallPath(p string) bool {
	return strings.HasPrefix(p, "/") && p != "/" && path.Clean(p) == p && !strings.ContainsAny(p, "\\\r\n\x00")
}

// The shared renderer verifies archive membership for src_id=default, plans
// conditionals and quotes arguments. Directories and symbolic links are
// literal package-installation paths; no source file is accessed for a link.
func gentooInstallItems(cfg Target) (config.InstallPolicy, error) {
	result := config.InstallPolicy{Dodir: cfg.Dodir}
	for _, directory := range cfg.Dodir {
		if !gentooInstallPath(directory) {
			return result, fmt.Errorf("invalid Gentoo dodir path %q", directory)
		}
	}
	for _, group := range []struct {
		name    string
		source  []GentooInstallItem
		dest    *[]config.InstallItem
		literal bool
	}{
		{"doins", cfg.Doins, &result.Doins, false},
		{"doexe", cfg.Doexe, &result.Doexe, false},
		{"doconfd", cfg.Doconfd, &result.Doconfd, false},
		{"doenvd", cfg.Doenvd, &result.Doenvd, false},
		{"doheader", cfg.Doheader, &result.Doheader, false},
		{"doinitd", cfg.Doinitd, &result.Doinitd, false},
		{"systemd", cfg.Systemd, &result.Systemd, false},
		{"dosym", cfg.Dosym, &result.Dosym, true},
	} {
		for _, item := range group.source {
			if !gentooInstallPath(item.Dst) {
				return result, fmt.Errorf("invalid Gentoo %s destination %q", group.name, item.Dst)
			}
			if group.literal {
				if !gentooInstallPath(item.Src) {
					return result, fmt.Errorf("invalid Gentoo %s link target %q", group.name, item.Src)
				}
			} else if !fs.ValidPath(item.Src) || item.Src == "." || strings.HasPrefix(item.Src, "-") || strings.ContainsAny(item.Src, "\\\r\n\x00") {
				return result, fmt.Errorf("invalid Gentoo %s archive source %q", group.name, item.Src)
			}
			srcID := "default"
			if group.literal {
				srcID = ""
			}
			*group.dest = append(*group.dest, config.InstallItem{SrcID: srcID, Src: item.Src, Dst: item.Dst, Use: item.Use, Archs: item.Archs})
		}
	}
	return result, nil
}
