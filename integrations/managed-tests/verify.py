#!/usr/bin/env python3
"""Read one existing result from a trusted local test-result exporter.

Install this file outside the source and checkout, beside the exporter's
read-only results/ directory. Only the exporter should write that directory.
The example neither runs commands nor sends data to a test platform.
"""
import json
from pathlib import Path
import re
import sys


def load_record(text):
    def unique(pairs):
        obj = dict(pairs)
        if len(obj) != len(pairs):
            raise ValueError("ambiguous fields")
        return obj

    return json.loads(text, object_pairs_hook=unique)


def verify(request, root):
    if request["action"] != "test.verify@1" or request["provider"] != "local-results@1":
        raise ValueError("unsupported contract")
    args, operation = request["args"], request["operation"]
    version = args["version"]
    if not re.fullmatch(r"[0-9a-f]{40}(?:[0-9a-f]{24})?", version):
        raise ValueError("expected full commit")
    if not re.fullmatch(r"[A-Za-z0-9_-]{1,96}", operation) or not args["run_id"] or not request["project"] or not request["connection"]:
        raise ValueError("missing scope")
    reply = dict(version=version, operation=operation)

    def result(status, evidence):
        return dict(reply, status=status, evidence=evidence)

    # A new job may test exactly the same commit. Never accept an older
    # operation's receipt, even if the version and ticket happen to match.
    file = root / (version + "." + operation + ".json")
    if root.is_symlink() or file.is_symlink() or not root.is_dir():
        return result("blocked", "测试记录目录不可用，请核对导出位置")
    if not file.exists():
        return result("pending", "等待测试系统导出当前提交的结果")
    if not file.is_file() or file.stat().st_size > 65536:
        return result("blocked", "测试记录过大或文件类型不受支持")
    record = load_record(file.read_text(encoding="utf-8"))
    if any(record[key] != request[key] for key in ("connection", "project")):
        return result("blocked", "结果来自其他连接或项目")
    if (record["version"] != version or record["reference"] != args["reference"]
            or record["run_id"] != args["run_id"] or record["operation"] != operation):
        return result("blocked", "作业、测试操作、单号或提交不一致")
    status = record["status"]
    if status not in ("pending", "pass", "blocked", "rework"):
        return result("blocked", "无法确认测试结论")
    evidence = record["evidence"]
    if not isinstance(evidence, str) or not evidence.strip() or len(evidence) > 5000:
        return result("blocked", "测试记录缺少可核对的依据")
    return result(status, evidence)


if __name__ == "__main__":
    try:
        invocation = load_record(sys.stdin.read(65537))
        answer = verify(invocation, Path(__file__).resolve().parent / "results")
        print(json.dumps(answer, ensure_ascii=False))
    except (KeyError, TypeError, OSError, ValueError):
        # A read error is never a passing check. Do not log private input.
        sys.exit(1)
