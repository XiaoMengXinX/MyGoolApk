#!/usr/bin/env python3
"""Rebuilds an uploaded diagnostic report from PostHog Logs as one text file.

Usage: POSTHOG_PERSONAL_API_KEY=phx_... python3 scripts/fetch_diagnostic.py MGA-XXXXXX [output.log]

The key needs the logs:read scope. Reports are kept for 14 days.
"""
import json
import os
import sys
import time
import urllib.parse
import urllib.request

HOST = os.environ.get("POSTHOG_HOST", "https://eu.posthog.com")
PROJECT = os.environ.get("POSTHOG_PROJECT_ID", "@current")
PAGE = 5000
RETENTION_DAYS = 15


def query(key, report_id, start_ns, end_ns):
    params = urllib.parse.urlencode({
        "query": '{service_name="mygoolapk"} | report_id="%s"' % report_id,
        "start": str(start_ns),
        "end": str(end_ns),
        "limit": str(PAGE),
        "direction": "forward",
    })
    req = urllib.request.Request(
        f"{HOST}/api/projects/{PROJECT}/logs/loki/api/v1/query_range?{params}",
        headers={"Authorization": f"Bearer {key}"})
    with urllib.request.urlopen(req, timeout=60) as resp:
        data = json.load(resp)
    if data.get("status") != "success":
        sys.exit(f"query failed: {data}")
    rows = []
    for stream in data["data"]["result"]:
        labels = stream["stream"]
        for ts, line in stream["values"]:
            rows.append((int(ts), labels.get("record.kind", "log"), labels.get("severity_text", "info").upper(), line))
    return rows


def fetch(key, report_id):
    end = time.time_ns()
    start = end - RETENTION_DAYS * 86400 * 10**9
    rows = []
    while True:
        page = query(key, report_id, start, end)
        if len(page) < PAGE:
            return rows + page
        boundary = max(r[0] for r in page)
        if boundary == start:
            raise ValueError("PostHog page limit reached at a single log timestamp")
        # Query the boundary again so records that share its timestamp stay together.
        rows.extend(r for r in page if r[0] < boundary)
        start = boundary


def render(rows):
    rows.sort(key=lambda r: ({"summary": 0, "crash": 1}.get(r[1], 2), r[0]))
    out = []
    for ts, kind, level, line in rows:
        if kind == "summary":
            out.append(line.rstrip("\n"))
        elif kind == "crash":
            out.append("\n== " + line.rstrip("\n").replace("\n", " ==\n", 1))
        else:
            local = time.localtime(ts / 1e9)
            stamp = time.strftime("%Y-%m-%d %H:%M:%S", local) + ".%03d " % (ts // 10**6 % 1000) + time.strftime("%z", local)
            body = line.replace("\n", "\n    ")
            out.append(f"{stamp} {level:<5} {body}")
    # The log section starts after the summary and the crash reports.
    first_log = next((i for i, r in enumerate(rows) if r[1] not in ("summary", "crash")), None)
    if first_log is not None:
        out.insert(first_log, "\n== log ==")
    return "\n".join(out) + "\n"


def main():
    if len(sys.argv) not in (2, 3):
        sys.exit(__doc__)
    key = os.environ.get("POSTHOG_PERSONAL_API_KEY")
    if not key:
        sys.exit("set POSTHOG_PERSONAL_API_KEY to a personal API key with logs:read")
    report_id = sys.argv[1].strip().upper()
    rows = fetch(key, report_id)
    if not rows:
        sys.exit(f"no records for {report_id} in the last {RETENTION_DAYS} days")
    text = render(rows)
    if len(sys.argv) == 3:
        with open(sys.argv[2], "w", encoding="utf-8") as f:
            f.write(text)
        print(f"{report_id}: {len(rows)} records -> {sys.argv[2]}", file=sys.stderr)
    else:
        sys.stdout.write(text)


if __name__ == "__main__":
    main()
