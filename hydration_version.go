// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"path"
	"regexp"
	"runtime/debug"
	"strings"
)

// Set to the same release version as the generated CLI's main.version by GoReleaser.
var hydratorBuildVersion string

const hydrationSchemaVersion = "1"

var hydrationVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]*$`)

func currentHydratorVersion() string {
	if hydrationVersionPattern.MatchString(hydratorBuildVersion) {
		return hydratorBuildVersion
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if hydrationVersionPattern.MatchString(info.Main.Version) {
			return info.Main.Version
		}
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" && hydrationVersionPattern.MatchString(setting.Value) {
				return "dev-" + setting.Value
			}
		}
	}
	return "dev"
}

// Mark generated editable files without modifying native formats that do not
// support comments, such as JSON metadata, repository names and license text.
func stampHydratedFile(name string, body []byte, version string) []byte {
	if !hydrationVersionPattern.MatchString(version) {
		version = "dev"
	}
	header := "Hydration schema: " + hydrationSchemaVersion + "; Pull Packager: " + version
	switch path.Ext(name) {
	case ".md":
		return append([]byte("<!-- "+header+" -->\n"), body...)
	case ".sh":
		first, rest, ok := strings.Cut(string(body), "\n")
		if ok && strings.HasPrefix(first, "#!") {
			return []byte(first + "\n# " + header + "\n" + rest)
		}
		return append([]byte("# "+header+"\n"), body...)
	case ".yml", ".nix", ".conf":
		return append([]byte("# "+header+"\n"), body...)
	case ".txtar":
		return append([]byte(header+"\n"), body...)
	}
	return body
}
