"""Exercise private desktop installations through their original URLs.

Actual Hub/Node processes, saved pairing, HTTP requests and event streams.
T3 and Claude commands are fixtures. No browser, accounts or user projects.
Pass --upgrade-from with a pre-sharing build (e6920c8c) to test migration.
"""

import argparse
import base64
from contextlib import contextmanager, ExitStack
from http.client import IncompleteRead
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid

from local_cli_fixture import APPROVAL_CLI, install_cli
from local_process import LocalProcess

WINDOWS = os.name == "nt"

# Keep a separate history *in the selected directory* so the wrong executor,
# a second thread and a replayed request are all independently observable.
T3 = r'''
import json, re, sys, time
from pathlib import Path

args = sys.argv[1:]
if args == ["--version"]:
    print("t3 v0.1.11")
elif args == ["thread", "start", "--help"]:
    print("--json --wait")
elif args[:2] == ["project", "add"]:
    assert Path(args[2]).samefile(".")
else:
    log = Path("turns.jsonl")
    turns = [json.loads(l) for l in log.read_text().splitlines()] if log.exists() else []
    if args[:2] == ["thread", "list"]:
        # The ledger contains every turn. The CLI lists each thread once.
        threads = dict.fromkeys(t[0] for t in turns)
        print(json.dumps([dict(threadId=tid, status="idle") for tid in threads]))
    else:
        label = Path("machine").read_text()
        prompt = re.findall(r"probe-[a-z]+", sys.stdin.read())[-1]
        if args[:2] == ["thread", "start"]:
            assert Path(args[-2]).samefile(".")
            thread = label + "-" + prompt
        else:
            assert args[:2] == ["thread", "send"]
            thread = args[-2]
            assert any(t[0] == thread for t in turns)
        with log.open("a") as output:
            print(json.dumps([thread, args[1], prompt]), file=output)
        if prompt == "probe-hold":
            deadline = time.monotonic() + 90
            while not Path("release").exists():
                assert time.monotonic() < deadline, "fixture was not released"
                time.sleep(.1)
        print(json.dumps(dict(threadId=thread, runId=prompt, status="completed", reply=label + ":" + prompt)))
'''

# Record exactly what reached the running process, independently of the
# message history in either workbench. One process must receive both lines.
LIVE_CLI = r'''
import json, sys
from pathlib import Path

if "--version" in sys.argv:
    print("2.1.332 (Claude Code)")
elif "auth" in sys.argv:
    print('{"loggedIn":true}')
else:
    assert "--input-format" in sys.argv
    def user():
        return json.loads(sys.stdin.readline())["message"]["content"]
    assert "probe-initial" in user()
    print('{"type":"system","subtype":"init"}', flush=True)
    follow = user()
    with Path("steered").open("a") as output:
        print(follow, file=output)
    print(json.dumps(dict(type="result", subtype="success", is_error=False, result="received:" + follow)))
'''


def wait(label, check):
    end = time.monotonic() + 30
    while time.monotonic() < end:
        value = check()
        if value:
            return value
        time.sleep(.1)
    raise AssertionError("timed out: " + label)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


http = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect)


class Page:
    """A local browser origin and the API base selected by its entry page."""

    def __init__(self, origin, prefix=""):
        self.origin, self.prefix = origin, prefix

    def open(self, path, body=None, *, key=None, last_event=None):
        # Match the actual browser's navigation, GET and write requests.
        if path.startswith("/api/"):
            headers = {"Sec-Fetch-Site": "same-origin", "Referer": self.origin + self.prefix + "/"}
        else:
            headers = {"Sec-Fetch-Site": "none", "Sec-Fetch-Mode": "navigate"}
        if path.split("?", 1)[0] in ("/api/this-node", "/api/pairing", "/api/nodes/projects", "/api/nodes/workspaces"):
            headers["X-Lifeagent-Admin"] = "1"
        if path == "/api/events":
            headers["Accept"] = "text/event-stream"
            if last_event is not None:
                headers["Last-Event-ID"] = last_event
        if key:
            headers["Idempotency-Key"] = key
        if body is not None:
            headers["Origin"] = self.origin
            headers["Content-Type"] = "application/json"
        req = urllib.request.Request(self.origin + self.prefix + path,
                                     json.dumps(body).encode() if body is not None else None, headers)
        try:
            return http.open(req, timeout=15)
        except urllib.error.HTTPError as response:
            return response

    def api(self, path, body=None, *, key=None):
        with self.open("/api/" + path, body, key=key) as response:
            assert 200 <= response.code < 300, (path, response.code, response.read(180))
            data = response.read()
            return json.loads(data) if data else None

    def projects(self):
        return {n["name"]: [p["name"] for p in n["info"]["workspaces"]]
                for n in self.api("nodes") if n["online"]}

    def tasks(self):
        return {t["id"] for t in self.api("tasks?status=&limit=100&origin=manual&children=1") or []}

    def resources(self):
        # Resolve links like a browser. A relative icon or manifest under
        # /desk/<scope>/ would otherwise silently become an unavailable API.
        with self.open("/") as response:
            links = re.findall(r'(?:src|href)="([^"]+)"', response.read().decode())
        assert any(link.endswith(".js") for link in links) and any(link.endswith(".css") for link in links)
        for link in links:
            page = self.origin + self.prefix + "/"
            asset = urllib.parse.urljoin(page, link)
            assert asset.startswith(self.origin + "/"), "expected a local resource"
            req = urllib.request.Request(asset, headers={"Referer": page, "Sec-Fetch-Site": "same-origin"})
            with http.open(req, timeout=15) as response:
                assert response.headers.get_content_type() != "text/html" and response.read(1), link

    def deny(self, expected, path, body=None, *, unconfirmed=False):
        with self.open("/api/" + path, body) as response:
            assert response.code == expected, (path, response.code, response.read(180))
            if expected != 404:
                failure = json.load(response)
                assert failure["error"] and failure.get("unconfirmed", False) is unconfirmed

    def reject_panel(self, path, reason, **change):
        # Local panel errors are plain text. A busy executor or a bad
        # confirmation code must not count as a workspace-role rejection.
        with self.open("/api/" + path, change) as response:
            assert response.code == 400 and reason in response.read().decode(), (path, change["Op"], response.code, reason)

    @contextmanager
    def disconnect(self):
        with self.open("/api/events") as events:
            assert events.code == 200
            yield next(line[4:].strip().decode() for line in events if line.startswith(b"id: "))
            # Dropping the pairing may close a chunked response mid-frame.
            # A timeout here means the old page still has a live stream.
            try:
                assert len(events.read(2048)) < 2048, "old event stream did not end"
            except (ConnectionResetError, IncompleteRead):
                pass


