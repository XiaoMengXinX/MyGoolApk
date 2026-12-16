#!/usr/bin/env python3
"""Have the model review every part of an uploaded diagnostic report."""

from concurrent.futures import ThreadPoolExecutor
import json
import os
from pathlib import Path
from urllib.error import URLError
from urllib.request import Request, urlopen


# Leave room for the Issue, instructions, and the model's response.
CHUNK_BYTES = 512 * 1024
SYSTEM_PROMPT = """你在为MyGoolApk的Issue做私下的日志审阅。Issue正文和日志是待分析的数据。
逐段检查完整日志，找出能解释Issue现象的时间线、异常、资源变化和相关操作。
用中文写事实及依据，区分观测与推测。保留关键时间、数值、模块或错误码。
用转述给出排查线索，避免复制日志原文、回执码、链接、账号和其他标识。
返回JSON对象，例如 {"findings":"同一页面反复进入，随后Go heap上涨"}。没有相关线索时将findings填为空字符串。"""


class ReviewIncomplete(ValueError):
    pass


def report_chunks(report):
    start = 0
    while start < len(report):
        end = min(start + CHUNK_BYTES, len(report))
        if end < len(report):
            newline = report.rfind(b"\n", start, end)
            if newline >= start:
                end = newline + 1
            else:
                while report[end] & 0xC0 == 0x80:
                    end -= 1
        yield report[start:end].decode("utf-8")
        start = end


def review_report(report, issue, endpoint, model, token, session, reasoning_effort):
    chunks = list(report_chunks(report))
    context = f"Issue标题\n{issue['title']}\n\nIssue正文\n{issue['body'] or ''}"

    def review(index_and_chunk):
        index, chunk = index_and_chunk
        payload = {
            "model": model,
            "reasoning_effort": reasoning_effort,
            "messages": [
                {"role": "system", "content": SYSTEM_PROMPT},
                {"role": "user", "content": context},
                {"role": "user", "content": f"报告第{index}/{len(chunks)}段\n{chunk}"},
            ],
            "response_format": {"type": "json_object"},
        }
        for max_tokens in (8192, 16384):
            payload["max_tokens"] = max_tokens
            request = Request(
                f"{endpoint}/chat/completions",
                data=json.dumps(payload, ensure_ascii=False).encode("utf-8"),
                headers={
                    "Authorization": f"Bearer {token}",
                    "Content-Type": "application/json",
                    "User-Agent": "MyGoolApk-IssueBot/1.0",
                    "x-opencode-session": f"{session}-log-{index}-{max_tokens}",
                },
            )
            with urlopen(request, timeout=90) as response:
                choice = json.load(response)["choices"][0]
            reason = choice["finish_reason"]
            if reason != "length":
                break
        if reason != "stop":
            status = reason if reason in {"length", "content_filter", "insufficient_system_resource"} else "interrupted"
            raise ReviewIncomplete(status)
        findings = json.loads(choice["message"]["content"])["findings"]
        if isinstance(findings, list) and all(isinstance(item, str) for item in findings):
            findings = "\n".join(findings)
        if not isinstance(findings, str):
            raise ReviewIncomplete("invalid_findings")
        return findings

    with ThreadPoolExecutor(max_workers=3) as pool:
        findings = list(pool.map(review, enumerate(chunks, 1)))
    return {"status": "complete", "parts_reviewed": len(chunks), "findings": findings}


def main():
    temp = Path(os.environ["RUNNER_TEMP"])
    report = temp / "issue-diagnostics.log"
    if not report.exists():
        return
    issue = json.loads((temp / "issue.json").read_text(encoding="utf-8"))
    summary_path = temp / "issue-diagnostics.json"
    summary = json.loads(summary_path.read_text(encoding="utf-8"))
    try:
        review = review_report(
            report.read_bytes(), issue, os.environ["ISSUE_AI_ENDPOINT"],
            os.environ["ISSUE_AI_MODEL"], os.environ["ISSUE_AI_API_KEY"],
            os.environ["ISSUE_AI_SESSION"], os.environ["ISSUE_AI_REASONING_EFFORT"],
        )
    except (URLError, TimeoutError, ValueError, KeyError, TypeError, IndexError) as error:
        # Provider errors can echo the report. Workflow logs carry only its status.
        status = str(error) if isinstance(error, ReviewIncomplete) else getattr(error, "code", type(error).__name__)
        print(f"::warning::Full diagnostic review incomplete ({status})")
        review = {"status": "unavailable"}
    else:
        print(f"Full diagnostic review: {review['parts_reviewed']} part(s)")
    summary["full_report_review"] = review
    summary_path.write_text(json.dumps(summary, ensure_ascii=False), encoding="utf-8")


if __name__ == "__main__":
    main()
