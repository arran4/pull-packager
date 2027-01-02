// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"strings"
)

type githubSupplier struct{}

func gh(ctx context.Context, out io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Stdout, cmd.Stderr = out, os.Stderr
	return cmd.Run()
}
func (githubSupplier) Release(ctx context.Context, repo, tag string) (ReleaseInfo, error) {
	var out bytes.Buffer
	var rel ReleaseInfo
	if !repoPattern.MatchString(repo) {
		return rel, fmt.Errorf("invalid repository %q", repo)
	}
	args := []string{"release", "view", "--repo", repo, "--json", "tagName,isDraft,isPrerelease,assets,createdAt,publishedAt,targetCommitish"}
	if tag != "" {
		args = append(args, "--", tag)
	}
	if err := gh(ctx, &out, args...); err != nil {
		return rel, err
	}
	err := json.Unmarshal(out.Bytes(), &rel)
	for i := range rel.Assets {
		rel.Assets[i].URL = "https://github.com/" + repo + "/releases/download/" + url.PathEscape(rel.Tag) + "/" + url.PathEscape(rel.Assets[i].Name)
	}
	return rel, err
}
func (githubSupplier) Download(ctx context.Context, repo, tag, name string, out io.Writer) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("invalid asset name %q", name)
	}
	return gh(ctx, out, "release", "download", "--repo", repo, "--pattern", name, "--output", "-", "--", tag)
}

func (githubSupplier) Upload(ctx context.Context, repo, tag, filename string) error {
	return gh(ctx, os.Stdout, "release", "upload", tag, filename, "--repo", repo)
}

func githubAPI(ctx context.Context, endpoint string, raw bool) ([]byte, error) {
	var out, stderr bytes.Buffer
	args := []string{"api", endpoint}
	if raw {
		args = append(args, "-H", "Accept: application/vnd.github.raw+json")
	}
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		if strings.Contains(stderr.String(), "HTTP 404") {
			return nil, fs.ErrNotExist
		}
		return nil, fmt.Errorf("GitHub API: %w: %s", err, stderr.String())
	}
	return out.Bytes(), nil
}

func (githubSupplier) Metadata(ctx context.Context, repo string) (RepositoryMetadata, error) {
	var result RepositoryMetadata
	if !repoPattern.MatchString(repo) {
		return result, fmt.Errorf("invalid GitHub repository %q", repo)
	}
	b, err := githubAPI(ctx, "repos/"+repo, false)
	if err != nil {
		return result, err
	}
	var info struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Homepage    string `json:"homepage"`
		HTMLURL     string `json:"html_url"`
	}
	if err := json.Unmarshal(b, &info); err != nil {
		return result, err
	}
	if info.Homepage == "" {
		info.Homepage = info.HTMLURL
	}
	return RepositoryMetadata{info.Name, info.Description, info.Homepage}, nil
}

