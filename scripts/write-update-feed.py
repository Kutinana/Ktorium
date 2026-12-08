#!/usr/bin/env python3

import argparse
from datetime import datetime, timezone
import json
from pathlib import Path
import re
from urllib.parse import urlsplit


def main():
    parser = argparse.ArgumentParser(description="Write a Ktorium release feed")
    parser.add_argument("tag", help="Git tag with a v prefix")
    parser.add_argument("download", help="HTTPS release page with the installers")
    parser.add_argument("directory", type=Path, help="directory for beta.json or stable.json")
    args = parser.parse_args()

    tag = re.fullmatch(
        r"v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)"
        r"(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?"
        r"(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?",
        args.tag,
    )
    if not tag:
        parser.error("tag must be v followed by a semantic version")
    prerelease = tag.group(4)
    if prerelease and any(
        len(part) > 1 and part.startswith("0") and part.isdigit()
        for part in prerelease.split(".")
    ):
        parser.error("numeric prerelease identifiers must not have leading zeros")

    download = urlsplit(args.download)
    if download.scheme != "https" or not download.hostname or download.username is not None:
        parser.error("download must be an HTTPS URL without credentials")

    release = {
        "version": args.tag[1:],
        "published": datetime.now(timezone.utc).date().isoformat(),
        "download": args.download,
    }
    args.directory.mkdir(parents=True, exist_ok=True)
    feed = args.directory / ("beta.json" if prerelease else "stable.json")
    feed.write_text(json.dumps(release, indent=2) + "\n", encoding="utf-8")
    print(feed)


if __name__ == "__main__":
    main()
