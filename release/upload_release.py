#!/usr/bin/env python3
"""Create or update a GitHub release for the HomeLab OS APK.

Token comes from --token-file, GITHUB_TOKEN or GH_TOKEN (never stored in the repo).
The APK is uploaded to releases at 289694285/luci-app-homelab by default.

Example:
    GITHUB_TOKEN=ghp_xxx python release/upload_release.py \
        --tag 1.0-r14 --notes-file release/notes/1.0-r14.md
"""
import argparse
import hashlib
import json
import os
import sys
import urllib.error
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
API = "https://api.github.com"
OP = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def call(method, url, token, payload=None, raw=None, ct="application/json"):
    if not url.startswith("http"):
        url = API + url
    headers = {
        "User-Agent": "homelab-release",
        "Authorization": "Bearer " + token,
        "Accept": "application/vnd.github+json",
    }
    data = None
    if raw is not None:
        data, headers["Content-Type"] = raw, ct
    elif payload is not None:
        data, headers["Content-Type"] = json.dumps(payload).encode(), "application/json"
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with OP.open(req, timeout=300) as resp:
            body = resp.read().decode("utf-8", "replace")
            try:
                return resp.status, json.loads(body)
            except Exception:
                return resp.status, body
    except urllib.error.HTTPError as exc:
        return exc.code, exc.read().decode("utf-8", "replace")[:400]
    except Exception as exc:  # network/DNS errors
        return 0, str(exc)[:400]


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--tag", required=True, help="release tag / package version, e.g. 1.0-r14")
    ap.add_argument("--repo", default="289694285/luci-app-homelab", help="owner/repo that hosts the releases")
    ap.add_argument("--apk", default="", help="APK to upload (default: <repo root>/luci-app-homelab-<tag>.apk)")
    ap.add_argument("--notes", default="", help="release body (overrides --notes-file)")
    ap.add_argument("--notes-file", default="", help="markdown file with the release body; {size} and {sha} are expanded")
    ap.add_argument("--token-file", default="", help="file containing a GitHub token")
    args = ap.parse_args()

    token = ""
    if args.token_file:
        token = Path(args.token_file).read_text(encoding="utf-8").strip().splitlines()[0].strip()
    token = token or os.environ.get("GITHUB_TOKEN", "").strip() or os.environ.get("GH_TOKEN", "").strip()
    if not token:
        print("missing GitHub token: pass --token-file or set GITHUB_TOKEN", file=sys.stderr)
        return 2

    apk = Path(args.apk) if args.apk else ROOT / f"luci-app-homelab-{args.tag}.apk"
    if not apk.is_file():
        print("missing APK:", apk, file=sys.stderr)
        return 1
    blob = apk.read_bytes()
    size = len(blob)
    sha = hashlib.sha256(blob).hexdigest()
    print("APK", apk.name, size, "bytes", sha, flush=True)

    body = args.notes
    if args.notes_file:
        body = (ROOT / args.notes_file).read_text(encoding="utf-8") if not Path(args.notes_file).is_absolute() else Path(args.notes_file).read_text(encoding="utf-8")
    if not body:
        body = (
            f"HomeLab OS LuCI 应用安装包 `{apk.name}`\n\n"
            f"- 大小：{size} 字节\n"
            f"- SHA256：`{sha}`\n"
            f"- 安装：`apk add --allow-untrusted ./{apk.name}`\n"
        )
    body = body.replace("{size}", str(size)).replace("{sha}", sha).replace("{apk}", apk.name)

    st, rel = call("GET", f"/repos/{args.repo}/releases/tags/{args.tag}", token)
    if st == 404:
        st, rel = call("POST", f"/repos/{args.repo}/releases", token, {
            "tag_name": args.tag,
            "name": f"HomeLab OS {args.tag}",
            "body": body,
            "draft": False,
            "prerelease": False,
        })
        print("create release", st, flush=True)
        if st not in (200, 201):
            print(str(rel)[:400], file=sys.stderr)
            return 1
    elif st != 200:
        print("release lookup failed", st, str(rel)[:300], file=sys.stderr)
        return 1

    existing = next((a for a in rel.get("assets", []) if a.get("name") == apk.name), None)
    if existing:
        print("asset already exists:", existing.get("browser_download_url"))
        return 0

    upload_url = rel["upload_url"].split("{", 1)[0] + f"?name={apk.name}"
    st, res = call("POST", upload_url, token, raw=blob, ct="application/octet-stream")
    print("upload", st, flush=True)
    if st not in (200, 201):
        print(str(res)[:400], file=sys.stderr)
        return 1
    print("UPLOAD OK:", res.get("browser_download_url"))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