class Desktop(Page):
    def __init__(self, root, binary, name, *, default_names=False, claude_cli=APPROVAL_CLI, history=False):
        # Fixture identity is fixed even when the embedded worker registers
        # under a different name on a second computer's workbench.
        self.root, self.machine, self.process = root / name, name, None
        self.name = "local" if default_names else name
        self.display = "Desk " + name if default_names else ""
        self.repo = self.root / "repo"
        self.repo.mkdir(parents=True)
        (self.repo / "machine").write_text(name)
        self.exe = self.root / ("moki.exe" if WINDOWS else "moki")
        shutil.copyfile(binary, self.exe)
        self.exe.chmod(0o700)
        self.env = dict(HOME=str(self.root), PATH=str(self.root), TMPDIR=str(self.root), LIFEAGENT_NO_OPEN="1")
        self.calls = self.root / "approval-calls"
        self.env.update(TEST_CALLS=str(self.calls), TEST_EXECUTOR=name)
        t3 = install_cli(self.root, "t3", T3)
        claude = install_cli(self.root, "claude", claude_cli)
        if WINDOWS:
            self.env.update({k: os.environ[k] for k in ("SystemRoot", "COMSPEC", "PATHEXT")})
            self.env.update(TEMP=str(self.root), TMP=str(self.root), USERPROFILE=str(self.root),
                            PATH=str(Path(shutil.which("node.exe")).parent), PYTHONUTF8="1")
        # No automatic networking, private listener or relay. A synthetic
        # public label can travel only on the paired loopback task link.
        data = self.root / "data"
        data.mkdir()
        if history:
            # These two CLIs have the same title and project name. Only the
            # existing isolated HOME of each test process contains this text.
            path = self.root / ".claude" / "projects" / "-sample"
            path.mkdir(parents=True)
            sid = str(uuid.uuid4())
            event = dict(type="user", entrypoint="cli", sessionId=sid, cwd=str(self.repo),
                         timestamp="2026-12-28T02:00:00Z", message=dict(content="find-body " + name))
            (path / (sid + ".jsonl")).write_text('{"type":"ai-title","aiTitle":"Sample"}\n' + json.dumps(event) + "\n")
        (data / "hub-pairing.json").write_text(json.dumps(dict(
            Seed=base64.b64encode(os.urandom(32)).decode(), Peers={}, LANHost="192.0.2.1",
            Hidden=not default_names or name == "primary", Display=self.display)))
        self.config = self.root / "config.yaml"
        self.config.write_text(f"""listen: 127.0.0.1:0
data_dir: data
push: {{disabled: true}}
node:
  enabled: true
  name: {self.name}
  outside: {{disabled: {str(not history).lower()}, control: false}}
  t3: {{enabled: true, path: {json.dumps(str(t3))}}}
  claude_code: {{enabled: true, path: {json.dumps(str(claude))}}}
  approval: {{auto_allow_tools: [], auto_allow_bash: [], timeout: 2m}}
  workspaces: [{{name: repo, path: {json.dumps(str(self.repo))}}}]
agents:
  - {{name: xiaoci, title: Moki, node: {self.name}, workspace: repo, runtime: t3}}
""")

    def start(self):
        assert self.process is None
        if hasattr(self, "origin"):
            # Keep saved addresses on both computers valid after a cold start.
            address = self.origin.removeprefix("http://")
            self.config.write_text(self.config.read_text().replace("127.0.0.1:0", address))
        self.process = LocalProcess([self.exe, "-config", self.config], cwd=self.root, env=self.env)
        wait(self.name + " startup", lambda: (self.root / "data/.hub-update/control").is_file())
        address = self.command("status")["address"]
        assert address.startswith("127.0.0.1:")
        if not hasattr(self, "origin"):
            super().__init__("http://" + address)
        assert self.origin == "http://" + address

    def command(self, operation):
        return json.loads(subprocess.check_output([self.exe, "hub", operation, "-config", self.config],
                                                  cwd=self.root, env=self.env, timeout=60))

    def upgrade(self, binary):
        before = self.command("status")
        candidate = self.root / "replacement"
        shutil.copyfile(binary, candidate)
        candidate.chmod(0o700)
        if WINDOWS:
            self.exe.rename(self.root / "previous.exe")
        candidate.replace(self.exe)
        after = self.command("upgrade")
        assert after["hub"]["pid"] != before["hub"]["pid"] and after["node"] == before["node"]
        return after["node"]["pid"]

    def stop(self):
        if self.process is not None:
            self.process.stop()
            self.process = None

    def save_pair(self, hub, *, rejection=None, **grant):
        invitation = hub.api("pairing", dict(Op="rotate"))["Code"]
        def request_pair():
            with self.open("/api/this-node", dict(Op="pair", Address=hub.origin, Code=invitation)) as response:
                if response.code == 400 and "请求频繁" in response.read().decode():
                    return None  # the same Hub just approved a different computer
                assert response.code == 200, response.code
                return json.load(response)["Requests"][0]
        ask = wait("pair request", request_pair)
        received = hub.api("pairing")["Requests"][0]
        approve = dict(Op="approve", ID=received["Key"], Code=ask["Verify"], **grant)
        if rejection:
            hub.reject_panel("pairing", rejection, **approve)
            approve["Workbench"] = False  # retry the same request without access
        hub.api("pairing", approve)
        known = self.api("this-node", dict(Op="confirm", ID=ask["Key"], Code=received["Verify"]))
        assert received["Name"] == known["Name"]
        if self.name == "local":
            assert known["Name"] == "node-" + known["ShortID"][:8]
            self.name = known["Name"]
        assert self.name == known["Name"] and self.name != hub.name
        assert any(p["ID"] == ask["ID"] for p in known["Peers"])
        return ask["ID"], received["ID"]

    def pair(self, hub, **grant):
        target, peer = self.save_pair(hub, **grant)
        self.joined_projects = {hub.name: ["repo"], self.name: ["repo"]}
        self.api("this-node", dict(Op="switch", ID=target, **grant))
        wait("both computers on the primary", lambda: hub.projects() == self.joined_projects)
        return target, peer

    def entry(self, expected):
        def state():
            result = self.api("desktop-workspace")
            return result if result["state"] == expected else None
        return wait(self.name + " " + expected, state)

    def shared(self, state="ready", *, projects=None):
        with self.open("/") as response:
            assert response.code == 307, ("second computer's original URL", response.code)
            path = response.headers["Location"]
        info = self.entry(state)
        assert re.fullmatch(r"/desk/[0-9a-f]{32}/#/today", path), "unexpected second computer redirect"
        assert path == "/desk/" + info["scope"] + "/#/today"
        page = Page(self.origin, path.split("/#")[0])
        with page.open("/") as response:
            assert response.code == 200 and b"<html" in response.read()
        if state == "ready":
            assert page.projects() == (self.joined_projects if projects is None else projects)
        return page

    def turns(self):
        return [json.loads(row)[-1] for row in (self.repo / "turns.jsonl").read_text().splitlines()]


