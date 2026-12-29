#!/usr/bin/env python3
"""Assemble the OpenWrt APK staging tree (release/.stage).

The static package files live in release/stage-files/. This script copies them
and adds the freshly built artefacts from the repository:

  build/homelab-agent  -> usr/local/bin/homelab-agent   (linux/amd64, static)
  dist/**              -> overlay/apps/hl-home/dist/**  (web UI, vite build)

The install hint inside usr/share/homelab-os/README.txt is rewritten to the
requested package version.

Usage:
    python release/prepare_stage.py --version 1.0-r14
    python release/prepare_stage.py --version 1.0-r14 --agent build/homelab-agent --dist dist
"""
import argparse
import re
import shutil
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
REL = Path(__file__).resolve().parent


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--version", required=True, help="package version, e.g. 1.0-r14")
    ap.add_argument("--agent", default=str(ROOT / "build" / "homelab-agent"), help="built linux/amd64 agent binary")
    ap.add_argument("--dist", default=str(ROOT / "dist"), help="built web UI directory")
    ap.add_argument("--out", default=str(REL / ".stage"), help="staging directory to create")
    args = ap.parse_args()

    ver = args.version.strip()
    if not re.fullmatch(r"1\.0-r\d+", ver):
        print("version must look like 1.0-rN, got:", ver, file=sys.stderr)
        return 2

    agent = Path(args.agent)
    dist = Path(args.dist)
    stage = Path(args.out)

    if not agent.is_file():
        print("missing agent binary:", agent, file=sys.stderr)
        return 1
    with agent.open("rb") as fh:
        if fh.read(4) != b"\x7fELF":
            print("agent is not a Linux ELF binary (did you build with GOOS=linux GOARCH=amd64?):", agent, file=sys.stderr)
            return 1
    if not (dist / "index.html").is_file():
        print("missing web UI build:", dist / "index.html", file=sys.stderr)
        return 1

    if stage.exists():
        shutil.rmtree(stage)
    shutil.copytree(REL / "stage-files", stage)

    dst_agent = stage / "usr" / "local" / "bin" / "homelab-agent"
    dst_agent.parent.mkdir(parents=True, exist_ok=True)
    shutil.copy2(agent, dst_agent)

    shutil.copytree(dist, stage / "overlay" / "apps" / "hl-home" / "dist")

    readme = stage / "usr" / "share" / "homelab-os" / "README.txt"
    text = readme.read_text(encoding="utf-8")
    text = re.sub(r"luci-app-homelab-1\.0-r\d+\.apk", f"luci-app-homelab-{ver}.apk", text)
    readme.write_text(text, encoding="utf-8")

    files = sorted(p for p in stage.rglob("*") if p.is_file())
    print(f"staged {len(files)} files for {ver} in {stage}")
    print("  agent :", dst_agent.stat().st_size, "bytes")
    print("  dist  :", sum(1 for p in (stage / "overlay" / "apps" / "hl-home" / "dist").rglob("*") if p.is_file()), "files")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
