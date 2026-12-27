"""Private CLI fixtures for the desktop process tests. No real agents are invoked."""

import json
import os
import sys


def install_cli(root, name, source):
    """Write a command in an isolated installation before starting its processes."""
    if os.name != "nt":
        cli = root / name
        cli.write_text("#!" + sys.executable + "\n" + source, encoding="utf-8")
        cli.chmod(0o700)
        return cli
    # Follow the same npm shim format and Node.js path as a packaged runtime.
    cli = root / (name + ".cmd")
    package = root / "node_modules" / (name + "-fixture")
    package.mkdir(parents=True)
    script, entry = package / "cli.py", package / "cli.js"
    script.write_text(source, encoding="utf-8")
    entry.write_text("const cp = require('node:child_process');\n"
                     f"const p = cp.spawnSync({json.dumps(sys.executable)}, [{json.dumps(str(script))}, "
                     "...process.argv.slice(2)], {stdio:'inherit'}); process.exit(p.status ?? 1);", encoding="utf-8")
    cli.write_text('SET "_prog=node"\n' + f'"%_prog%" "%dp0%\\{entry.relative_to(root)}" %*', encoding="utf-8")
    return cli


# The fixture never executes a proposed tool call. It only records the
# decision returned by the actual PreToolUse hook.
APPROVAL_CLI = r'''
import json, os, shlex, subprocess, sys
from pathlib import Path
if sys.argv[1] == "--version":
    print("2.1.322 (Claude Code)")
elif sys.argv[1] == "auth":
    print('{"loggedIn":true}')
else:
    with open(os.environ["TEST_CALLS"], "a") as calls:
        print(os.environ["LIFEAGENT_TASK_ID"], file=calls)
    path = Path(sys.argv[sys.argv.index("--settings") + 1])
    hook = json.loads(path.read_text())["hooks"]["PreToolUse"][0]["hooks"][0]
    assert hook["onFailure"] == "block"
    if os.name == "nt":
        assert hook["args"] == ["hook"] and hook["command"].lower().endswith(".exe")
        argv = [hook["command"], *hook["args"]]
    else:
        argv = shlex.split(hook["command"])
    req = dict(tool_name="Bash", tool_input=dict(command="echo sample"), tool_use_id="check", cwd=str(Path.cwd()))
    reply = subprocess.check_output(argv, input=json.dumps(req), text=True, timeout=60)
    decision = json.loads(reply)["hookSpecificOutput"]["permissionDecision"]
    generation = os.environ.get("TEST_EXECUTOR", "A")
    if os.name == "nt":
        with open(argv[0], "rb") as image:
            image.seek(-7, 2)
            if image.read() == b"MOKI-B!":
                generation = "B"
    print(json.dumps(dict(type="result", subtype="success", is_error=False, result=generation+":"+decision)))
'''