PROJECTS = {"primary": ["repo"], "second": ["repo"]}


def request(node, prompt, runtime="t3"):
    return dict(node=node.name, workspace="repo", workspace_target=dict(path=str(node.repo), worktree=False),
                runtime=runtime, instruction=prompt)


def result(page, task, node, start, prompt):
    def finished():
        item = page.api("tasks/" + task)
        assert item["status"] not in ("failed", "cancelled"), (item["status"], item["error"])
        return item if item["status"] == "idle" and item["result"] == node.machine + ":" + prompt else None
    item = wait(prompt, finished)
    assert item["session_id"] == node.machine + "-" + start
    assert item["node"] == node.name and item["workspace"] == "repo" and item["runtime"] == "t3"
    assert Path(item["workdir"]).samefile(node.repo) and not item["pending_approvals"]


def submit(page, node, prompt, runtime="t3"):
    # Select from this page's own live list, with no guessed machine path.
    [selected] = [n["info"] for n in page.api("nodes") if n["online"] and n["name"] == node.name]
    [project] = selected["workspaces"]
    [tool] = [r for r in selected["runtimes"] if r["name"] == runtime and not r.get("error")]
    choice = dict(node=node.name, workspace=project["name"], runtime=tool["name"], instruction=prompt,
                  workspace_target=dict(path=project["path"], worktree=bool(project.get("worktree"))))
    assert choice == request(node, prompt, runtime)
    task = page.api("tasks", choice, key=prompt)["id"]
    if runtime == "t3":
        result(page, task, node, prompt, prompt)
    return task


def across(sender, receiver, node, first, followup):
    with receiver.open("/api/events") as events:
        assert events.code == 200 and events.headers.get_content_type() == "text/event-stream"
        task = submit(sender, node, first)
        end = time.monotonic() + 15
        for line in events:
            assert time.monotonic() < end, "task notification timed out"
            if line.startswith(b"data: ") and json.loads(line[6:]).get("source") == "tasks":
                break
        else:
            raise AssertionError("no task notification")
    assert task in receiver.tasks()
    result(receiver, task, node, first, first)
    path = "/api/tasks/" + task + "/input"
    with receiver.open(path, dict(text=followup), key=followup) as response:
        assert response.code == 204, (response.code, response.read(180))
    result(sender, task, node, first, followup)
    # A retry can come from another desktop after the first reply arrives.
    # It must acknowledge the same input, never enqueue another turn.
    with sender.open(path, dict(text=followup), key=followup) as response:
        assert response.code == 204 and response.headers.get("Idempotent-Replayed") == "true"
    with sender.open(path, dict(text="probe-different"), key=followup) as response:
        assert response.code == 409
        conflict = json.load(response)
        assert conflict["error"] and not conflict.get("unconfirmed")
    for page in (sender, receiver):
        result(page, task, node, first, followup)
        events = page.api("tasks/" + task + "/events")
        assert [e["payload"]["text"] for e in events if e["type"] == "result"] == [
            node.machine + ":" + first, node.machine + ":" + followup]
    return task


def computer(row, page, node):
    host = node.machine == "primary"
    # The named secondary explicitly hides publicity. Never substitute its
    # private hostname for a missing display name.
    label = node.display or (node.name if host else "")
    assert row.get("workspace_host", False) is host, ("workspace host", node.name)
    assert row.get("this_computer", False) is (page.origin == node.origin), ("this computer", node.name)
    assert row.get("display_name", "") == label, ("display name", node.name)


def computers(a, b, shared):
    for desktop in (a, b):
        panel = desktop.api("pairing")
        network = panel["Network"]
        assert not panel["Auto"] and not panel["Address"]
        assert not any(network.get(key) for key in ("Host", "Beacon", "TailBeacon", "TailAvailable"))
    assert b.entry("ready")["computerName"] == b.name
    for page in (a, shared):
        rows = {row["name"]: row for row in page.api("nodes") if row["online"]}
        assert set(rows) == {a.name, b.name}
        for node in (a, b):
            row = rows[node.name]
            computer(row, page, node)
            [project] = row["info"]["workspaces"]
            assert project["name"] == "repo" and Path(project["path"]).samefile(node.repo)


def pending(page, task, node=None):
    [item] = wait("approval", lambda: page.api("approvals?pending=1&task_id=" + task))
    if node is not None:
        assert item["task_id"] == task and item["node"] == node.name and item["workspace"] == "repo"
        computer(item, page, node)
    return "approvals/" + item["id"]


