#!/usr/bin/env python3
"""Read-only audit of owned public package catalogues; never execute recipes."""
import argparse
import collections
from html.parser import HTMLParser
import json
from pathlib import Path
import re
import subprocess
import tempfile
from urllib.parse import urljoin, urlsplit, urlunsplit
from urllib.request import Request, urlopen
from xml.etree import ElementTree as ET

OWNER = "arran4"
SITES = ("homebrew-tap", "scoop-bucket", "winget-pkgs", "arch-packages",
         "chocolatey-packages", "nix-packages", "flatpak-repo",
         "arrans_overlay", "gentoo-packages")

def fetch(url):
    with urlopen(Request(url, headers={"User-Agent": "arran4-catalogue-audit/1"}),
                 timeout=25) as response:
        return response.read(), response.headers.get_content_type(), response.geturl()

def text(path):
    return path.read_text(encoding="utf-8")

def literal(pattern, value):
    match = re.search(pattern, value, re.M)
    if not match:
        raise ValueError(f"unsupported or missing literal: {pattern}")
    return match.group(1)

def expected(repo, root):
    """Independent inventory for current owned recipe layouts, not a general parser."""
    pairs = set()
    if repo == "homebrew-tap":
        for path in sorted(list(root.glob("Casks/**/*.rb")) + list(root.glob("Formula/**/*.rb"))):
            pairs.add((path.stem, literal(r'^\s*version\s+["\']([^"\']+)["\']', text(path))))
    elif repo == "scoop-bucket":
        for path in root.glob("bucket/*.json"):
            pairs.add((path.stem, str(json.loads(text(path))["version"])))
    elif repo == "winget-pkgs":
        for path in root.glob("manifests/**/*.yaml"):
            value = text(path)
            if re.search(r'^ManifestType:\s*(?:version|singleton)\s*$', value, re.M):
                ident = literal(r'^PackageIdentifier:\s*["\']?([^"\'\s]+)', value)
                version = literal(r'^PackageVersion:\s*["\']?([^"\'\s]+)', value)
                pairs.add((ident, version))
    elif repo == "arch-packages":
        for path in root.glob("packages/**/PKGBUILD"):
            value = text(path)
            name = literal(r'^pkgname=["\']?([^"\'\s]+)', value)
            version = literal(r'^pkgver=["\']?([^"\'\s]+)', value)
            release = literal(r'^pkgrel=["\']?([^"\'\s]+)', value)
            epoch = re.search(r'^epoch=["\']?([0-9]+)', value, re.M)
            pairs.add((name, (epoch.group(1) + ":" if epoch and epoch.group(1) != "0" else "") + version + "-" + release))
    elif repo == "chocolatey-packages":
        for path in root.glob("packages/**/*.nuspec"):
            meta = ET.parse(path).getroot().find("{*}metadata")
            pairs.add((meta.findtext("{*}id"), meta.findtext("{*}version")))
    elif repo == "nix-packages":
        for path in root.glob("packages/*/default.nix"):
            pairs.add((path.parent.name, literal(r'^\s*version\s*=\s*"([^"]+)"', text(path))))
    return pairs

def catalogue_pairs(repo, data):
    rows = data["packages"] if isinstance(data, dict) else data
    pairs = set()
    for row in rows:
        if repo == "winget-pkgs":
            pairs.update((row["id"], str(v)) for v in row["versions"])
        elif repo == "nix-packages":
            pairs.update((row["name"], str(v["version"])) for v in row["systems"].values())
        else:
            pairs.add((row["Name"], str(row["Version"])))
    return pairs

class Links(HTMLParser):
    def __init__(self):
        super().__init__()
        self.links = []
    def handle_starttag(self, tag, attrs):
        values = dict(attrs)
        for key in (("href",) if tag in ("a", "link") else ("src",) if tag in ("script", "img") else ()):
            if values.get(key):
                self.links.append(values[key])

