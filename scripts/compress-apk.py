#!/usr/bin/env python3
"""Recompress Release APKs and refresh their signatures and appcasts."""

import argparse
import hashlib
import os
from pathlib import Path
import subprocess
import tempfile
from urllib.parse import urlsplit
import xml.etree.ElementTree as ET
import zipfile


SPARKLE = "http://www.andymatuschak.org/xml-namespaces/sparkle"
ET.register_namespace("sparkle", SPARKLE)


def certificate_digests(apksigner, apk):
    output = subprocess.check_output(
        [apksigner, "verify", "--print-certs", apk], text=True
    )
    return [line for line in output.splitlines() if "certificate SHA-256 digest:" in line]


def compress(apk, tools, keystore, alias):
    zipalign, apksigner = (tools / name for name in ("zipalign", "apksigner"))
    abi = apk.stem.rsplit("-", 1)[-1]
    appcast = apk.with_name(f"appcast-android_{abi}.xml")
    with tempfile.TemporaryDirectory(dir=apk.parent) as scratch:
        scratch = Path(scratch)
        packed = scratch / "packed.apk"
        aligned = scratch / "aligned.apk"
        signed = scratch / apk.name
        with zipfile.ZipFile(apk) as source, zipfile.ZipFile(packed, "w") as dest:
            for entry in source.infolist():
                data = source.read(entry)
                # zipalign recalculates the padding for the new ZIP offsets.
                entry.extra = b""
                dest.writestr(entry, data, compresslevel=9)

        subprocess.run([zipalign, "-f", "-P", "16", "4", packed, aligned], check=True)
        sign = [
            apksigner, "sign", "--ks", keystore, "--v1-signing-enabled", "false",
            "--v2-signing-enabled", "true", "--v3-signing-enabled", "false",
            "--v4-signing-enabled", "false",
        ]
        if alias:
            sign.extend(["--ks-key-alias", alias])
        store_pass = "NSGO_KEYSTORE_PASSWORD"
        sign.extend(["--ks-pass", f"env:{store_pass}" if store_pass in os.environ else "pass:"])
        if os.environ.get("NSGO_KEY_PASSWORD"):
            sign.extend(["--key-pass", "env:NSGO_KEY_PASSWORD"])
        subprocess.run([*sign, "--out", signed, aligned], check=True)

        before, after = apk.stat().st_size, signed.stat().st_size
        if after >= before:
            return
        original_signers = certificate_digests(apksigner, apk)
        if not original_signers or certificate_digests(apksigner, signed) != original_signers:
            raise ValueError(f"Re-signing changed the signing certificate for {apk.name}")

        with signed.open("rb") as package:
            digest = hashlib.file_digest(package, "sha256").hexdigest()
        document = ET.parse(appcast)
        enclosure, = (
            node for node in document.findall("./channel/item/enclosure")
            if Path(urlsplit(node.attrib["url"]).path).name == apk.name
        )
        sig_attr = f"{{{SPARKLE}}}edSignature"
        if sig_attr in enclosure.attrib:
            root = Path(__file__).resolve().parents[1]
            enclosure.set(sig_attr, subprocess.check_output(
                ["go", "run", "./scripts/sign-update", signed.resolve()],
                cwd=root, text=True,
            ).strip())
        enclosure.set("length", str(after))
        enclosure.set(f"{{{SPARKLE}}}sha256", digest)
        document.write(scratch / appcast.name, encoding="utf-8", xml_declaration=True)
        checksum = f"{apk.name}.sha256"
        (scratch / checksum).write_text(f"{digest}  {apk.name}\n", encoding="utf-8")

        signed.replace(apk)
        (scratch / checksum).replace(apk.with_name(checksum))
        (scratch / appcast.name).replace(appcast)
        print(f"{apk.name}: {before} → {after} bytes")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--build-tools", required=True, type=Path)
    parser.add_argument("--keystore", required=True, type=Path)
    parser.add_argument("--key-alias")
    parser.add_argument("apks", nargs="+", type=Path)
    args = parser.parse_args()
    for apk in args.apks:
        compress(apk, args.build_tools, args.keystore, args.key_alias)


if __name__ == "__main__":
    main()