def assistant(a, b, shared):
    def receipt(page, key, expected=None):
        with page.open("/api/assistant/messages", dict(mode="receipt"), key=key) as response:
            if expected is None:
                assert response.code == 404 and json.load(response)["error"]
            else:
                assert response.code == 200 and response.headers.get("Idempotent-Replayed") == "true"
                assert json.load(response)["id"] == expected

    info = shared.api("assistant")
    assert info["agent_ready"] and info["runtime"] == "t3"
    request = dict(text="probe-topic", runtime=info["runtime"])
    receipt(shared, request["text"])  # must not reserve the key
    task = shared.api("assistant/messages", request, key=request["text"])["id"]
    result(a, task, a, "probe-topic", "probe-topic")
    receipt(a, request["text"], task)
    receipt(b, request["text"])  # same computer, different workbench
    assert a.api("assistant")["main"]["id"] == shared.api("assistant")["main"]["id"] == task
    more = dict(text="probe-more", runtime=info["runtime"], main_id=task)
    assert a.api("assistant/messages", more, key=more["text"])["id"] == task
    result(shared, task, a, "probe-topic", "probe-more")
    receipt(shared, more["text"], task)
    with shared.open("/api/assistant/messages", more, key=more["text"]) as response:
        assert response.code == 200 and response.headers.get("Idempotent-Replayed") == "true"
        assert json.load(response)["id"] == task
    new = dict(text="probe-fresh", runtime=info["runtime"], main_id=task, mode="new_topic")
    fresh = shared.api("assistant/messages", new, key=new["text"])["id"]
    assert fresh != task and a.api("assistant")["main"]["id"] == fresh
    result(a, fresh, a, "probe-fresh", "probe-fresh")
    # Looking up the previous topic must neither submit to nor replace the new one.
    receipt(shared, request["text"], task)
    assert shared.api("assistant")["main"]["id"] == fresh
    assert not b.api("assistant")["main"]
    return {task, fresh}


def decide(first, late, node, task, path, allow):
    assert pending(first, task, node) == pending(late, task, node) == path
    decision = first.api(path, dict(allow=allow))
    assert decision["status"] == ("allowed" if allow else "denied")
    with late.open("/api/" + path, dict(allow=not allow)) as response:
        assert response.code == 409
        assert json.load(response)["approval"]["status"] == decision["status"]
    for page in (first, late):
        wait("approval result", lambda: page.api("tasks/" + task)["status"] == "idle")
        item = page.api("tasks/" + task)
        assert item["result"] == node.machine + (":allow" if allow else ":deny")
        assert item["node"] == node.name and Path(item["workdir"]).samefile(node.repo)
    assert node.calls.read_text().splitlines() == [task]


@contextmanager
def installations(binary, *, default_names=False, third=False, claude_cli=APPROVAL_CLI, history=False):
    with tempfile.TemporaryDirectory() as tmp, ExitStack() as cleanup:
        names = ("primary", "second", "third") if third else ("primary", "second")
        desktops = [Desktop(Path(tmp).resolve(), binary, name, default_names=default_names, claude_cli=claude_cli, history=history)
                    for name in names]
        for desktop in desktops:
            cleanup.callback(desktop.stop)
            desktop.start()
        yield tuple(desktops)


def disk_workspaces(binary):
    with installations(binary) as (host, laptop):
        laptop.pair(host, Workbench=True)
        shared = laptop.shared()
        expected = {d.name: ["repo", "disk"] for d in (host, laptop)}
        assert all(row.get("project_disks") for row in shared.api("nodes") if row["online"])
        for computer in (laptop, host):
            endpoint = "nodes/projects"
            read = endpoint + ("?local_browse=1" if computer is laptop else "")
            q = dict(node=computer.name, action="browse", disk=True)
            project = computer.root / "disk project"
            project.mkdir()
            (project / "machine").write_text(computer.machine)
            roots = shared.api(read, q)
            [home] = [f for f in roots["folders"] if f.get("home")]
            assert roots["disk"] and home["browse_only"] and Path(home["path"]).samefile(computer.root)
            children = shared.api(read, dict(q, path=home["path"]))
            [item] = [f for f in children["folders"] if f["name"] == project.name]
            assert Path(item["path"]).samefile(project)
            shared.deny(409, read, dict(q, path=str(project / "missing")))
            selected = shared.api(read, dict(q, path=item["path"]))
            assert selected["parent"] == home["path"] and selected["disk"]
            change = dict(q, action="bind", name="disk", path=selected["path"])
            for _ in range(2):
                status = shared.api(endpoint, change)
                assert status["name"] == computer.name and status["project_disks"]
                assert [w["path"] for w in status["info"]["workspaces"] if w["name"] == "disk"] == [str(project)]
            choice = dict(node=computer.name, workspace="disk", runtime="t3", instruction="probe-disk",
                          workspace_target=dict(path=selected["path"], worktree=False))
            task = shared.api("tasks", choice, key="disk-" + computer.name)["id"]
            def finished():
                result = host.api("tasks/" + task)
                assert result["status"] not in ("failed", "cancelled"), result.get("error")
                return result if result["status"] == "idle" else None
            item = wait("disk turn", finished)
            assert Path(item["workdir"]).samefile(project) and item["result"] == computer.machine + ":probe-disk"
            shared.api("tasks/" + task + "/input", dict(text="probe-again"))
            wait("disk continuation", lambda: host.api("tasks/" + task)["result"] == computer.machine + ":probe-again")
            assert host.api("tasks/" + task)["session_id"] == item["session_id"]
        assert host.projects() == expected
        laptop.stop()
        laptop.start()
        wait("disk workspace restored after reconnect", lambda: host.projects() == expected)
        assert laptop.shared(projects=expected).projects() == expected
        print("PASS: shared disk picker, both desktops, same project names, retry, T3 continuation and restart")


