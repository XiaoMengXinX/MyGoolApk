#!/usr/bin/env python3
"""Generates internal/app/symbols_gen.go from Material Symbols Rounded (weight 400, opsz 24).

Run from app-nsgo/: python3 scripts/gen_symbols.py
"""
import re
import urllib.request

BASE = "https://raw.githubusercontent.com/google/material-design-icons/master/symbols/web"

# (Go field, Material Symbols name, filled)
ICONS = [
    ("Search", "search", False), ("Add", "add", False), ("Send", "send", False),
    ("Settings", "settings", False), ("Palette", "palette", False), ("Check", "check", False), ("Close", "close", False),
    ("DoneAll", "done_all", False),
    ("Refresh", "refresh", False), ("Back", "arrow_back", False),
    ("Home", "home", False), ("HomeFill", "home", True),
    ("Devices", "devices", False), ("DevicesFill", "devices", True),
    ("Explore", "explore", False), ("ExploreFill", "explore", True),
    ("Person", "person", False), ("PersonFill", "person", True),
    ("PersonAdd", "person_add", False), ("PersonRemove", "person_remove", False),
    ("BookmarkAdd", "bookmark_add", False), ("BookmarkRemove", "bookmark_remove", False),
    ("Tag", "tag", False),
    ("Favorite", "favorite", True), ("FavoriteOutline", "favorite", False),
    ("Bookmark", "bookmark", True), ("BookmarkOutline", "bookmark", False),
    ("Folder", "folder", False), ("Comment", "chat_bubble", False),
    ("Forward", "forward", False), ("Share", "share", False),
    ("History", "history", False), ("Mail", "mail", False), ("Logout", "logout", False),
    ("OpenInNew", "open_in_new", False), ("ChevronLeft", "chevron_left", False),
    ("ChevronRight", "chevron_right", False), ("Verified", "verified", True),
    ("More", "more_vert", False), ("Delete", "delete", False), ("PlayArrow", "play_arrow", True), ("Download", "download", False),
    ("Article", "article", False), ("Copy", "content_copy", False), ("Flag", "flag", False), ("Block", "block", False), ("Footprint", "footprint", False),
    ("ThumbUp", "thumb_up", True), ("Campaign", "campaign", True), ("MailFill", "mail", True), ("Link", "link", False), ("Star", "star", True), ("AutoAwesome", "auto_awesome", False),
    ("Flame", "local_fire_department", False),
    ("Mood", "mood", False), ("Mention", "alternate_email", False), ("Photo", "image", False), ("Tune", "tune", False),
    ("Visibility", "visibility", False), ("VisibilityOff", "visibility_off", False),
    ("MotionPhotosOn", "motion_photos_on", False), ("MotionPhotosOff", "motion_photos_off", False),
    ("Undo", "undo", False), ("Redo", "redo", False), ("Fullscreen", "fullscreen", False),
    ("Replay", "replay", False), ("KeyboardHide", "keyboard_hide", False),
    ("Flashlight", "flashlight_on", False),
    ("BugReport", "bug_report", False), ("Upload", "upload", False),
    ("QrCode", "qr_code", False), ("QrCodeScanner", "qr_code_scanner", False),
    ("BorderColor", "border_color", False), ("Lock", "lock", False),
]


# scale24to960 rewrites a path drawn in the plain 24x24 space into the
# 960-unit one the symbols' viewBox counts in: coordinates grow 40 times,
# and absolute y slides down by 960, since the unit space runs from -960 up.
# Relative coordinates are deltas and only scale.
def scale24to960(d):
    # The pairs of coordinates each command takes; H and V take a single x
    # or y, A keeps its rotation and flags unscaled.
    pairs = {"M": 1, "L": 1, "T": 1, "Q": 2, "S": 2, "C": 3}
    out = []
    tokens = re.findall(r'[MLHVCSQTAZmlhvcsqtaz]|-?\d+(?:\.\d+)?(?:e-?\d+)?|-?\.\d+(?:e-?\d+)?', d)
    cmd, k = "", 0

    def point(rel, x, y):
        x *= 40
        y = y * 40 if rel else y * 40 - 960
        return f"{x:g} {y:g}"

    while k < len(tokens):
        if re.match(r'[A-Za-z]', tokens[k]):
            cmd = tokens[k]
            k += 1
            out.append(cmd)
            if cmd in "Zz":
                continue
        c, rel = cmd.upper(), cmd.islower()
        if c in pairs:
            first = True
            while k < len(tokens) and not re.match(r'[A-Za-z]', tokens[k]):
                for _ in range(pairs[c]):
                    out.append(point(rel, float(tokens[k]), float(tokens[k + 1])))
                    k += 2
                # after its first pair an M runs on as L
                if first and c == "M":
                    cmd = "l" if rel else "L"
                    c = "L"
                first = False
        elif c in ("H", "V"):
            while k < len(tokens) and not re.match(r'[A-Za-z]', tokens[k]):
                v = float(tokens[k]) * 40
                if c == "V" and not rel:
                    v -= 960
                k += 1
                out.append(f"{v:g}")
        elif c == "A":
            while k < len(tokens) and not re.match(r'[A-Za-z]', tokens[k]):
                rx, ry = float(tokens[k]) * 40, float(tokens[k + 1]) * 40
                rot, large, sweep = tokens[k + 2], tokens[k + 3], tokens[k + 4]
                out.append(f"{rx:g} {ry:g} {rot} {large} {sweep} {point(rel, float(tokens[k + 5]), float(tokens[k + 6]))}")
                k += 7
        else:
            raise ValueError(f"unhandled command {cmd}")
    return " ".join(out)


def path(name, filled):
    suffix = "_fill1" if filled else ""
    url = f"{BASE}/{name}/materialsymbolsrounded/{name}{suffix}_24px.svg"
    for attempt in range(4):
        try:
            svg = urllib.request.urlopen(url, timeout=30).read().decode()
            break
        except OSError:
            if attempt == 3:
                raise
    paths = re.findall(r'<path d="([^"]+)"', svg)
    assert len(paths) == 1, (name, len(paths))
    d = paths[0]
    # A few glyphs are drawn in the plain 24x24 space while the rest use the
    # 960-unit space the viewBox counts in; bring those into the same space.
    if 'viewBox="0 -960 960 960"' not in svg:
        d = scale24to960(d)
    return d


lines = ["// Code generated by scripts/gen_symbols.py; DO NOT EDIT.", "", "package app", "",
                  "// symbols holds Material Symbols Rounded (weight 400, 24px), each parsed on first use.",
         "var symbols = struct {"]
for field, _, _ in ICONS:
    lines.append(f"\t{field} symbol")
lines += ["}{"]
for field, name, filled in ICONS:
    lines.append(f'\t{field}: symbol{{path: "{path(name, filled)}"}},')
lines += ["}", ""]
open("internal/app/symbols_gen.go", "w").write("\n".join(lines))

import subprocess
subprocess.run(["gofmt", "-w", "internal/app/symbols_gen.go"], check=True)
