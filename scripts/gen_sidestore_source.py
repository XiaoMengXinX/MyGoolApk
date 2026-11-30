import argparse
import hashlib
import json
import plistlib
from datetime import date, datetime, timezone
from pathlib import Path
from urllib.parse import quote
from zipfile import ZipFile


def main():
    parser = argparse.ArgumentParser(description="Generate a SideStore source from a release IPA.")
    parser.add_argument("ipa", type=Path)
    parser.add_argument("--repo", required=True, help="GitHub repository as owner/name")
    parser.add_argument("--tag", required=True, help="GitHub release tag")
    parser.add_argument("--date", type=date.fromisoformat, default=datetime.now(timezone.utc).date())
    args = parser.parse_args()

    with ZipFile(args.ipa) as ipa:
        (app_plist,) = (path for path in ipa.namelist() if Path(path).match("Payload/*.app/Info.plist"))
        info = plistlib.loads(ipa.read(app_plist))

    with args.ipa.open("rb") as ipa:
        sha256 = hashlib.file_digest(ipa, "sha256").hexdigest()

    releases_url = f"https://github.com/{args.repo}/releases"
    download_url = f"{releases_url}/download/{quote(args.tag, safe='')}/{quote(args.ipa.name)}"
    icon_url = f"https://raw.githubusercontent.com/{args.repo}/main/assets/Icon.png"
    privacy = {key: value for key, value in info.items() if key.endswith("UsageDescription")}

    version = {
        "version": info["CFBundleShortVersionString"],
        "buildVersion": info["CFBundleVersion"],
        "date": args.date.isoformat(),
        "downloadURL": download_url,
        "size": args.ipa.stat().st_size,
        "sha256": sha256,
        "minOSVersion": info["MinimumOSVersion"],
    }
    app = {
        "name": info["CFBundleName"],
        "bundleIdentifier": info["CFBundleIdentifier"],
        "developerName": args.repo.split("/")[0],
        "localizedDescription": "MyGoolApk是一款第三方酷安社区客户端。",
        "iconURL": icon_url,
        "tintColor": "#159A6C",
        "downloadURL": download_url,
        "versions": [version],
        "appPermissions": {"entitlements": [], "privacy": privacy},
    }
    source = {
        "name": app["name"],
        "identifier": "com.lemonfish.mycoolapkgo.source",
        "version": 2,
        "sourceURL": "https://www.coolapk1s.com/sidestore.json",
        "iconURL": icon_url,
        "apps": [app],
    }
    print(json.dumps(source, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