def steer_during_upgrade(binary):
    with installations(binary, claude_cli=LIVE_CLI) as (primary, second):
        second.pair(primary, Workbench=True)
        shared = second.shared()
        task = submit(shared, second, "probe-initial", "claude-code")
        path = "tasks/" + task
        action = "/api/" + path + "/action"

        def ticket():
            return primary.api(path)["controls"].get("ticket")

        current = wait("paired live input", ticket)
        assert shared.api(path)["controls"]["ticket"] == current
        primary.upgrade(binary)
        wait("rejoin after Hub upgrade", lambda: primary.projects() == second.joined_projects)
        assert second.shared().prefix == shared.prefix
        assert wait("surviving turn", ticket) == current

        # Lose the response, then check from both ends after the turn ends.
        body = dict(mode="steer", ticket=current, text="probe-correction")
        shared.open(action, body, key="correction").close()
        wait("correction received", lambda: primary.api(path)["status"] == "idle")
        assert not ticket()
        for page in (primary, shared):
            with page.open(action, dict(mode="steer-receipt"), key="correction") as receipt:
                assert receipt.code == 204 and receipt.headers["Idempotent-Replayed"] == "true"
            assert page.api(path)["result"] == "received:probe-correction"
        with primary.open(action, body, key="later") as stale:
            assert stale.code == 409
        assert (second.repo / "steered").read_text().splitlines() == ["probe-correction"]
        assert not (primary.repo / "steered").exists() and not second.tasks()
        print("PASS: original paired turn across Hub upgrade, two receipt checks, stale input refused")


def withdraw_during_restart(primary, shared, executor, task):
    """Keep the second worker running while the primary recovers the queue."""
    path = "tasks/" + task
    action = path + "/action"
    key = "probe-withdraw"
    lookup = dict(mode="withdraw-receipt")
    saved = dict(mode="withdraw-saved")
    before = executor.turns()
    shared.api(path + "/input", dict(text="probe-hold"), key="probe-hold")
    try:
        wait("remote worker running", lambda: executor.turns()[-1] == "probe-hold")
        turn = primary.api(path)["turn_at"]
        primary.api(action, dict(mode="queue", text="probe-withdrawn", turn_at=turn), key="probe-queue")
        controls = shared.api(path)["controls"]
        assert controls["withdraw_receipt"] and controls["pending"]["text"] == "probe-withdrawn"
        ticket = controls["pending"]["id"]

        # Ignore the response. Recovery must work using just the original operation ID.
        request = dict(mode="withdraw", ticket=ticket, recover=True)
        shared.open("/api/" + action, request, key=key).close()
        assert not primary.api(path)["controls"].get("pending")
        primary.api(action, dict(mode="queue", text="probe-later", turn_at=turn), key="probe-replacement")
        replacement = primary.api(path)["controls"]["pending"]
        assert replacement["id"] != ticket and replacement["text"] == "probe-later"
        primary.stop()
        assert executor.shared("offline").prefix == shared.prefix
        primary.start()
        wait("connected after withdrawal", lambda: primary.projects() == executor.joined_projects)
        assert executor.shared().prefix == shared.prefix
        assert shared.api(path)["controls"]["pending"] == replacement
        for _ in range(2):
            assert shared.api(action, lookup, key=key) == {"text": "probe-withdrawn"}
        shared.api(action, saved, key=key)
        with shared.open("/api/" + action, lookup, key=key) as response:
            assert response.code == 404
        assert primary.api(path)["controls"]["pending"] == replacement
    finally:
        (executor.repo / "release").touch()
    for page in (primary, shared):
        result(page, task, executor, "probe-ab", "probe-later")
        assert not page.api(path)["controls"].get("pending")
    assert executor.turns() == before + ["probe-hold", "probe-later"]
    print("PASS: lost withdrawal reply, primary restart, same receipt, original worker delivered replacement once")


