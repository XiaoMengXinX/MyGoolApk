#!/usr/bin/env python3
"""Use a short opening for GitHub Issue analysis comments."""

from html import escape
import json
import os
import re
import subprocess


def plain_text(value):
    value = escape(value, quote=False).replace("\x00", "")
    value = re.sub(r"([\\`*_\[\]~|#])", r"\\\1", value)
    return re.sub(r"@(?=[A-Za-z0-9_])", "@\u200b", value)


def format_comment(result, original, run_id):
    # The pinned Action puts its heading and main analysis in the first two blocks.
    _, _, footer = original.split("\n\n", 2)
    if f"<!-- issue-ai-analyze-run:{run_id} -->" not in footer.splitlines():
        raise ValueError("Analysis comment metadata does not match this run")

    sections = ["## 初步排查", plain_text(result["summary"])]
    if result["duplicateOf"]:
        sections.append(f"**可能重复** #{result['duplicateOf']}")
    elif result["infoAssessment"] not in ("无补充依据", "当前信息基本足够进行初步分析。"):
        sections.append(plain_text(result["infoAssessment"]))
    return "\n\n".join([*sections, footer])


def main():
    repository = os.environ["GITHUB_REPOSITORY"]
    comment_id = int(os.environ["COMMENT_ID"])
    endpoint = f"repos/{repository}/issues/comments/{comment_id}"
    original = subprocess.check_output(["gh", "api", endpoint, "--jq", ".body"], text=True)
    result = json.loads(os.environ["ANALYSIS_RESULT"])
    body = format_comment(result, original.rstrip("\n"), os.environ["GITHUB_RUN_ID"])
    subprocess.run(
        ["gh", "api", "--method", "PATCH", endpoint, "--input", "-", "--silent"],
        input=json.dumps({"body": body}), text=True, check=True,
    )


if __name__ == "__main__":
    main()
