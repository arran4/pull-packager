// SPDX-License-Identifier: AGPL-3.0-only
package pullpackager

import (
	"context"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/arran4/g2"
)

// TestGentooPortagePilot prepares real published binary recipes and a
// source-only fixture for the independent native Portage workflow.
func TestGentooPortagePilot(t *testing.T) {
	dir := os.Getenv("PULL_PACKAGER_GENTOO_FIXTURE_DIR")
	if dir == "" {
		t.Skip("native Portage fixture only")
	}
	ctx := context.Background()
	base := os.DirFS(dir)
	distfiles := os.Getenv("PULL_PACKAGER_GENTOO_DISTFILES")
	fetcher := receiverFetcher(func(rawURL string, hashes []string) (*g2.Checksums, error) {
		u, err := url.Parse(rawURL)
		if err != nil {
			return nil, err
		}
		name := path.Base(u.Path)
		f, err := os.Open(filepath.Join(distfiles, name))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		entry, err := hashGentooLocalFile(f, "DIST", name, hashes)
		if err != nil {
			return nil, err
		}
		checksums := &g2.Checksums{Size: entry.Size, Hashes: map[string]string{}}
		for _, h := range entry.Hashes {
			checksums.Hashes[h.Type] = h.Value
		}
		return checksums, nil
	})
	stage := func(producer string, f File, data []byte) {
		t.Helper()
		version := g2.ParseEbuildVariables(path.Base(f.Path))["PV"]
		output := filepath.Join(t.TempDir(), "candidate")
		input := newReceiverFixture(t, producer, version, map[string][]byte{path.Dir(f.Path): data})
		if err := pullGentoo(ctx, input, base, []string{producer}, output, fetcher, nil, gentooMetadataPolicy{}); err != nil {
			t.Fatal(err)
		}
		// Publish the staged files into the disposable overlay for the native test.
		candidate := os.DirFS(output)
		err := fs.WalkDir(candidate, ".", func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			dest := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
				return err
			}
			content, err := fs.ReadFile(candidate, name)
			if err != nil {
				return err
			}
			return os.WriteFile(dest, content, 0644)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	const releasedProducer = "arran4/pull-packager"
	const binaryProducer = "owner/binary-smoke"
	const sourceProducer = "owner/source"
	supplier := githubSupplier{}
	for _, version := range []string{"0.0.8", "0.0.9"} {
		tag := "v" + version
		rel, err := supplier.Release(ctx, releasedProducer, tag)
		if err != nil {
			t.Fatal(err)
		}
		f, data, err := gentooRecipe(ctx, supplier, releasedProducer, rel, Config{Name: "pull-packager", Description: "Pull Packager", Homepage: "https://arran4.github.io/pull-packager/", License: "AGPL-3.0-only"}, Target{Type: "binary", Category: "app-misc", Asset: "pull-packager_" + version + "_linux_amd64.tar.gz"}, nil, map[string]string{})
		if err != nil {
			t.Fatal(err)
		}
		stage(releasedProducer, f, data)
	}
	// Prebuilt archives may include a Makefile; Portage must not build it.
	binaryAsset := Asset{Name: "binary-smoke_1.0.0_linux_amd64.tar.gz", URL: "https://example.invalid/binary-smoke_1.0.0_linux_amd64.tar.gz"}
	binaryBytes, err := os.ReadFile(os.Getenv("PULL_PACKAGER_GENTOO_ARCHIVE"))
	if err != nil {
		t.Fatal(err)
	}
	fixture := gentooArchiveFixture{archives: map[string][]byte{}}
	fixture.addArchive(&binaryAsset, binaryBytes)
	f, data, err := gentooRecipe(ctx, fixture, binaryProducer, ReleaseInfo{Tag: "v1.0.0", Assets: []Asset{binaryAsset}}, Config{Name: "binary-smoke", Description: "Prebuilt archive fixture", Homepage: "https://example.invalid", License: "MIT"}, Target{Type: "binary", Category: "app-misc"}, nil, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	stage(binaryProducer, f, data)
	const source = "EAPI=8\nDESCRIPTION='Source fixture'\nHOMEPAGE='https://example.invalid'\nSRC_URI=\"{{.Target.SourceURL}} -> ${P}.tar.gz\"\nLICENSE='MIT'\nSLOT=0\nKEYWORDS='~amd64'\nBDEPEND='dev-build/cmake'\nsrc_configure() {\n\tcmake -S . -B build -DCMAKE_INSTALL_PREFIX=/usr || die\n}\nsrc_compile() {\n\tcmake --build build || die\n}\nsrc_install() {\n\tDESTDIR=\"${D}\" cmake --install build || die\n}\n"
	f, data, err = gentooRecipe(ctx, gentooTestSupplier{}, sourceProducer, ReleaseInfo{Tag: "v1.0.0"}, Config{Name: "pull-packager-source-smoke", License: "MIT"}, Target{Type: "source", Category: "app-misc", SourceURL: "https://example.invalid/pull-packager-source-smoke-1.0.0.tar.gz"}, map[string][]byte{"ebuild-source/ebuild.tmpl": []byte(source)}, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	auxDir := filepath.Join(dir, filepath.FromSlash(path.Dir(f.Path)), "files")
	if err := os.MkdirAll(auxDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(auxDir, "pull-packager-source-smoke-1.0.0.tar.gz"), []byte("local file sharing the DIST basename\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// The AUX fixture makes this an existing package. Declare its previously
	// established producer in overlay metadata just as a real overlay would.
	metadata := "<pkgmetadata><upstream><remote-id type=\"github\">" + sourceProducer + "</remote-id></upstream></pkgmetadata>\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(auxDir), "metadata.xml"), []byte(metadata), 0644); err != nil {
		t.Fatal(err)
	}
	stage(sourceProducer, f, data)
	stage(sourceProducer, f, []byte(strings.Replace(string(data), "-DCMAKE_INSTALL_PREFIX=/usr", "-DCMAKE_INSTALL_PREFIX=/usr -DSMOKE_REVISION=ON", 1)))
}

// TestGentooReceiverNativeCache compares the receiver's G2-generated cache
// against an independent egencache invocation on the same retained recipe.
func TestGentooReceiverNativeCache(t *testing.T) {
	master := os.Getenv("PULL_PACKAGER_GENTOO_NATIVE_MASTER")
	if master == "" {
		t.Skip("requires isolated native Portage and Gentoo master")
	}
	master, err := filepath.Abs(master)
	if err != nil {
		t.Fatal(err)
	}
	const pkg, producer = "app-misc/cache-smoke", "owner/cache-smoke"
	const cache = "metadata/md5-cache/app-misc/cache-smoke-1.0"
	base := fstest.MapFS{
		"metadata/layout.conf":    {Data: []byte("masters = gentoo\ncache-formats = md5-dict\nthin-manifests = true\n")},
		"profiles/repo_name":      {Data: []byte("receiver-cache-smoke\n")},
		"profiles/eapi":           {Data: []byte("8\n")},
		"profiles/categories":     {Data: []byte("app-misc\n")},
		"profiles/use.desc":       {Data: []byte("# Local flags only\n")},
		"profiles/use.local.desc": {Data: []byte(pkg + ":getty - Getty support\n" + pkg + ":systemd - Systemd support\n")},
	}
	recipe := []byte("EAPI=8\nDESCRIPTION='Cache smoke'\nHOMEPAGE='https://example.invalid'\nLICENSE=MIT\nSLOT=0\nIUSE='getty systemd'\nKEYWORDS='~amd64'\nSRC_URI='https://example.invalid/cache-smoke-1.0.tar.gz'\nsrc_install() { :; }\n")
	fetcher := receiverFetcher(func(rawURL string, hashes []string) (*g2.Checksums, error) {
		record, err := hashGentooLocalFile(strings.NewReader(rawURL), "DIST", path.Base(rawURL), hashes)
		if err != nil {
			return nil, err
		}
		cs := &g2.Checksums{Size: record.Size, Hashes: map[string]string{}}
		for _, h := range record.Hashes {
			cs.Hashes[h.Type] = h.Value
		}
		return cs, nil
	})
	root, err := os.MkdirTemp("", "pull-packager-native-cache-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	if err := os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(root, "repos.conf")
	repos := "[DEFAULT]\nmain-repo = gentoo\n[gentoo]\nlocation = " + master + "\n"
	if err := os.WriteFile(conf, []byte(repos), 0644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "candidate")
	input := newReceiverFixture(t, producer, "1.0", map[string][]byte{pkg: recipe})
	if err := pullGentooWithPortage(context.Background(), input, base, []string{producer}, out, fetcher, nil, gentooMetadataPolicy{}, nil, conf); err != nil {
		t.Fatal(err)
	}
	candidate := os.DirFS(out)
	expected := mustReadReceiverFile(t, candidate, cache)
	copyReceiverFixture(t, base, candidate)
	repo := filepath.Join(root, "repo")
	for name, file := range base {
		target := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			t.Fatal(err)
		}
		if name == cache {
			continue
		}
		if err := os.WriteFile(target, file.Data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	repos += "[receiver-cache-smoke]\nlocation = " + repo + "\n"
	args := []string{"--repositories-configuration", repos, "--repo=receiver-cache-smoke", "--update", pkg}
	if configRoot := os.Getenv("PORTAGE_CONFIGROOT"); configRoot != "" {
		args = append([]string{"--config-root", configRoot}, args...)
	}
	cmd := exec.Command("egencache", args...)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("native egencache: %v: %s", err, b)
	}
	actual := mustReadReceiverFile(t, os.DirFS(repo), cache)
	if actual != expected {
		t.Fatalf("G2 cache differs from native egencache:\nG2:\n%s\nPortage:\n%s", expected, actual)
	}
	if !strings.Contains(actual, "DEFINED_PHASES=install\n") || !strings.Contains(actual, "IUSE=getty systemd\n") {
		t.Fatalf("missing native cache fields: %s", actual)
	}
	// This opt-in test runs only in the disposable Gentoo CI container;
	// euse changes package.use and must never run on the caller's machine.
	if os.Getenv("PULL_PACKAGER_GENTOO_REQUIRE_EUSE") == "1" {
		t.Setenv("PORTAGE_REPOSITORIES", repos)
		cmd := exec.Command("euse", "-E", "-p", pkg, "getty", "systemd")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("euse: %v: %s", err, b)
		}
		t.Setenv("ACCEPT_KEYWORDS", "~amd64")
		t.Setenv("ACCEPT_LICENSE", "MIT")
		cmd = exec.Command("emerge", "--pretend", "--verbose", "--color=n", "--oneshot", "--nodeps", "="+pkg+"-1.0::receiver-cache-smoke")
		plan, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("Portage plan: %v: %s", err, plan)
		}
		match := regexp.MustCompile(`USE="([^"]*)"`).FindStringSubmatch(string(plan))
		if len(match) != 2 || !slices.Contains(strings.Fields(match[1]), "getty") || !slices.Contains(strings.Fields(match[1]), "systemd") {
			t.Fatalf("euse did not enable both local flags: %s", plan)
		}
	}
	replay := filepath.Join(root, "replay")
	if err := pullGentooWithPortage(context.Background(), input, base, []string{producer}, replay, fetcher, nil, gentooMetadataPolicy{}, nil, conf); err != nil {
		t.Fatal(err)
	}
	assertNoReceiverFiles(t, os.DirFS(replay))

	// Exercise the inactive exact-base retirement contract using the actual
	// G2-generated native caches and a newer checksum-covered fixture recipe.
	// Publication still refuses active retirement until its verifier is wired.
	retirementDir := filepath.Join(root, "retirement")
	if err := os.MkdirAll(retirementDir, 0755); err != nil {
		t.Fatal(err)
	}
	staged, err := os.OpenRoot(retirementDir)
	if err != nil {
		t.Fatal(err)
	}
	defer staged.Close()
	if err := copyGentooPackage(base, staged, pkg); err != nil {
		t.Fatal(err)
	}
	if err := copyGentooCacheContext(base, staged); err != nil {
		t.Fatal(err)
	}
	hashes := []string{g2.HashBlake2b, g2.HashSha512}
	original, previous, err := stageGentooDistManifest(staged, pkg, hashes)
	if err != nil {
		t.Fatal(err)
	}
	const incoming = "cache-smoke-2.0.ebuild"
	next := []byte(gentooProvenanceLine(producer, pkg) + gentooRetentionPrefix + " v1 1 keep_latest\n" + strings.ReplaceAll(string(recipe), "1.0.tar.gz", "2.0.tar.gz"))
	result, err := g2.InstallEbuild(g2.InstallEbuildOptions{
		RepoDir: retirementDir, Category: "app-misc", PackageName: "cache-smoke", CandidateFilename: incoming,
		CandidateContent: next, CacheMode: g2.InstallCacheStrict, UsePortage: true, RequirePortageMetadata: true, ResolveEclasses: true, ReposConfPath: conf,
		VerifyContent: g2.VerifyContentNew, ManifestFetcher: fetcher, Hashes: hashes, LintFunc: lintGentooCandidate,
	})
	if err != nil {
		t.Fatal(err)
	}
	retained, evidence, err := reconcileGentooRetirementSnapshot(base, staged, pkg, producer, incoming, result.ManifestResult.Manifest, hashes, fetcher)
	if err != nil {
		t.Fatal(err)
	}
	if len(evidence) != 1 || evidence[0].Retired != "cache-smoke-1.0.ebuild" || evidence[0].CacheSHA256 != digest([]byte(expected)) {
		t.Fatalf("unexpected retirement evidence: %+v", evidence)
	}
	if _, err := applyGentooManifestPolicy(staged, pkg, retained, previous, original, true, hashes); err != nil {
		t.Fatal(err)
	}
	const nextCache = "metadata/md5-cache/app-misc/cache-smoke-2.0"
	manifest := mustReadReceiverFile(t, staged.FS(), pkg+"/Manifest")
	nativeCandidateCache := mustReadReceiverFile(t, staged.FS(), nextCache)
	baseSHA := strings.Repeat("a", 40)
	wire := gentooRetirementPlan{Version: 1, Base: baseSHA, Producer: producer, Package: pkg, Incoming: incoming, ManifestSHA256: digest([]byte(manifest)), IncomingCacheSHA256: digest([]byte(nativeCandidateCache)), Retirements: evidence}
	verifiedDir := filepath.Join(root, "retirement-verified")
	if err := os.MkdirAll(verifiedDir, 0755); err != nil {
		t.Fatal(err)
	}
	verified, err := os.OpenRoot(verifiedDir)
	if err != nil {
		t.Fatal(err)
	}
	defer verified.Close()
	if err := verifyGentooRetirementPlan(base, staged.FS(), verified, baseSHA, producer, pkg, incoming, digest(next), wire); err != nil {
		t.Fatal(err)
	}
	if err := verifyGentooRetirementManifest(base, verified, pkg, fetcher); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(manifest, "cache-smoke-1.0.tar.gz") || !strings.Contains(manifest, "cache-smoke-2.0.tar.gz") {
		t.Fatalf("obsolete distfile survived retirement: %s", manifest)
	}
	if err := os.Remove(filepath.Join(repo, pkg, "cache-smoke-1.0.ebuild")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(repo, cache)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, pkg, incoming), next, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, pkg, "Manifest"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command("egencache", args...)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("retirement native egencache: %v: %s", err, b)
	}
	if got := mustReadReceiverFile(t, os.DirFS(repo), nextCache); got != nativeCandidateCache {
		t.Fatalf("retained cache differs from independent native egencache:\n%s\n%s", nativeCandidateCache, got)
	}
}
