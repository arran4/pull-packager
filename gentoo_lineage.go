// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"fmt"
	"os"
	"regexp"
	"runtime/debug"
	"strings"
)

const (
	pullPackagerModule   = "github.com/arran4/pull-packager"
	gentooRendererModule = "github.com/arran4/gentoo-overlay-publisher"
	gentooLineagePrefix  = "# Pull Packager lineage:"
)

// Set by the released GoReleaser executable; module and VCS build info
// also support go install and local source builds.
var generatorVersion, generatorCommit string

var lineageVersion = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+([.+-][A-Za-z0-9.+-]+)?$`)
var workflowReference = regexp.MustCompile(`^([-A-Za-z0-9_.]+/[-A-Za-z0-9_.]+/\.github/workflows/[A-Za-z0-9_.-]+\.ya?ml)@[^\r\n]+$`)

type gentooGeneratorIdentity struct {
	Version         string
	Commit          string
	Modified        bool
	RendererVersion string
}

func knownBuildVersion(value string) string {
	if len(value) <= 128 && lineageVersion.MatchString(value) {
		return value
	}
	return ""
}

func moduleVersion(module *debug.Module) string {
	// Never expose local replacement paths or claim the version of a
	// replaced module as the code actually compiled into the executable.
	if module == nil || module.Replace != nil {
		return ""
	}
	return knownBuildVersion(module.Version)
}

func generatorIdentity(info *debug.BuildInfo, version, commit string) gentooGeneratorIdentity {
	result := gentooGeneratorIdentity{Version: knownBuildVersion(version)}
	if fullCommitSHA.MatchString(commit) {
		result.Commit = commit
	}
	if info == nil {
		return result
	}
	if info.Main.Path == pullPackagerModule {
		if result.Version == "" {
			result.Version = moduleVersion(&info.Main)
		}
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				if result.Commit == "" && fullCommitSHA.MatchString(setting.Value) {
					result.Commit = setting.Value
				}
			case "vcs.modified":
				result.Modified = setting.Value == "true"
			}
		}
	}
	for _, dependency := range info.Deps {
		switch dependency.Path {
		case pullPackagerModule:
			if result.Version == "" {
				result.Version = moduleVersion(dependency)
			}
		case gentooRendererModule:
			result.RendererVersion = moduleVersion(dependency)
		}
	}
	return result
}

// A CI workflow revision describes the workflow implementation, not the
// release target or the commit actually used for the source files.
func gentooProducerWorkflow(repo string, getenv func(string) string) string {
	if getenv("GITHUB_ACTIONS") != "true" || getenv("GITHUB_REPOSITORY") != repo {
		return ""
	}
	match := workflowReference.FindStringSubmatch(getenv("GITHUB_WORKFLOW_REF"))
	sha := getenv("GITHUB_WORKFLOW_SHA")
	if len(match) != 2 || !fullCommitSHA.MatchString(sha) {
		return ""
	}
	return match[1] + "@" + sha
}

func gentooLineageHeader(repo, tag, sourceCommit, renderer string, build gentooGeneratorIdentity, workflow string) string {
	var b strings.Builder
	fmt.Fprintln(&b, gentooLineagePrefix)
	fmt.Fprintln(&b, "#   Generator: https://"+pullPackagerModule)
	if build.Version != "" {
		fmt.Fprintln(&b, "#   Generator version:", build.Version)
	}
	if build.Commit != "" {
		fmt.Fprintln(&b, "#   Generator commit:", build.Commit)
	}
	if build.Modified {
		fmt.Fprintln(&b, "#   Generator checkout: modified (commit is the base)")
	}
	if build.Version == "" && build.Commit == "" {
		fmt.Fprintln(&b, "#   Generator version/commit: unavailable")
	}
	if renderer == gentooRendererModule {
		renderer = "https://" + renderer
		if build.RendererVersion != "" {
			renderer += "@" + build.RendererVersion
		}
	}
	fmt.Fprintln(&b, "#   Renderer:", renderer)
	fmt.Fprintln(&b, "#   Producer release:", repo+"@"+tag)
	// A release targetCommitish may be a branch or even differ from an
	// existing tag. Only the explicit, validated source-ref is recorded
	// as an exact commit; run/workflow SHA is not source-ref evidence.
	if fullCommitSHA.MatchString(sourceCommit) {
		fmt.Fprintln(&b, "#   Producer config/source commit:", sourceCommit)
	}
	if workflow != "" {
		fmt.Fprintln(&b, "#   Producer workflow:", workflow)
	}
	return b.String()
}

func currentGentooLineageHeader(repo, tag, sourceCommit, renderer string) string {
	info, _ := debug.ReadBuildInfo()
	return gentooLineageHeader(repo, tag, sourceCommit, renderer,
		generatorIdentity(info, generatorVersion, generatorCommit),
		gentooProducerWorkflow(repo, os.Getenv))
}