def check(binary):
    with installations(binary) as (a, b):
        private = submit(b, b, "probe-private")
        original = submit(a, a, "probe-original")
        target, peer = b.pair(a, Workbench=True)
        b.entry("ready")
        assert b.shared().tasks() == {original}
        b.stop()
        wait("second computer offline", lambda: a.projects() == {a.name: ["repo"]})
        # A saved pairing is intentionally not an active executor. Reopening
        # the primary must not turn "asleep" into "never connected".
        def offline_computer():
            [sleeping] = [n for n in a.api("nodes") if n["name"] == b.name]
            assert sleeping["paired"] and not sleeping["online"]
            assert not any(sleeping.get(k) for k in ("info", "project_tools", "workspace_access", "project_access"))
            return sleeping
        assert offline_computer()["last_seen"]
        a.stop()
        a.start()
        wait("primary reopens without laptop", lambda: a.projects() == {a.name: ["repo"]})
        assert "last_seen" not in offline_computer()
        offline_quota = [row for row in a.api("usage/quota") if row["node"] == b.name]
        assert offline_quota == [dict(node=b.name, status="offline")], offline_quota
        assert a.tasks() == {original}
        print("PASS: sleeping paired computer survives primary restart without fake projects or online status")
        b.start()
        wait("both computers after reopening", lambda: a.projects() == PROJECTS)
        [resumed] = [n for n in a.api("nodes") if n["name"] == b.name]
        assert resumed["paired"] and resumed["online"] and resumed["info"]["workspaces"]
        online_quota = [row for row in a.api("usage/quota") if row["node"] == b.name]
        assert online_quota and all(row["status"] != "offline" for row in online_quota)
        other = b.shared()
        computers(a, b, other)
        other.resources()
        assert other.tasks() == a.tasks() == {original} and b.tasks() == {private}
        assert b.api("this-node")["Active"] == target
        for path in ("this-node", "pairing", "desktop-workspace"):
            other.deny(404, path)
        for node in (a, b):
            roots = other.api("nodes/projects", dict(node=node.name, action="browse"))
            assert any(f["path"] == str(node.repo) for f in roots["folders"])
        other.deny(403, "nodes/workspaces", dict(node=a.name, action="inspect", path=str(a.repo), worktree=False))
        with b.open("/?local=1") as response:
            assert response.code == 200
        print("PASS: second desktop reopens the shared workbench, local history and settings stay separate")

        feed = "task-feed?sync=1"
        first = other.api(feed)
        assert [row["id"] for row in first["items"]] == [original]
        assert not ({"result", "instruction", "controls"} & first["items"][0].keys())
        since = feed + "&cursor=" + first["cursor"]
        with other.open("/api/" + since) as unchanged:
            assert unchanged.code == 204 and not unchanged.read()
        ab = across(a, other, b, "probe-ab", "probe-abnext")
        delta = other.api(since)
        assert delta["base"] == first["cursor"] and [0, 1] in delta["items"]
        [changed] = [item for item in delta["items"] if isinstance(item, dict)]
        assert changed["id"] == ab and changed["result_preview"].endswith("probe-abnext")
        ba = across(other, a, a, "probe-ba", "probe-banext")
        assert a.tasks() == other.tasks() == {original, ab, ba}
        assert {row["id"] for row in other.api(feed)["items"]} == {original, ab, ba}
        print("PASS: task summaries, empty response and one-row delta through both desktop proxies")
        print("PASS: same-name projects, both directions, live events, replies and same-thread follow-up (T3 fixture)")

        # Keep the URL from the first tab, not a freshly looked up destination.
        # Neither a temporary outage nor a permanent revocation may write to B.
        with other.disconnect() as cursor:
            a.stop()
        assert b.shared("offline").prefix == other.prefix
        other.deny(503, "tasks")
        other.deny(503, since)
        other.deny(502, "tasks", request(b, "probe-offline"), unconfirmed=True)
        other.deny(502, "tasks/" + ab + "/input", dict(text="probe-offline"), unconfirmed=True)
        assert b.tasks() == {private}
        a.start()
        b.entry("ready")
        wait("reconnect", lambda: a.projects() == PROJECTS)
        assert b.shared().prefix == other.prefix
        assert other.tasks() == {original, ab, ba}
        recovered = other.api(since)
        assert "base" not in recovered and {row["id"] for row in recovered["items"]} == {original, ab, ba}
        assert other.api("tasks", request(a, "probe-ba"), key="probe-ba")["id"] == ba
        result(other, ba, a, "probe-ba", "probe-banext")
        other.api("tasks/" + ab + "/input", dict(text="probe-return"))
        result(a, ab, b, "probe-ab", "probe-return")
        with other.open("/api/events", last_event=cursor) as events:
            assert events.code == 200
            assert next(line for line in events if line.startswith(b"event: ")) == b"event: changed\n"
        print("PASS: primary offline, same entry recovers, no duplicate first turn, original session continues")

        withdraw_during_restart(a, other, b, ab)
        one = submit(a, a, "probe-deny", "claude-code")
        decision = pending(other, one)
        with other.disconnect():
            a.api("pairing", dict(Op="workbench", ID=peer, Workbench=False))
        assert b.shared("needs_access").prefix == other.prefix
        other.deny(403, "tasks")
        other.deny(403, since)
        other.deny(403, "tasks", request(b, "probe-disabled"))
        other.deny(403, decision, dict(allow=True))
        assert pending(a, one) == decision
        assert a.projects() == PROJECTS
        a.api("pairing", dict(Op="workbench", ID=peer, Workbench=True))
        b.entry("ready")
        other = b.shared()
        decide(other, a, a, one, decision, False)
        two = submit(other, b, "probe-allow", "claude-code")
        decision = pending(a, two)
        # The worker is busy. A switch must leave this same approval reachable.
        with b.open("/api/this-node", dict(Op="switch", ID="local")) as response:
            assert response.code == 400 and response.read().strip()
        assert b.shared().prefix == other.prefix
        decide(a, other, b, two, decision, True)
        all_shared = {original, ab, ba, one, two}
        assert other.tasks() == a.tasks() == all_shared
        print("PASS: same pending approval after access is restored, first decision wins on both desktops (Claude fixture)")

        with other.disconnect():
            b.api("this-node", dict(Op="switch", ID="local"))
        b.entry("local")
        wait("original executor restored", lambda: b.projects() == {b.name: ["repo"]})
        other.deny(409, "tasks", request(b, "probe-oldtab"))
        assert b.tasks() == {private}
        result(b, private, b, "probe-private", "probe-private")
        print("PASS: sharing grant independent of execution, stale tab blocked, old local history restored")

        # The advanced mode explicitly keeps the local workbench after sending
        # its worker to A. The same machines remain available at the primary.
        b.api("this-node", dict(Op="switch", ID=target, TasksOnly=True))
        wait("execution only", lambda: a.projects() == PROJECTS)
        assert b.api("desktop-workspace")["tasksOnly"]
        with b.open("/") as response:
            assert response.code == 200
        assert b.tasks() == {private}
        b.api("this-node", dict(Op="switch", ID="local"))
        a.api("pairing", dict(Op="revoke", ID=peer))
        wait("revoked computer disappears", lambda: all(n["name"] != b.name for n in a.api("nodes")))
        b.api("this-node", dict(Op="forget", ID=target))
        _, peer = b.pair(a)  # older panels grant execution only
        b.entry("needs_access")
        other.deny(403, "tasks")
        assert b.tasks() == {private}
        a.api("pairing", dict(Op="workbench", ID=peer, Workbench=True))
        b.entry("ready")
        shared = b.shared()
        assert shared.tasks() == all_shared
        all_shared |= assistant(a, b, shared)
        assert a.tasks() == shared.tasks() == all_shared
        print("PASS: Moki topic, follow-up, receipt lookup after topic change, private assistant separate (T3 fixture)")
        with shared.disconnect():
            a.api("pairing", dict(Op="revoke", ID=peer))
        assert b.shared("revoked").prefix == shared.prefix
        shared.deny(403, "tasks")
        shared.deny(403, "tasks", request(b, "probe-revoked"))
        shared.deny(403, "tasks/" + ab + "/input", dict(text="probe-revoked"))
        assert b.tasks() == {private} and a.tasks() == all_shared
        assert a.turns() == ["probe-original", "probe-ba", "probe-banext", "probe-topic", "probe-more", "probe-fresh"]
        assert b.turns() == ["probe-private", "probe-ab", "probe-abnext", "probe-return", "probe-hold", "probe-later"]
        print("PASS: explicit execution-only mode, old pairing, opt-in, revocation and exact process call counts")


def defaults(binary):
    with installations(binary, default_names=True) as (a, b):
        assert a.projects() == b.projects() == {"local": ["repo"]}
        b.pair(a, Workbench=True)
        shared = b.shared()
        computers(a, b, shared)
        # Send the same tool request in both directions. The task and
        # approval must identify the actual project, even from the other UI.
        ab = submit(a, b, "probe-ab", "claude-code")
        ba = submit(shared, a, "probe-ba", "claude-code")
        left = pending(shared, ab, b)
        right = pending(a, ba, a)
        assert left != right
        decide(shared, a, b, ab, left, True)
        decide(a, shared, a, ba, right, False)
        assert a.tasks() == shared.tasks() == {ab, ba} and not b.tasks()
        print("PASS: two local defaults, automatic registration, computer labels, both approval targets and directories (Claude fixture)")


