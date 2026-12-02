#!/usr/bin/env python3
"""
gen-notices.py: build THIRD-PARTY-NOTICES.md from go-licenses CSV output.

Usage:
    go-licenses csv ./cmd | python3 scripts/gen-notices.py --config licenses.yaml \
        --output THIRD-PARTY-NOTICES.md

Lists every third-party package linked into the shipped binary (./cmd), grouped
by license with a link to the upstream license text. First-party getoptimum
packages are omitted (proprietary, not third-party license risk). Packages that
go-licenses reports as "Unknown" are resolved via the `exceptions` block in
licenses.yaml, the same source the license-check gate uses.
"""

import argparse
import csv
import importlib.util
import os
import re
import sys

FIRST_PARTY_PREFIX = "github.com/getoptimum/"

# go-licenses cannot resolve the license URL for some vanity import paths: it
# returns "Unknown" in CI while resolving it locally, which makes the notices
# file non-deterministic. Pin the canonical license-text URL so both agree.
# Update the version when the dependency is bumped.
URL_OVERRIDES = {
    "gonum.org/v1/gonum/mathext": "https://github.com/gonum/gonum/blob/v0.17.0/LICENSE",
    "gopkg.in/inf.v0": "https://github.com/go-inf/inf/blob/v0.9.1/LICENSE",
    "gopkg.in/yaml.v2": "https://github.com/go-yaml/yaml/blob/v2.4.0/LICENSE",
    "gopkg.in/yaml.v3": "https://github.com/go-yaml/yaml/blob/v3.0.1/LICENSE",
    "lukechampine.com/blake3": "https://github.com/lukechampine/blake3/blob/v1.4.1/LICENSE",
}

# go-licenses decides whether "/vN" is a real directory by HEADing the GitHub
# blob page for go.mod. Any failure (timeout, rate limit, non-200) makes it
# assume the major-branch layout and delete that directory from the license
# URL. Modules that actually live on a branch, such as golang-lru/v2, already
# have no "/vN" in the committed URL, so a failed probe does not change them.
# Modules that live in a subdirectory do. Keep a previously committed path when
# the only difference is those "/vN" directories disappearing. A real license
# rename, a different repository, or a first-time URL is left as go-licenses
# reported it. The version tag from the new URL is kept.
_REF_PART = re.compile(r"v\d+\.\d+\.\d+(?:[-+][\w.]+)?|[0-9a-f]{7,40}")
_MAJOR_DIR = re.compile(r"v[2-9]\d*")
_NOTICE_LINK = re.compile(r"^- \[([^\]]+)\]\(([^)]+)\)\s*$")
_GITHUB_REPO = re.compile(r"^https://github.com/([^/]+/[^/]+)/blob/")


def _split_github_blob(url):
    """Return (url prefix through the ref, path after the ref) for a blob URL.

    The ref may contain slashes (for example internal/endpoints/v2.7.35). It
    ends at the first vX.Y.Z tag or commit hash.
    """
    marker = "/blob/"
    idx = url.find(marker)
    if idx < 0 or not url.startswith("https://github.com/"):
        return None
    rest = url[idx + len(marker) :]
    parts = rest.split("/")
    for i, part in enumerate(parts):
        if _REF_PART.fullmatch(part) and i + 1 < len(parts):
            ref = "/".join(parts[: i + 1])
            return url[: idx + len(marker)] + ref + "/", "/".join(parts[i + 1 :])
    return None


def _github_repo(url):
    match = _GITHUB_REPO.match(url)
    return match.group(1) if match else None


def _dropped_only_major_dirs(old_path, new_path):
    """True when new_path is old_path with only /vN (N>=2) segments removed."""
    old_segs = [seg for seg in old_path.split("/") if seg]
    new_segs = [seg for seg in new_path.split("/") if seg]
    index = 0
    removed = False
    for seg in old_segs:
        if index < len(new_segs) and new_segs[index] == seg:
            index += 1
        elif _MAJOR_DIR.fullmatch(seg):
            removed = True
        else:
            return False
    return removed and index == len(new_segs)


def load_previous_urls(path):
    """Read package -> license URL links from an existing notices file."""
    if not path or path == "-" or not os.path.isfile(path):
        return {}
    found = {}
    with open(path) as handle:
        for line in handle:
            match = _NOTICE_LINK.match(line.rstrip("\n"))
            if match:
                found[match.group(1)] = match.group(2)
    return found


