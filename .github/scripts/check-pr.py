"""Validate PR metadata from GitHub Actions or a local Markdown file."""

import argparse
import json
import os
import re
import sys
from pathlib import Path

SECTIONS = ("迭代背景", "迭代目标", "改动范围", "测试报告")


def validate(head, body):
    if head in ("develop", "test"):
        yield f"禁止以 {head} 为合并来源。请使用原工作分支或 main。"

    body = re.sub(r"<!--.*?(?:-->|\Z)", "", body or "", flags=re.S)
    # Treat headings in fenced examples as literal text.
    lines = []
    fence = None
    for line in body.splitlines():
        if fence:
            if line.strip().startswith(fence):
                fence = None
            else:
                lines.append("    " + line)
        elif line.lstrip().startswith(("```", "~~~")):
            fence = line.lstrip()[:3]
        else:
            lines.append(line)
    parts = re.split(r"^(#{1,2}[ \t]+[^\n]*)$", "\n".join(lines), flags=re.M)
    filled = set()
    for title, content in zip(parts[1::2], parts[2::2]):
        value = re.sub(r"[\W_]+", "", content).lower()
        if value and value not in {"todo", "tbd", "na", "待填", "待填写", "无", "未测试", "未执行"}:
            filled.add(title.strip())
    for title in SECTIONS:
        if f"## {title}" not in filled:
            yield f"请填写「## {title}」的具体内容。"


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--head", help="PR 来源分支")
    parser.add_argument("--body-file", type=Path, help="PR 正文 Markdown 文件")
    args = parser.parse_args()
    if args.body_file and args.head:
        head, body = args.head, args.body_file.read_text(encoding="utf-8")
    elif not args.body_file and not args.head and "GITHUB_EVENT_PATH" in os.environ:
        event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text(encoding="utf-8"))
        pr = event["pull_request"]
        head, body = pr["head"]["ref"], pr["body"]
    else:
        parser.error("本地检查需同时指定 --head 和 --body-file")
    errors = list(validate(head, body))
    for error in errors:
        print(error, file=sys.stderr)
    return 3 if errors else 0  # Only policy failures should trigger draft conversion.


if __name__ == "__main__":
    sys.exit(main())