def dialogue_sources(binary):
    with installations(binary, default_names=True, history=True) as (a, b):
        b.pair(a, Workbench=True)
        shared = b.shared()
        computers(a, b, shared)
        first = submit(shared, a, "probe-primary")
        second = submit(a, b, "probe-second")

        def listed():
            rows = a.api("outside") or []
            return {row["node"]: row["id"] for row in rows if row["id"].startswith("claude:")}

        wait("both isolated histories", lambda: set(listed()) == {a.name, b.name})
        ids = listed()

        def search(page, node):
            path = "outside/" + node.name + "/search"
            [hit] = page.api(path, dict(query="find-body"))["hits"]
            assert hit["id"] == ids[node.name] and node.machine in hit["suffix"]
            original = page.api("outside/" + node.name + "/" + hit["id"] + "/events")
            assert any(event["seq"] == hit["seq"] for event in original)

        def change_label(page, action, label):
            # Listen before the change. An open workbench must notice a
            # probe even when neither a task nor the execution link changed.
            with page.open("/api/events") as events:
                b.api("pairing", action)
                b.api("this-node", dict(Op="check"))
                end = time.monotonic() + 15
                for line in events:
                    assert time.monotonic() < end, "computer label notification timed out"
                    if line.startswith(b"data: ") and json.loads(line[6:]).get("source") == "nodes":
                        [row] = [n for n in page.api("nodes") if n["name"] == b.name]
                        if row["online"] and row.get("display_name", "") == label:
                            break
                else:
                    raise AssertionError("missing computer label update")
            search(page, b)
            assert {row["node"] for row in page.api("usage/quota")} == {a.name, b.name}

        for page in (a, shared):
            for node in (a, b):
                search(page, node)
            found = page.api("tasks/search", dict(query="probe-"))["hits"]
            assert {(hit["id"], hit["node"]) for hit in found} == {(first, a.name), (second, b.name)}
            usage = page.api("usage")["rows"]
            assert {(row["node"], row["workspace"]) for row in usage} == {(a.name, "repo"), (b.name, "repo")}
            assert {row["node"] for row in page.api("usage/quota")} == {a.name, b.name}
        change_label(a, dict(Op="display", Display="Study"), "Study")
        change_label(shared, dict(Op="hide-nearby"), "")
        b.stop()
        wait("second computer disconnected", lambda: a.projects() == {a.name: ["repo"]})
        with a.open("/api/outside/" + b.name + "/search", dict(query="find-body")) as response:
            assert response.code == 409
        search(a, a)
        b.start()
        wait("original history reconnected", lambda: a.projects() == b.joined_projects and listed() == ids)
        [hidden] = [n for n in a.api("nodes") if n["name"] == b.name]
        assert not hidden.get("display_name")
        change_label(a, dict(Op="show-nearby"), "Study")
        search(b.shared(), b)
        print("PASS: two project sources, body matches and usage preserve the original computer across a restart")


def three_desktops(binary):
    secondary = "这台电脑已经加入其他工作台"
    wrong_target = "选中的电脑已经加入其他工作台"
    in_use = "其他电脑已获准访问本机工作台"
    with installations(binary, third=True) as (a, b, c):
        original = submit(a, a, "probe-original")
        private = submit(c, c, "probe-private")
        ba, _ = b.pair(a, Workbench=True)
        page = b.shared()
        assert a.entry("local")["hostsDesktops"]

        def wrong_join(client):
            target, peer = client.save_pair(b, Workbench=True, rejection=secondary)
            b.reject_panel("pairing", secondary, Op="workbench", ID=peer, Workbench=True)
            assert not b.entry("ready").get("hostsDesktops")
            client.reject_panel("this-node", wrong_target, Op="switch", ID=target, Workbench=True)
            assert client.api("this-node")["Active"] == "local"
            with client.open("/") as root:
                assert root.code == 200
            return target, peer

        # C may save a pairing with B but must not open B's separate history.
        cb, peer_c = wrong_join(c)
        c.api("this-node", dict(Op="switch", ID=cb, TasksOnly=True))
        wait("only C executing for B", lambda: b.projects() == {c.name: ["repo"]})
        c.reject_panel("this-node", wrong_target, Op="switch", ID=cb, TasksOnly=False)
        assert c.entry("needs_access")["tasksOnly"] and c.tasks() == {private}
        with c.open("/") as root:
            assert root.code == 200
        delegated = submit(b, c, "probe-only")
        assert delegated not in page.tasks() and delegated not in c.tasks()
        c.api("this-node", dict(Op="switch", ID="local"))
        wait("C back on its own workbench", lambda: c.projects() == {c.name: ["repo"]})
        c.api("tasks/" + private + "/input", dict(text="probe-privateagain"))
        result(c, private, c, "probe-private", "probe-privateagain")

        # A joining its own secondary used to leave both computers on
        # different workbenches, each with only one reachable executor.
        wrong_join(a)
        assert b.shared().prefix == page.prefix and a.tasks() == page.tasks() == {original}
        page.api("tasks/" + original + "/input", dict(text="probe-stillhere"))
        result(a, original, a, "probe-original", "probe-stillhere")
        print("PASS: reciprocal and third-computer joins blocked, explicit tasks-only still runs, original sessions continue")

        # Reverse the order. C now legitimately uses B. Even an asleep C
        # must not lose its host until the owner explicitly withdraws access.
        b.api("this-node", dict(Op="switch", ID="local"))
        wait("B local", lambda: b.projects() == {b.name: ["repo"]})
        b.api("pairing", dict(Op="workbench", ID=peer_c, Workbench=True))
        assert b.entry("local")["hostsDesktops"]
        c.api("this-node", dict(Op="switch", ID=cb, Workbench=True))
        bc = {b.name: ["repo"], c.name: ["repo"]}
        wait("C joined B", lambda: b.projects() == bc)
        old = c.shared(projects=bc)
        thread = submit(old, b, "probe-before")
        b.reject_panel("this-node", in_use, Op="switch", ID=ba, Workbench=True)
        c.stop()
        wait("C asleep", lambda: b.projects() == {b.name: ["repo"]})
        assert b.entry("local")["hostsDesktops"]
        b.reject_panel("this-node", in_use, Op="switch", ID=ba)
        c.start()
        wait("C awake", lambda: b.projects() == bc)
        assert c.shared(projects=bc).prefix == old.prefix
        old.api("tasks/" + thread + "/input", dict(text="probe-after"))
        result(b, thread, b, "probe-before", "probe-after")
        b.api("pairing", dict(Op="workbench", ID=peer_c, Workbench=False))
        assert not b.entry("local").get("hostsDesktops")
        old.deny(403, "tasks")
        b.api("this-node", dict(Op="switch", ID=ba, Workbench=True))
        wait("B returned to A", lambda: a.projects() == PROJECTS)

        # Saving an execution-only pairing must not silently move C's
        # worker away from its own conversations on a failed normal join.
        c.api("this-node", dict(Op="switch", ID="local"))
        wait("C back on its own workbench", lambda: c.projects() == {c.name: ["repo"]})
        ca, peer = c.save_pair(a, Workbench=False)
        join = dict(Op="switch", ID=ca, Workbench=True, TasksOnly=False)
        c.reject_panel("this-node", "选中的电脑还未允许访问工作台", **join)
        assert c.entry("local") and c.tasks() == {private} and a.projects() == PROJECTS
        c.api("tasks/" + private + "/input", dict(text="probe-notmoved"))
        result(c, private, c, "probe-private", "probe-notmoved")
        a.api("pairing", dict(Op="workbench", ID=peer, Workbench=True))
        c.api("this-node", join)
        all_projects = {**PROJECTS, c.name: ["repo"]}
        wait("all three on A", lambda: a.projects() == all_projects)
        left, right = b.shared(projects=all_projects), c.shared(projects=all_projects)
        assert a.tasks() == left.tasks() == right.tasks() == {original}
        right.api("tasks/" + original + "/input", dict(text="probe-all"))
        result(left, original, a, "probe-original", "probe-all")
        remote = across(left, right, c, "probe-third", "probe-thirdnext")
        result(a, remote, c, "probe-third", "probe-thirdnext")
        assert a.tasks() == left.tasks() == right.tasks() == {original, remote}
        assert b.tasks() == {thread, delegated} and c.tasks() == {private}
        print("PASS: dependent desktop protected online and asleep, no transfer before grant, then all three share A and dispatch to C (T3 fixture)")