def local_url(base, current, value):
    """Resolve links exactly as a browser does, including Pages project prefix."""
    resolved = urlsplit(urljoin(current, value))
    scope = urlsplit(base)
    if resolved.scheme not in ("http", "https") or resolved.netloc != scope.netloc:
        return None
    if not resolved.path.startswith(scope.path):
        # Explicit absolute links to other owned sites are allowed; relative escapes are not.
        if urlsplit(value).netloc:
            return None
        raise ValueError(f"link escapes project prefix: {current} -> {value}")
    return urlunsplit((resolved.scheme, resolved.netloc, resolved.path, "", ""))

def crawl(base, seeds, limit, *, strict=True):
    pending = collections.deque(dict.fromkeys(seeds))
    seen = set()
    errors = []
    while pending and len(seen) < limit:
        url = pending.popleft()
        if url in seen:
            continue
        seen.add(url)
        try:
            data, kind, final = fetch(url)
            if not final.startswith(base):
                raise ValueError(f"redirect escapes project: {final}")
            if kind == "text/html":
                parser = Links()
                parser.feed(data.decode("utf-8"))
                for link in parser.links:
                    try:
                        target = local_url(base, final, link)
                        if target and target not in seen:
                            pending.append(target)
                    except ValueError as exc:
                        errors.append(str(exc))
        except Exception as exc:
            errors.append(f"{url}: {exc}")
    remaining = set(pending) - seen
    if remaining and strict:
        errors.append(f"crawl limit reached with {len(remaining)} unvisited routes")
    return len(seen), errors

def audit(repo, root):
    base = f"https://{OWNER}.github.io/{repo}/"
    errors = []
    seeds = [base]
    if repo == "flatpak-repo":
        data = json.loads(fetch(base + "index/static")[0])
        actual = {image["Labels"].get("org.flatpak.ref", "")
                  for entry in data["Results"] for image in entry["Images"]}
        actual = {ref for ref in actual if ref.startswith("app/")}
        config = json.loads(text(root / "aetherpak.yaml"))
        want = {f"app/{app['id']}/{arch}/{app['branch']}"
                for app in config["apps"] for arch in app["arches"]}
        print(f"  configured application refs: {len(want)}; indexed: {len(actual)}")
        if want != actual:
            errors.append(f"source/deployment drift: missing={sorted(want-actual)} extra={sorted(actual-want)}")
        seeds += [base + config["remote_name"] + ".flatpakrepo", base + "index/static"]
    elif repo not in ("arrans_overlay", "gentoo-packages"):
        want = expected(repo, root)
        actual = catalogue_pairs(repo, json.loads(fetch(base + "packages.json")[0]))
        print(f"  expected package versions: {len(want)}; indexed: {len(actual)}")
        if want != actual:
            errors.append(f"source/deployment drift: missing={sorted(want-actual)} extra={sorted(actual-want)}")
        sitemap = ET.fromstring(fetch(base + "sitemap.xml")[0])
        for loc in sitemap.findall(".//{*}loc"):
            if not loc.text or not loc.text.startswith(base):
                errors.append(f"sitemap URL outside project: {loc.text}")
            else:
                seeds.append(loc.text)
        seeds += [base + "packages.json", base + "sitemap.xml"]
    bounded = repo in ("arrans_overlay", "gentoo-packages", "flatpak-repo")
    count, failures = crawl(base, seeds, 25 if bounded else 500, strict=not bounded)
    errors += failures
    print(f"  {count} public routes inspected" + (" (bounded sample)" if bounded else ""))
    return errors

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("repos", nargs="*", choices=SITES)
    args = parser.parse_args()
    failures = []
    with tempfile.TemporaryDirectory() as tmp:
        for repo in args.repos or SITES:
            print(f"\n{repo}", flush=True)
            root = Path(tmp) / repo
            try:
                if repo not in ("arrans_overlay", "gentoo-packages"):
                    subprocess.run(["git", "clone", "--quiet", "--depth", "1",
                                    f"https://github.com/{OWNER}/{repo}.git", str(root)],
                                   check=True, timeout=120)
                problems = audit(repo, root)
            except Exception as exc:
                problems = [str(exc)]
            for problem in problems:
                print(f"  FAIL: {problem}", flush=True)
                failures.append(f"{repo}: {problem}")
    print(f"\n{len(failures)} findings")
    return bool(failures)

if __name__ == "__main__":
    raise SystemExit(main())
