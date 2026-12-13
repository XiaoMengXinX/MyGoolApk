#!/usr/bin/env python3
"""Extract diagnostic facts for the GitHub Issue analysis prompt."""

from collections import Counter, defaultdict
import json
import os
from pathlib import Path
import re
import sys
from urllib.error import URLError

import fetch_diagnostic


RECEIPT = re.compile(r"MGA-[23456789A-HJ-NP-Z]{6}", re.IGNORECASE | re.ASCII)
DIAGNOSTIC_OPTIONS = {
    "AI诊断（可选）": "不允许将诊断摘要交给AI分析",
    "AI诊断日志（可选）": "不允许将诊断日志交给AI分析",
}
ENVIRONMENT = {
    "version": r"\d+(?:\.\d+){1,3}",
    "build": r"\d+",
    "build_type": r"development|debug|release",
    "platform": r"android|ios|macos|windows|linux",
    "arch": r"arm64|amd64|386",
    "os_version": r"\d+(?:\.\d+){0,3}",
    "hdr_display": r"true|false",
}
MODULES = {
    "api", "image", "hdr photo", "viewer", "video", "login", "web view",
    "update", "diaglog", "notice", "crash reports",
}
API_RESULT = re.compile(
    r"^api: (GET|POST|PUT|DELETE|PATCH|HEAD) (/v6/[A-Za-z]+/[A-Za-z]+)"
    r"(?: \{[^\n]*\})? HTTP (\d{3})(?: status=(-?\d+) error=(-?\d+))?"
)
APP_FRAME = re.compile(
    r"^(?:created by )?(app/internal/[a-z/]+\.(?:\(\*[A-Za-z0-9_]+\)\.)?"
    r"[A-Za-z_][A-Za-z0-9_.]*)\(",
    re.MULTILINE,
)
HEAP_SAMPLE = re.compile(r"^perf: (?:sample=[a-z_]+ )?heap=(\d+(?:\.\d+)?)MB\b", re.ASCII)
NAV_TARGET = re.compile(r"^nav: (feed|topic|user) target (.+)$")


def diagnostic_request(body):
    sections = re.split(r"^### ([^\r\n]+)\r?\n", body, flags=re.MULTILINE)
    receipt = ""
    full_report = False
    for title, value in zip(sections[1::2], sections[2::2]):
        if title == "诊断回执码（可选）":
            receipt = value.strip()
        if opt_out := DIAGNOSTIC_OPTIONS.get(title):
            if re.search(rf"^- \[[xX]\] {re.escape(opt_out)}[ \t]*\r?$", value, flags=re.MULTILINE):
                return None, "opted_out"
            full_report |= title == "AI诊断日志（可选）"
    if not RECEIPT.fullmatch(receipt):
        return None, "no_valid_receipt"
    return receipt.upper(), "full_report" if full_report else "summary"


def summarize_process(lines):
    heap_samples, backs = [], []
    destinations = defaultdict(list)
    for ts, line in lines:
        if match := HEAP_SAMPLE.match(line):
            heap_samples.append((ts, float(match[1])))
        elif match := NAV_TARGET.fullmatch(line):
            destinations[match[1], match[2]].append(ts)
        elif line == "nav: back":
            backs.append(ts)

    result = {}
    if heap_samples:
        first_ts, first_heap = heap_samples[0]
        peak_ts, peak_heap = max(heap_samples, key=lambda sample: sample[1])
        result["go_heap"] = {
            "samples": len(heap_samples),
            "first_mib": first_heap,
            "peak_mib": peak_heap,
            "seconds_from_first_to_peak": round((peak_ts - first_ts) / 1e9, 1),
        }
    if destinations:
        (route, _), opens = max(destinations.items(), key=lambda entry: len(entry[1]))
        if len(opens) > 1:
            first, last = opens[0], opens[-1]
            result["most_repeated_destination"] = {
                "route": route,
                "opens": len(opens),
                "span_seconds": round((last - first) / 1e9, 1),
                "back_events_in_span": sum(first <= ts <= last for ts in backs),
            }
    return result


def summarize_runtime(rows):
    lines = [(ts, line) for ts, kind, level, line in rows if kind == "log" and level in {"INFO", "DEBUG"}]
    # Keep the last two process windows so a restart cannot hide an earlier peak.
    starts = [index for index, (_, line) in enumerate(lines) if line.startswith("launch: ")]
    current_start = starts[-1] if starts else 0
    previous_start = starts[-2] if len(starts) > 1 else 0
    return {
        name: activity
        for name, window in (
            ("previous_process", lines[previous_start:current_start]),
            ("current_process", lines[current_start:]),
        )
        if (activity := summarize_process(window))
    }


def summarize(rows):
    # Select fields and counters instead of forwarding free-form notes,
    # exception text, URLs, request parameters, or any raw log lines.
    environment, frames, api_results, warnings = {}, {}, Counter(), Counter()
    crashes = 0
    rows = sorted(rows)
    for _, kind, level, line in rows:
        if kind == "summary":
            for field in line.splitlines():
                name, _, value = field.partition(": ")
                if name in ENVIRONMENT and re.fullmatch(ENVIRONMENT[name], value, re.ASCII):
                    environment[name] = value
        elif kind == "crash":
            crashes += 1
            for match in APP_FRAME.finditer(line):
                frames[match[1]] = None
        elif level in {"WARN", "ERROR", "FATAL"}:
            module = line.partition(":")[0]
            if module in MODULES:
                warnings[module] += 1
            if match := API_RESULT.match(line):
                method, path, http, status, error = match.groups()
                api_results[f"{method} {path} HTTP {http} status={status or 0} error={error or 0}"] += 1
    return {
        "environment": environment,
        "crash_reports": crashes,
        "app_stack_frames": list(frames)[:8],
        "warnings_by_module": dict(warnings),
        "api_failures": dict(api_results.most_common(8)),
        "runtime": summarize_runtime(rows),
    }


def main():
    issue = json.load(sys.stdin)
    labels = {label["name"].lower() for label in issue["labels"]}
    receipt, mode = None, "not_requested"
    temp = Path(os.environ["RUNNER_TEMP"])
    if issue["state"] == "open" and "bug" in labels and "ai-ignore" not in labels:
        receipt, mode = diagnostic_request(issue["body"] or "")
    key = os.environ.get("POSTHOG_PERSONAL_API_KEY")
    if not receipt or not key:
        result = {"status": mode if not receipt else "unavailable"}
    else:
        try:
            rows = fetch_diagnostic.fetch(key, receipt)
        except (URLError, TimeoutError, ValueError, KeyError, SystemExit):
            print("::warning::PostHog diagnostic lookup failed")
            result = {"status": "unavailable"}
        else:
            result = {"status": "found", **summarize(rows)} if rows else {"status": "not_found"}
            if rows and mode == "full_report":
                (temp / "issue-diagnostics.log").write_text(fetch_diagnostic.render(rows), encoding="utf-8")
    (temp / "issue-diagnostics.json").write_text(
        json.dumps(result, ensure_ascii=False), encoding="utf-8"
    )
    print(f"Diagnostic lookup: {result['status']}")


if __name__ == "__main__":
    main()