def keep_major_subdir(pkg, url, previous):
    """Keep a committed /vN license directory when go-licenses drops it."""
    old = previous.get(pkg)
    if not old or old == url:
        return url
    old_split = _split_github_blob(old)
    new_split = _split_github_blob(url)
    if old_split is None or new_split is None or _github_repo(old) != _github_repo(url):
        return url
    new_prefix, new_path = new_split
    old_path = old_split[1]
    if _dropped_only_major_dirs(old_path, new_path):
        return new_prefix + old_path
    return url


def load_exceptions(config_path):
    """Reuse check-licenses.py's stdlib YAML parser so both read one source."""
    here = os.path.dirname(os.path.abspath(__file__))
    spec = importlib.util.spec_from_file_location(
        "check_licenses", os.path.join(here, "check-licenses.py")
    )
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    with open(config_path) as f:
        data = mod._parse_yaml(f.read())
    out = {}
    for e in data.get("exceptions", []) or []:
        if isinstance(e, dict) and e.get("package"):
            out[e["package"]] = e.get("license", "Unknown")
    return out


def pkg_go_dev_url(pkg):
    return f"https://pkg.go.dev/{pkg}?tab=licenses"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--config", default="licenses.yaml")
    ap.add_argument("--output", default="-")
    ap.add_argument("csv_file", nargs="?", help="CSV file (default: stdin)")
    args = ap.parse_args()

    exceptions = load_exceptions(args.config)
    previous = load_previous_urls(args.output)
    src = open(args.csv_file) if args.csv_file else sys.stdin

    groups = {}  # license -> {pkg: url}
    for row in csv.reader(src):
        if len(row) < 3:
            continue
        pkg, url, lic = row[0].strip(), row[1].strip(), row[2].strip()
        if pkg.startswith(FIRST_PARTY_PREFIX):
            continue
        if lic == "Unknown":
            mapped = exceptions.get(pkg)
            if not mapped:
                print(f"error: unresolved Unknown license: {pkg}", file=sys.stderr)
                return 1
            lic = mapped
            if url == "Unknown":
                url = pkg_go_dev_url(pkg)
        url = keep_major_subdir(pkg, URL_OVERRIDES.get(pkg, url), previous)
        if url == "Unknown":
            print(f"error: unresolved Unknown license URL: {pkg}", file=sys.stderr)
            return 1
        groups.setdefault(lic, {})[pkg] = url

    total = sum(len(v) for v in groups.values())
    # Deterministic order: by package count desc, then license name.
    ordered = sorted(groups.items(), key=lambda kv: (-len(kv[1]), kv[0]))

    out = open(args.output, "w") if args.output != "-" else sys.stdout
    w = out.write
    w("# Third-Party Notices\n\n")
    w("This project links the following third-party Go packages into its distributed\n")
    w("binary (`optimum-gateway`, built from `./cmd`). Each is listed under its license\n")
    w("with a link to the license text. First-party `getoptimum` packages are omitted.\n\n")
    w("Development and build-time tooling (for example `golangci-lint`, `buf`, and\n")
    w("`protoc-gen-go`, invoked via the `tool` directive in `go.mod`) is **not** included\n")
    w("here, as it is executed as a standalone tool and is neither linked into nor\n")
    w("distributed with this binary.\n\n")
    w("Attribution notices required by these licenses (Apache-2.0 §4 and the upstream\n")
    w("`NOTICE` files it references) are reproduced in the accompanying `NOTICE` file.\n\n")
    w(f"Total distributed third-party packages: {total}\n\n")
    w("## Summary\n\n")
    w("| License | Packages |\n| --- | --- |\n")
    for lic, pkgs in ordered:
        w(f"| {lic} | {len(pkgs)} |\n")
    w("\n> **MPL-2.0** is a weak, file-scoped copyleft license: the copyleft reaches only\n")
    w("> the MPL-covered files, not this project's own source. Distributing those files,\n")
    w("> even unmodified, still requires preserving their notices and license and making\n")
    w("> their source form available to recipients.\n")
    for lic, pkgs in ordered:
        w(f"\n## {lic}\n\n")
        for pkg in sorted(pkgs):
            w(f"- [{pkg}]({pkgs[pkg]})\n")
    if out is not sys.stdout:
        out.close()
    return 0


if __name__ == "__main__":
    sys.exit(main())