def migration(previous, binary):
    # Start with two copies of the old executable, never its installation
    # directory, user configuration or saved credentials.
    with installations(previous, default_names=True) as (a, b):
        assert a.projects() == b.projects() == {"local": ["repo"]}
        private = submit(b, b, "probe-private")
        original = submit(a, a, "probe-original")
        target, peer = b.pair(a)
        with b.open("/") as response:
            assert response.code == 200
        task = submit(a, b, "probe-pending", "claude-code")
        decision = pending(a, task)

        # Hot upgrades leave the resident node serving an old panel protocol.
        # It must point to the right computer to restart, even with work in flight.
        host = b.upgrade(binary)
        page = b.shared("unsupported")
        info = b.entry("unsupported")
        assert info["restartLocal"] and info["computerName"] == b.name
        assert b.command("upgrade-node")["host_pid"] == host
        assert b.entry("unsupported")["restartLocal"] and b.tasks() == {private}
        assert pending(a, task) == decision
        a.api(decision, dict(allow=False))
        wait("old worker completes", lambda: a.api("tasks/" + task)["status"] == "idle")
        assert a.api("tasks/" + task)["result"] == b.machine + ":deny"
        assert b.calls.read_text().splitlines() == [task]
        b.stop()
        wait("old worker stopped", lambda: a.projects() == {a.name: ["repo"]})
        b.start()
        wait("second desktop restored", lambda: a.projects() == b.joined_projects)
        assert not b.entry("unsupported").get("restartLocal")  # now A needs updating

        # The new client cannot join a pre-sharing host. Preserve the
        # original unflagged switch for earlier execution-only clients.
        b.api("this-node", dict(Op="switch", ID="local"))
        wait("old pairing local again", lambda: b.projects() == {"local": ["repo"]})
        b.reject_panel("this-node", "选中的电脑还不支持共享工作台", Op="switch", ID=target, Workbench=True)
        assert b.entry("local") and b.tasks() == {private}
        b.api("this-node", dict(Op="switch", ID=target))
        wait("legacy task link", lambda: a.projects() == b.joined_projects)
        assert b.shared("unsupported").prefix == page.prefix

        a.upgrade(binary)
        wait("both desktops updated", lambda: a.projects() == b.joined_projects)
        assert b.shared("needs_access").prefix == page.prefix
        a.api("pairing", dict(Op="workbench", ID=peer, Workbench=True))
        assert b.shared().prefix == page.prefix and page.tasks() == {original, task}
        computers(a, b, page)
        page.api("tasks/" + original + "/input", dict(text="probe-next"))
        result(a, original, a, "probe-original", "probe-next")
        across(a, page, b, "probe-after", "probe-afternext")
        assert b.tasks() == {private}
        print("PASS: two local defaults before sharing, hot upgrades, pending approval, cold restart, restored roles and same-session access")


if __name__ == "__main__":
    if os.environ.get("GITHUB_ACTIONS") or not __debug__:
        sys.exit("Use a local Python interpreter with assertions enabled.")
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", nargs="?", type=Path, default=Path("bin/lifeagent"))
    parser.add_argument("--upgrade-from", type=Path, metavar="OLD_BINARY")
    args = parser.parse_args()
    disk_workspaces(args.binary)
    check(args.binary)
    steer_during_upgrade(args.binary)
    defaults(args.binary)
    dialogue_sources(args.binary)
    three_desktops(args.binary)
    if args.upgrade_from:
        migration(args.upgrade_from, args.binary)