func (githubSupplier) License(ctx context.Context, repo, ref string) (string, error) {
	if !repoPattern.MatchString(repo) {
		return "", fmt.Errorf("invalid GitHub repository %q", repo)
	}
	b, err := githubAPI(ctx, "repos/"+repo+"/license?ref="+url.QueryEscape(ref), false)
	if err == fs.ErrNotExist {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var info struct {
		License struct {
			SPDXID string `json:"spdx_id"`
		} `json:"license"`
	}
	if err := json.Unmarshal(b, &info); err != nil {
		return "", err
	}
	return info.License.SPDXID, nil
}

// Source reads normally use root files. Debian maintainer discovery has one
// explicitly supported nested path; do not widen arbitrary nested reads.
func githubContentsEndpoint(repo, ref, filename string) (string, error) {
	if !repoPattern.MatchString(repo) || !fs.ValidPath(filename) || filename == "." ||
		strings.Contains(filename, "\\") || (strings.Contains(filename, "/") && filename != "debian/control") {
		return "", fmt.Errorf("invalid repository or filename")
	}
	encodedName := url.PathEscape(filename)
	if filename == "debian/control" {
		encodedName = filename // The Contents API expects path separators.
	}
	return "repos/" + repo + "/contents/" + encodedName + "?ref=" + url.QueryEscape(ref), nil
}

func (githubSupplier) ReadFile(ctx context.Context, repo, ref, filename string) ([]byte, error) {
	endpoint, err := githubContentsEndpoint(repo, ref, filename)
	if err != nil {
		return nil, err
	}
	return githubAPI(ctx, endpoint, true)
}

// ReadRegularSourceFile walks exact Git objects instead of the Contents API,
// which may dereference symlinks. Only configured YAML paths are accepted.
func (githubSupplier) ReadRegularSourceFile(ctx context.Context, repo, commit, filename string) ([]byte, error) {
	return readGitHubRegularSourceFile(ctx, githubAPI, repo, commit, filename)
}
func readGitHubRegularSourceFile(ctx context.Context, api githubAPIReader, repo, commit, filename string) ([]byte, error) {
	if !repoPattern.MatchString(repo) || !fullCommitSHA.MatchString(commit) || !validDiscoveryPath(filename) {
		return nil, fmt.Errorf("invalid regular source file identity")
	}
	prefix := "repos/" + repo + "/git/"
	raw, err := api(ctx, prefix+"commits/"+commit, false)
	if err != nil {
		return nil, fmt.Errorf("read source commit: %v", err)
	}
	var c struct {
		SHA  string `json:"sha"`
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if json.Unmarshal(raw, &c) != nil || c.SHA != commit || !fullCommitSHA.MatchString(c.Tree.SHA) {
		return nil, fmt.Errorf("invalid source commit response")
	}
	tree := c.Tree.SHA
	parts := strings.Split(filename, "/")
	for i, part := range parts {
		raw, err = api(ctx, prefix+"trees/"+tree, false)
		if err != nil {
			return nil, fmt.Errorf("read source tree: %v", err)
		}
		var listing struct {
			SHA       string `json:"sha"`
			Truncated bool   `json:"truncated"`
			Entries   []struct {
				Path string `json:"path"`
				Mode string `json:"mode"`
				Type string `json:"type"`
				SHA  string `json:"sha"`
			} `json:"tree"`
		}
		if json.Unmarshal(raw, &listing) != nil || listing.SHA != tree || listing.Truncated {
			return nil, fmt.Errorf("invalid or truncated source tree")
		}
		found := false
		for _, entry := range listing.Entries {
			if entry.Path != part {
				continue
			}
			if found || !fullCommitSHA.MatchString(entry.SHA) {
				return nil, fmt.Errorf("ambiguous source tree entry")
			}
			found = true
			if i < len(parts)-1 {
				if entry.Type != "tree" || entry.Mode != "040000" {
					return nil, fmt.Errorf("non-directory source path: %s", filename)
				}
				tree = entry.SHA
			} else {
				if entry.Type != "blob" || (entry.Mode != "100644" && entry.Mode != "100755") {
					return nil, fmt.Errorf("not a regular source file: %s", filename)
				}
				raw, err = api(ctx, prefix+"blobs/"+entry.SHA, false)
				if err != nil {
					return nil, fmt.Errorf("read source blob: %v", err)
				}
				var blob struct {
					SHA      string `json:"sha"`
					Encoding string `json:"encoding"`
					Content  string `json:"content"`
					Size     int    `json:"size"`
				}
				if json.Unmarshal(raw, &blob) != nil || blob.SHA != entry.SHA || blob.Encoding != "base64" || blob.Size < 0 || blob.Size > 1<<20 {
					return nil, fmt.Errorf("invalid or oversized source blob")
				}
				data, err := base64.StdEncoding.DecodeString(blob.Content)
				if err != nil || len(data) != blob.Size {
					return nil, fmt.Errorf("invalid source blob contents")
				}
				return data, nil
			}
		}
		if !found {
			return nil, fs.ErrNotExist
		}
	}
	return nil, fmt.Errorf("invalid source path")
}

func (githubSupplier) SourceArchiveURL(repo, tag string) (string, error) {
	if !repoPattern.MatchString(repo) || tag == "" {
		return "", fmt.Errorf("invalid repository or source tag")
	}
	return "https://github.com/" + repo + "/archive/refs/tags/" + url.PathEscape(tag) + ".tar.gz", nil
}

// ReleaseAssetMetadata provides the REST release digest when gh release view
// does not expose it. The selected name must match exactly.
func (githubSupplier) ReleaseAssetMetadata(ctx context.Context, repo, tag, name string) (Asset, error) {
	if !repoPattern.MatchString(repo) || tag == "" || !namePattern.MatchString(name) {
		return Asset{}, fmt.Errorf("invalid release asset identity")
	}
	b, err := githubAPI(ctx, "repos/"+repo+"/releases/tags/"+url.PathEscape(tag), false)
	if err != nil {
		return Asset{}, err
	}
	var rel struct {
		Tag    string  `json:"tag_name"`
		Assets []Asset `json:"assets"`
	}
	if err := json.Unmarshal(b, &rel); err != nil {
		return Asset{}, err
	}
	if rel.Tag != tag {
		return Asset{}, fmt.Errorf("release asset metadata returned a different tag")
	}
	return chooseAsset(rel.Assets, name)
}

// ResolveSourceRef resolves an explicit branch, tag or SHA once. Fully
// qualified refs select the namespace when a branch and tag share a name.
func (githubSupplier) ResolveSourceRef(ctx context.Context, repo, ref string) (string, error) {
	return resolveSourceReference(ctx, githubAPI, repo, ref)
}

type githubAPIReader func(context.Context, string, bool) ([]byte, error)

func resolveSourceReference(ctx context.Context, api githubAPIReader, repo, ref string) (string, error) {
	if !repoPattern.MatchString(repo) || strings.TrimSpace(ref) != ref || ref == "" {
		return "", fmt.Errorf("invalid source ref identity")
	}
	if name, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
		return resolveGitRef(ctx, api, repo, "heads", name)
	}
	if name, ok := strings.CutPrefix(ref, "refs/tags/"); ok {
		return resolveGitRef(ctx, api, repo, "tags", name)
	}
	if strings.HasPrefix(ref, "refs/") {
		return "", fmt.Errorf("source ref must name a branch, tag or commit")
	}
	b, err := api(ctx, "repos/"+repo+"/commits/"+url.PathEscape(ref), false)
	if err != nil {
		return "", err
	}
	var commit struct {
		SHA string `json:"sha"`
	}
	if err := json.Unmarshal(b, &commit); err != nil {
		return "", err
	}
	if !fullCommitSHA.MatchString(commit.SHA) || (fullCommitSHA.MatchString(ref) && commit.SHA != ref) {
		return "", fmt.Errorf("source ref does not identify a commit")
	}
	return commit.SHA, nil
}

// ReleaseTagCommit resolves only the named tag, including annotated tags.
func (githubSupplier) ReleaseTagCommit(ctx context.Context, repo, tag string) (string, error) {
	return resolveGitRef(ctx, githubAPI, repo, "tags", tag)
}

func resolveGitRef(ctx context.Context, api githubAPIReader, repo, namespace, name string) (string, error) {
	if !repoPattern.MatchString(repo) || name == "" {
		return "", fmt.Errorf("invalid Git ref identity")
	}
	endpoint := "repos/" + repo + "/git/ref/" + namespace + "/" + url.PathEscape(name)
	for range 10 {
		b, err := api(ctx, endpoint, false)
		if err != nil {
			if strings.Contains(endpoint, "/git/tags/") && err == fs.ErrNotExist {
				return "", fmt.Errorf("annotated tag object missing")
			}
			return "", err
		}
		var ref struct {
			Object struct{ Type, SHA string } `json:"object"`
		}
		if err := json.Unmarshal(b, &ref); err != nil {
			return "", err
		}
		if !fullCommitSHA.MatchString(ref.Object.SHA) {
			return "", fmt.Errorf("invalid Git object SHA")
		}
		switch ref.Object.Type {
		case "commit":
			return ref.Object.SHA, nil
		case "tag":
			endpoint = "repos/" + repo + "/git/tags/" + ref.Object.SHA
		default:
			return "", fmt.Errorf("Git ref does not reference a commit")
		}
	}
	return "", fmt.Errorf("too many annotated tag objects")
}
