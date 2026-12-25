#!/usr/bin/env python3
"""Before/after tables for two labels, from the stored summaries only."""
import argparse
import json
from pathlib import Path
import sys

from benchlib import core, recovery, report
from benchlib.core import BenchError


def main():
    p = argparse.ArgumentParser(description="对比两个标签的性能矩阵和恢复测试。")
    p.add_argument("before", help="基线标签")
    p.add_argument("after", help="新版本标签")
    p.add_argument("--results", type=Path, default=core.RESULTS, help="两个标签所在目录")
    p.add_argument("--write", action="store_true", help="写入 <结果目录>/compare-<前>-<后>/，默认只打印")
    a = p.parse_args()
    dirs = [core.label_directory(v, a.results) for v in (a.before, a.after)]
    texts, data = [], {}
    if all((d / "summary.json").exists() for d in dirs):
        x, y = (json.loads((d / "summary.json").read_text()) for d in dirs)
        result = report.compare(x, y)
        texts.append(report.compare_markdown(x, y, result))
        data["matrix"] = result["data"]
    if all((d / "recovery.json").exists() for d in dirs):
        x, y = (json.loads((d / "recovery.json").read_text()) for d in dirs)
        text, data["recovery"] = recovery.compare_markdown(x, y)
        texts.append(text)
    if not texts:
        raise BenchError("the two labels have no result of the same kind")
    print("\n".join(texts))
    if a.write:
        out = a.results / f"compare-{a.before}-{a.after}"
        core.write_json(out / "compare.json", {"schema": 1, "before": a.before, "after": a.after, **data})
        (out / "compare.md").write_text("\n".join(texts))
        core.assert_clean(out)
        print("written:", out.name, file=sys.stderr)


if __name__ == "__main__":
    core.cli(main)
