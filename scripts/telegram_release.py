#!/usr/bin/env python3
"""Post a published GitHub release to the Telegram channel.

The release notes go out first as one message, then the installers follow as
one document group that replies to it. Requires the gh CLI with GH_REPO set,
TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID.
"""

import argparse
import html
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import urllib.error
import urllib.request
import uuid

# A Telegram message holds 4096 characters after its entities are parsed.
MESSAGE_LIMIT = 4096
INSTALLERS = ("*-android-arm64.apk", "*-android-x64.apk", "*-ios.ipa", "*-macos-universal.dmg")


def gh_release(tag):
    output = subprocess.check_output(
        ["gh", "release", "view", tag, "--json", "name,body,url,isPrerelease"], text=True
    )
    return json.loads(output)


def inline(text):
    """Converts the release notes' inline Markdown to Telegram HTML."""
    parts = []
    pos = 0
    for m in re.finditer(r"\[`?([^\]`]+)`?\]\((https?://[^)\s]+)\)|`([^`]+)`|\*\*([^*]+)\*\*", text):
        parts.append(html.escape(text[pos:m.start()], quote=False))
        label, url, code, bold = m.groups()
        if url:
            parts.append(f'<a href="{html.escape(url)}">{html.escape(label, quote=False)}</a>')
        elif code:
            parts.append(f"<code>{html.escape(code, quote=False)}</code>")
        else:
            parts.append(f"<b>{html.escape(bold, quote=False)}</b>")
        pos = m.end()
    parts.append(html.escape(text[pos:], quote=False))
    return "".join(parts)


def notes_html(body):
    lines = []
    for line in body.replace("\r\n", "\n").strip().split("\n"):
        if heading := re.match(r"#{1,6}\s+(.*)", line):
            lines.append(f"<b>{inline(heading.group(1))}</b>")
        elif item := re.match(r"(\s*)[-*]\s+(.*)", line):
            lines.append(f"{item.group(1)}• {inline(item.group(2))}")
        else:
            lines.append(inline(line))
    return lines


def visible_length(text):
    return len(html.unescape(re.sub(r"<[^>]+>", "", text)).encode("utf-16-le")) // 2


def announcement(release):
    title = f"<b>{html.escape(release['name'], quote=False)}</b>"
    if release["isPrerelease"]:
        title += "（预发布）"
    footer = f'<a href="{html.escape(release["url"])}">在 GitHub 查看</a>'
    lines = notes_html(release["body"])
    truncated = False
    # Whole lines are dropped so that no tag is cut in half.
    while True:
        notes = lines + ["…"] if truncated else lines
        text = "\n\n".join([title, "\n".join(notes), footer])
        if visible_length(text) <= MESSAGE_LIMIT or not lines:
            return text
        lines = lines[:-1]
        truncated = True


def call(token, method, fields, files=()):
    boundary = uuid.uuid4().hex
    body = bytearray()
    for name, value in fields.items():
        body += f'--{boundary}\r\nContent-Disposition: form-data; name="{name}"\r\n\r\n{value}\r\n'.encode()
    for name, path in files:
        body += (f'--{boundary}\r\nContent-Disposition: form-data; name="{name}"; filename="{path.name}"\r\n'
                 "Content-Type: application/octet-stream\r\n\r\n").encode()
        body += path.read_bytes() + b"\r\n"
    body += f"--{boundary}--\r\n".encode()
    request = urllib.request.Request(
        f"https://api.telegram.org/bot{token}/{method}", data=bytes(body),
        headers={"Content-Type": f"multipart/form-data; boundary={boundary}"},
    )
    try:
        with urllib.request.urlopen(request, timeout=300) as response:
            result = json.load(response)
    except urllib.error.HTTPError as error:
        result = json.load(error)
    if not result.get("ok"):
        raise SystemExit(f"Telegram {method} failed: {result.get('description')}")
    return result["result"]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("tag")
    args = parser.parse_args()
    token, chat = os.environ["TELEGRAM_BOT_TOKEN"], os.environ["TELEGRAM_CHAT_ID"]

    release = gh_release(args.tag)
    message = call(token, "sendMessage", {
        "chat_id": chat, "text": announcement(release), "parse_mode": "HTML",
        "link_preview_options": json.dumps({"is_disabled": True}),
    })

    with tempfile.TemporaryDirectory() as scratch:
        download = ["gh", "release", "download", args.tag, "--dir", scratch]
        for pattern in INSTALLERS:
            download += ["--pattern", pattern]
        subprocess.run(download, check=True)
        installers = [path for pattern in INSTALLERS for path in sorted(Path(scratch).glob(pattern))]
        if not installers:
            raise SystemExit(f"{args.tag} has no installers")
        files = [(f"file{i}", path) for i, path in enumerate(installers)]
        media = [{"type": "document", "media": f"attach://{name}"} for name, _ in files]
        call(token, "sendMediaGroup", {
            "chat_id": chat, "media": json.dumps(media),
            "reply_parameters": json.dumps({"message_id": message["message_id"]}),
        }, files)


if __name__ == "__main__":
    main()
