// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"fmt"
	"io"
	"net/url"
	"strings"
)

// sourceRepositories normalizes GitHub URLs and legacy shorthand into the
// GitHub adapter's repository identifiers. Other hosts require an adapter.
func sourceRepositories(files map[string][]byte, warnings io.Writer) ([]string, error) {
	seen := map[string]string{}
	var repos []string
	for _, filename := range []string{"sources.txt", "github-sources.txt"} {
		for i, raw := range strings.Split(string(files[filename]), "\n") {
			line := strings.TrimSpace(raw)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			repo := line
			if strings.Contains(line, "://") {
				u, err := url.Parse(line)
				if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Port() != "" {
					return nil, fmt.Errorf("%s:%d: invalid repository URL", filename, i+1)
				}
				if !strings.EqualFold(u.Host, "github.com") {
					return nil, fmt.Errorf("%s:%d: no supplier adapter for %s", filename, i+1, u.Host)
				}
				repo = strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
			} else if filename == "sources.txt" {
				fmt.Fprintf(warnings, "Warning: %s:%d: legacy GitHub shorthand; use a URL or github-sources.txt\n", filename, i+1)
			}
			if !repoPattern.MatchString(repo) || strings.Contains("/"+repo+"/", "/../") || strings.Contains("/"+repo+"/", "/./") {
				return nil, fmt.Errorf("%s:%d: invalid repository identity", filename, i+1)
			}
			key := strings.ToLower(repo)
			if previous, ok := seen[key]; ok {
				fmt.Fprintf(warnings, "Warning: duplicate source %s in %s and %s; using first entry\n", repo, previous, filename)
				continue
			}
			seen[key] = filename
			repos = append(repos, repo)
		}
	}
	return repos, nil
}
