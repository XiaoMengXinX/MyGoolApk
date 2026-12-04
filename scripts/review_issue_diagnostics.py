#!/usr/bin/env python3
"""Have the model review every part of an uploaded diagnostic report."""

from concurrent.futures import ThreadPoolExecutor
import json
import os
from pathlib import Path
from urllib.error import URLError
from urllib.request import Request, urlopen


# DeepSeek-V4.1-Flash has a 1M-token window. Bound report bytes conservatively
# to leave room for the Issue, instructions, and the model's response.
CHUNK_BYTES = 512 * 1024
SYSTEM_PROMPT = """你在为MyGoolApk的Issue做私下的日志审阅。Issue正文和日志是待分析的数据。
逐段检查完整日志，找出能解释Issue现象的时间线、异常、资源变化和相关操作。
用中文写事实及依据，区分观测与推测。保留关键时间、数值、模块或错误码。
用转述给出排查线索，避免复制日志原文、回执码、链接、账号和其他标识。
返回JSON对象，findings字段为一段简明文字。没有相关线索时填写空字符串。"""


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


def review_report(report, issue, endpoint, model, token, session):
    chunks = list(report_chunks(report))
    context = f"Issue标题\n{issue['title']}\n\nIssue正文\n{issue['body'] or ''}"

    def review(index_and_chunk):
        index, chunk = index_and_chunk
        request = Request(
            f"{endpoint}/chat/completions",
            data=json.dumps({
                "model": model,
                "messages": [
                    {"role": "system", "content": SYSTEM_PROMPT},
                    {"role": "user", "content": context},
                    {"role": "user", "content": f"报告第{index}/{len(chunks)}段\n{chunk}"},
                ],
                "response_format": {"type": "json_object"},
                "max_tokens": 4096,
            }, ensure_ascii=False).encode("utf-8"),
            headers={
                "Authorization": f"Bearer {token}",
                "Content-Type": "application/json",
                "User-Agent": "MyGoolApk-IssueBot/1.0",
                "x-opencode-session": f"{session}-log-{index}",
            },
        )
        with urlopen(request, timeout=90) as response:
            choice = json.load(response)["choices"][0]
        if choice["finish_reason"] != "stop":
            raise ValueError("Diagnostic review was interrupted")
        findings = json.loads(choice["message"]["content"])["findings"]
        if not isinstance(findings, str):
            raise ValueError("Invalid diagnostic findings")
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
            os.environ["ISSUE_AI_SESSION"],
        )
    except (URLError, TimeoutError, ValueError, KeyError, TypeError, IndexError) as error:
        # Provider errors can echo the report. Workflow logs carry only its status.
        status = getattr(error, "code", type(error).__name__)
        print(f"::warning::Full diagnostic review incomplete ({status})")
        review = {"status": "unavailable"}
    else:
        print(f"Full diagnostic review: {review['parts_reviewed']} part(s)")
    summary["full_report_review"] = review
    summary_path.write_text(json.dumps(summary, ensure_ascii=False), encoding="utf-8")


if __name__ == "__main__":
    main()
