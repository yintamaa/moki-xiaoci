"""Exercise a fresh disposable local emulator through Android UI Automator."""
import atexit
import json
import os
import re
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request


serial = os.environ.get("MOKI_EMULATOR_SERIAL", "")
if not re.fullmatch(r"emulator-[0-9]+", serial):
    sys.exit("Use the temporary emulator created by make test-local")


def adb(*args):
    # An input failure can echo the command (including a pairing invitation).
    stderr = subprocess.PIPE if args[:3] == ("shell", "input", "text") else None
    # A cold package manager may take longer than a normal UI action.
    # Wait for the original install. Reissuing it can change the app state.
    timeout = 180 if args[:1] == ("install",) else 30
    return subprocess.check_output(["adb", "-s", serial, *args], timeout=timeout, stderr=stderr).decode("utf-8", "replace")


def shell(*args):
    return adb("shell", *args)


def snapshot(stream):
    stream.write(b"\x01")
    stream.flush()
    header = stream.read(4)
    if len(header) != 4:
        raise ConnectionError("UI reader disconnected")
    size = int.from_bytes(header, "big")
    if not 0 < size <= 16 * 1024 * 1024:
        raise ConnectionError("Invalid UI snapshot or disconnected test device")
    data = stream.read(size)
    if len(data) != size:
        raise ConnectionError("Incomplete UI snapshot")
    return json.loads(data)


def start_reader():
    name = os.environ["MOKI_LOCAL_DEVICE"]
    adb("install", "-t", os.path.join(os.environ["RUNNER_TEMP"], "snapshot/snapshot.apk"))
    proc = subprocess.Popen(["adb", "-s", serial, "shell", "am", "instrument", "-w",
                             "-e", "name", name, "local.moki.snapshot/.Snapshot"])
    atexit.register(proc.terminate)
    port = int(adb("forward", "tcp:0", "localabstract:" + name))
    atexit.register(adb, "forward", "--remove", f"tcp:{port}")
    deadline = time.monotonic() + 60
    while True:
        if proc.poll() is not None:
            raise RuntimeError("UI reader exited during startup")
        try:
            with socket.create_connection(("127.0.0.1", port), timeout=8) as conn:
                stream = conn.makefile("rwb")
                try:
                    snapshot(stream)
                    # Loading the first WebView can stall accessibility on a
                    # busy emulator. A timed-out makefile cannot be read again.
                    conn.settimeout(30)
                    atexit.register(stream.close)
                    return stream
                except Exception:
                    stream.close()
                    raise
        except OSError:
            if time.monotonic() >= deadline:
                raise
            time.sleep(0.15)


def find(label, tap=False, match="exact", clickable=False, bounds=False, timeout=45, alongside=None, occurrence=0, boot=False,
         tap_fraction=0.5):
    alternatives = label if isinstance(label, tuple) else (label,)
    end = time.monotonic() + timeout
    report = time.monotonic() + 5
    labels = []
    previous = None
    while time.monotonic() < end:
        if time.monotonic() >= report:
            print(f"Waiting for {label!r}, {end - time.monotonic():.0f}s remaining", flush=True)
            report = time.monotonic() + 10
        nodes = snapshot(reader)
        # A cold, CPU-constrained AVD can leave Android's System UI dialog
        # above the first screen. Never dismiss an app failure, close a
        # process, or repeat the action if the system stays unresponsive.
        if boot and any(n.get("resource-id") == "android:id/alertTitle" and
                        n.get("text") == "System UI isn't responding" for n in nodes):
            wait = next((n for n in nodes if n.get("resource-id") == "android:id/aerr_wait" and can_tap(n, "Wait")), None)
            if wait:
                target = ("system-ui-wait", wait["bounds"])
                if previous == target:
                    left, top, right, bottom = map(int, re.findall(r"-?\d+", wait["bounds"]))
                    shell("input", "tap", str((left + right) // 2), str((top + bottom) // 2))
                    print("Waited once for Android System UI during cold boot", flush=True)
                    boot = False
                previous = target
                time.sleep(0.25)
                continue
        labels = []
        skip = occurrence
        for node in nodes:
            values = [node.get("text", ""), node.get("content-desc", ""), node.get("resource-id", ""), node.get("class", "")]
            labels.extend(v for v in values if v)
            if not any((name in v if match == "contains" else name == v) for name in alternatives for v in values):
                continue
            if clickable and (node.get("clickable") != "true" or tap and node.get("enabled") != "true"):
                continue
            if skip:
                skip -= 1
                continue
            if tap:
                left, top, right, bottom = map(int, re.findall(r"-?\d+", node["bounds"]))
                if left >= right or top >= bottom:
                    continue
                # Opening the IME or a bottom sheet can move a WebView control
                # between the accessibility snapshot and the actual tap.
                target = (values, node["bounds"])
                if target != previous:
                    previous = target
                    break
                # Check both native actions in the snapshot used for the tap.
                # A later dump might already show the connected workspace.
                if alongside:
                    if not can_tap(node, label):
                        raise RuntimeError(f"{label!r} is not enabled for taps")
                    if not any(can_tap(n, alongside) for n in nodes):
                        raise RuntimeError(f"{alongside!r} is unavailable while tapping {label!r}")
                shell("input", "tap", str(left + int((right - left) * tap_fraction)), str((top + bottom) // 2))
            print("Checked", label, flush=True)
            return node.get("bounds" if bounds else "text")
        else:
            previous = None
        time.sleep(0.25 if previous else 0.12)
    # Never copy an invitation or the confirmation digits into the test log.
    if "android:id/edit" in labels or "取消配对" in labels:
        raise RuntimeError(f"Missing {label!r} on the pairing screen")
    # Include the editor and any inline errors above the navigation bar.
    visible = [value for value in labels if not value.startswith("android.widget.") and value != "android.view.View"]
    raise RuntimeError(f"Missing {label!r} on test emulator. Last visible controls: {visible[-24:]}")


def can_tap(node, name):
    if node.get("text") != name or node.get("enabled") != "true" or node.get("clickable") != "true":
        return False
    left, top, right, bottom = map(int, re.findall(r"-?\d+", node["bounds"]))
    return left < right and top < bottom


def invitation_matches(nodes, code):
    return bool(code) and any(n.get("resource-id") == "android:id/edit" and n.get("text") == code for n in nodes)


def enter_invitation(code):
    find("android:id/edit", tap=True)
    try:
        shell("input", "text", code)
    except (subprocess.SubprocessError, OSError):
        # The exception from adb includes its entire command line.
        raise RuntimeError("Could not type the simulator invitation") from None
    # A busy emulator can take several seconds to publish the next accessibility
    # snapshot. Keep waiting for an exact match without typing the code again.
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        if invitation_matches(snapshot(reader), code):
            print("Checked simulator invitation input", flush=True)
            shell("input", "keyevent", "KEYCODE_ENTER")
            return
        time.sleep(0.12)
    raise RuntimeError("Simulator invitation input did not match before submission")


def wait_for_pairing(code):
    retried = progress = False
    button = None
    retry_at = None
    deadline = time.monotonic() + 45
    while time.monotonic() < deadline:
        nodes = snapshot(reader)
        labels = [n.get(key, "") for n in nodes for key in ("text", "content-desc")]
        if any("运行概览" in label for label in labels):
            print("Checked 运行概览", flush=True)
            return
        for prefix in ("配对码错误或已过期", "尝试过于频繁", "无法核实工作台身份",
                       "请确认电脑使用支持配对的新版工作台", "请核对 12 位配对码", "等待已超时",
                       "电脑已取消或配对已过期", "授权已失效"):
            if any(label.startswith(prefix) for label in labels):
                raise RuntimeError(f"Simulator pairing stopped: {prefix}")
        if any(label.startswith("未连上电脑") for label in labels):
            if retried:
                # An old accessibility tree can outlive the tap. Only count a
                # second error after a distinct connection screen was visible.
                if progress:
                    raise RuntimeError("Pairing failed again after observed retry progress")
            else:
                if retry_at is None:
                    # The receiver rate-limits new invitations for one second.
                    # Keep watching the screen even if the first reply was lost.
                    retry_at = time.monotonic() + 1
                target = next((n["bounds"] for n in nodes if can_tap(n, "请求配对")), None)
                if target and button == target and time.monotonic() >= retry_at:
                    if not invitation_matches(nodes, code):
                        raise RuntimeError("Simulator invitation input changed before retry")
                    left, top, right, bottom = map(int, re.findall(r"-?\d+", target))
                    shell("input", "tap", str((left + right) // 2), str((top + bottom) // 2))
                    print("Tapped 请求配对 once after connection error", flush=True)
                    retried, progress = True, False
                    deadline = time.monotonic() + 45
                button = target
        else:
            button = None
            if not progress and any(label.startswith(("正在连接电脑", "在电脑上确认", "取消配对",
                                                       "等待电脑允许配对", "正在连接工作台")) for label in labels):
                progress = True
                print("Observed pairing progress", "after retry" if retried else "after input", flush=True)
        time.sleep(0.25 if button and not retried else 0.12)
    if retried and not progress:
        raise RuntimeError("No new pairing progress observed after retry; the old error may still be visible")
    if retry_at is not None and not retried:
        raise RuntimeError("Connection failed without a stable 请求配对 button")
    raise RuntimeError("Timed out waiting for 运行概览 " + ("after pairing progress" if progress else "after input"))


def new_session_in_notes(first=False):
    find("新建会话", tap=True)
    if first:
        # The label is visible before this control is enabled on a cold start.
        find("执行电脑 / 工作区，simulator / sample", tap=True, match="contains", clickable=True)
        find("notes / simulator", tap=True, match="contains")
    find("执行电脑 / 工作区，simulator / notes", match="contains")


def stable_control_bounds(toolbar, *, exact):
    # WebView can report some controls at their pre-IME position during one
    # accessibility traversal. Require the same complete row in two reads.
    deadline = time.monotonic() + 45
    previous = None
    while True:
        nodes = snapshot(reader)
        row = {}
        for node in nodes:
            values = (node.get("text", ""), node.get("content-desc", ""))
            for label in toolbar:
                if any(label == v if label in exact else label in v for v in values):
                    row.setdefault(label, node["bounds"])
        if len(row) == len(toolbar) and row == previous:
            return row
        if time.monotonic() >= deadline:
            if len(row) == len(toolbar):
                raise RuntimeError(f"Controls did not settle: {row}")
            raise RuntimeError(f"Missing controls: {set(toolbar) - row.keys()}")
        previous = row if len(row) == len(toolbar) else None
        time.sleep(0.25 if previous else 0.12)


def check_new_session_row(project):
    toolbar = [f"执行电脑 / 工作区，simulator / {project}", "运行工具，Codex", "模型，跟随默认", "思考等级，工作台默认（高）", "发送"]
    row = stable_control_bounds(toolbar, exact={"发送"})
    centers = []
    end = 0
    for label in toolbar:
        bounds = row[label]
        left, top, right, bottom = map(int, re.findall(r"-?\d+", bounds))
        if left < end - 1 or left >= right or top >= bottom:
            raise RuntimeError(f"Overlapping or empty new session control: {label} {bounds}, previous end {end}")
        centers.append((top + bottom) / 2)
        end = right
    if max(centers) - min(centers) > 3:
        raise RuntimeError(f"New session controls wrapped: {centers}")
    print("New session row", project, centers, flush=True)


def switch_workspace_with_draft(draft):
    find(draft)
    find("执行电脑 / 工作区，simulator / notes", tap=True, match="contains")
    find("sample / simulator", tap=True, match="contains")
    find(draft)
    check_new_session_row("sample")


if not os.environ.get("MOKI_LOCAL_DEVICE") or shell("getprop", "ro.kernel.qemu").strip() != "1":
    raise RuntimeError("Requires the disposable Android emulator created by test-local.sh")
if os.environ["MOKI_LOCAL_DEVICE"] not in adb("emu", "avd", "name").splitlines():
    raise RuntimeError("Unexpected Android test device")
package = "io.github.yintamaa.lifeagent"
component = package + "/.MainActivity"
previous = os.environ.get("UPGRADE_FROM")
current = os.environ.get("UPGRADE_TO")


def signed_apk(version):
    return os.path.join(os.environ["RUNNER_TEMP"], "android-v" + version, "life-agent.apk")


def update_status(expected, catalogue):
    """Use the real retry action for transient network errors on the disposable emulator."""
    network_error = "无法获取正式版本"
    for attempt in range(3):
        result = find((expected, network_error), match="contains")
        if result.startswith(expected):
            return True
        # Check only the public endpoint. Never pass credentials to the app or log response bodies.
        url = "https://api.github.com/" + catalogue + "/releases?per_page=50"
        req = urllib.request.Request(url, headers={"User-Agent": "Moki-Android"})
        try:
            with urllib.request.urlopen(req, timeout=10) as response:
                print("Public catalogue on runner:", response.status, flush=True)
        except urllib.error.HTTPError as error:
            print("Public catalogue on runner:", error.code, "remaining:",
                  error.headers.get("X-RateLimit-Remaining"), flush=True)
        except (OSError, ValueError) as error:
            print("Public catalogue on runner:", type(error).__name__, flush=True)
        if attempt < 2:
            time.sleep(3)
            find("重试", tap=True)
    return False


def reopen_and_keep_hub(*, retry=False):
    """The disposable Hub delays the document and fails the second launch."""
    shell("am", "force-stop", package)
    # A cancelled WebView load can issue more than one GET. Associate the
    # fault with this launch so the next native error still has to be seen.
    marker = sys.argv[3] + ".launch"
    with open(marker, "x", encoding="utf-8") as handle:
        handle.write("failure" if retry else "slow")
    try:
        shell("am", "start", "-W", "-n", component)
        if retry:
            find("暂时连不上工作台")
            before = find("切换工作台", bounds=True)
            find("重试", tap=True)
            find("正在重试…")
            if find("切换工作台", tap=True, bounds=True, alongside="查看连接状态") != before:
                raise RuntimeError("Retry moved the Hub switch")
        else:
            find("切换工作台", tap=True, alongside="手机设置")
        find("保留当前连接", tap=True)
    finally:
        os.unlink(marker)


def verify_public_entries():
    # These pages are served by the paired Hub. Check them on both the
    # signed release and debug build without requiring a project account.
    find("更多页面", tap=True)
    find("记忆", tap=True, clickable=True)
    find("知识库", clickable=True)
    find("挂链接", tap=True)
    find("当前文档", match="contains")
    find("当前目录", tap=True, match="contains")
    find("飞书 Wiki 节点或云盘文件夹", match="contains")
    find("Git 仓库", tap=True, match="contains")
    find("整理近期修复和测试记录", match="contains")
    find("最近 100 次非合并提交", match="contains")
    find("当前文档", tap=True, match="contains")
    find("飞书文档链接", match="contains")
    find("关闭", tap=True)
    find("更多页面", tap=True)
    find("研发", tap=True)
    find("飞书项目交付", tap=True)
    find("从飞书项目工作项开始", match="contains")


def check_phone_actions():
    # Text bounds are narrower than the links. Their centers should be evenly spaced.
    labels = ("待我审批", "手机设置", "刷新")
    # Never compare centers from three different frames of the opening sheet.
    row = stable_control_bounds(labels, exact=labels)
    centers = []
    for label in labels:
        left, top, right, bottom = map(int, re.findall(r"-?\d+", row[label]))
        if left >= right or top >= bottom:
            raise RuntimeError(f"Empty phone action: {label} {row[label]}")
        centers.append(((left + right) / 2, (top + bottom) / 2))
    (x1, y1), (x2, y2), (x3, y3) = centers
    if not x1 < x2 < x3 or abs(x1 + x3 - 2 * x2) > 5 or max(y1, y2, y3) - min(y1, y2, y3) > 4:
        raise RuntimeError(f"Misaligned phone actions: {centers}")
    print("Phone actions", centers, flush=True)


def check_update_row(density):
    """The version must have its own full row, not a third connection button."""
    actions = ("切换工作台", "重新配对")
    row = stable_control_bounds((*actions, "检查更新"), exact=actions)
    switch, pair, update = [list(map(int, re.findall(r"-?\d+", row[k]))) for k in (*actions, "检查更新")]
    left, top, right, bottom = update
    if (top < max(switch[3], pair[3]) or left > min(switch[0], pair[0]) or
            right < max(switch[2], pair[2]) or bottom - top < 48 * density - 1):
        raise RuntimeError(f"Update entry is clipped or mixed with connection actions: {row}")
    print("Independent update action", update, flush=True)


def open_phone_update(version=None, *, settings=False):
    if settings:
        density = int(re.findall(r"\d+", shell("wm", "density"))[-1]) / 160
        check_update_row(density)
    label = "检查更新，当前版本 " + (version or "")
    # Tap the value side, not the middle of the title.
    find(label, tap=True, match="contains", clickable=True, tap_fraction=0.8)
    find("小刺 Moki")
    find("当前版本 " + (version or ""), match="contains")


def check_workbench_update():
    # A compact help link drops the version while remaining tappable.
    find("当前版本 ", match="contains")
    find("检查更新", tap=True, match="contains", clickable=True)
    find("关闭", clickable=True)
    find("小刺 Moki")
    find("当前版本 ", match="contains")
    find("关闭", tap=True)


def check_settings_update_search():
    # The paired link has a content description but no TextView text of
    # its own. Check the displayed version against the actual installation.
    details = shell("dumpsys", "-t", "20", "package", package)
    match = re.search(r"\bversionName=(\d+\.\d+\.\d+)\b", details)
    if not match:
        raise RuntimeError("Missing installed app version")
    version = match[1]
    find("检查更新 当前版本 " + version, match="contains", clickable=True)
    find("android.widget.EditText", tap=True, clickable=True)
    for index, digit in enumerate(version):
        shell("input", "keyevent", "KEYCODE_" + ("PERIOD" if digit == "." else digit))
        find(version[:index + 1])
    check_workbench_update()
    find(version)
    find("清空搜索", tap=True, clickable=True)
    # On WebView 124 these links could be painted and tappable yet missing
    # from the accessibility tree until the whole page was reopened.
    find("手机偏好", match="contains", clickable=True)
    find("手机连接", match="contains", clickable=True)


def update_anchors(version):
    labels = ("小刺 Moki", "当前版本 " + version, "关闭")
    return stable_control_bounds(labels, exact=labels)


def check_workbench_count(expected):
    # API 35 reports live instances in the app's own process. A busy
    # renderer may miss one diagnostic dump. Never interpret a missing
    # entry as zero and never retry an actual count mismatch.
    count = None
    for attempt in range(2):
        if attempt:
            time.sleep(3)
        stats = shell("dumpsys", "-t", "20", "meminfo", package)
        count = re.search(r"\bWebViews:\s*(\d+)", stats)
        if count:
            break
    if not count or int(count[1]) != expected:
        raise RuntimeError(f"Expected {expected} WebViews, got {count[1] if count else 'unknown'}")
    print("Live workbench WebViews:", expected, flush=True)


def open_managed_sample():
    # WebView can expose an off-screen row and ancestors whose description
    # includes the title. Only tap the visible button above the fixed nav.
    title = "同名照片验收样例"
    width, height = map(int, re.findall(r"(\d+)x(\d+)", shell("wm", "size"))[-1])
    previous = None
    for _ in range(8):
        nodes = snapshot(reader)
        nav = next((n for n in nodes if "主导航" in (n.get("text"), n.get("content-desc"))), None)
        bottom_edge = int(re.findall(r"-?\d+", nav["bounds"])[1]) if nav else height * 4 // 5
        sample = next((n for n in nodes if n.get("clickable") == "true" and
                       any(n.get(k, "").startswith(title) for k in ("text", "content-desc"))), None)
        if sample:
            left, top, right, bottom = map(int, re.findall(r"-?\d+", sample["bounds"]))
            if left < right and top < bottom <= bottom_edge:
                if previous == sample["bounds"]:
                    shell("input", "tap", str((left + right) // 2), str((top + bottom) // 2))
                    print("Opened managed sample", previous, "above navigation", bottom_edge, flush=True)
                    return
                previous = sample["bounds"]
                time.sleep(0.25)
                continue
        previous = None
        shell("input", "swipe", str(width // 2), str(height * 3 // 4), str(width // 2), str(height // 3), "380")
    raise RuntimeError("No visible managed sample above the navigation bar")


def open_approval_preview(source, action):
    # On a narrow screen the second action can be below the fold. Match
    # the computer and its button in the same snapshot after every scroll.
    width, height = map(int, re.findall(r"(\d+)x(\d+)", shell("wm", "size"))[-1])
    previous = None
    for _ in range(8):
        selected = visible = False
        for node in snapshot(reader):
            text = node.get("text", "")
            if text.startswith("执行电脑 · "):
                selected = text == source
                visible = visible or selected
            elif selected and can_tap(node, action):
                bounds = node["bounds"]
                if bounds == previous:
                    left, top, right, bottom = map(int, re.findall(r"-?\d+", bounds))
                    shell("input", "tap", str((left + right) // 2), str((top + bottom) // 2))
                    return
                previous = bounds
                time.sleep(0.25)
                break
        else:
            # Move toward the actions if the row is visible, or back to its label.
            previous = None
            y = height * 7 // 10
            shell("input", "swipe", str(width // 2), str(y), str(width // 2),
                  str(y - height // 10 if visible else y + height // 10), "480")
            time.sleep(0.5)
    raise RuntimeError(f"No visible {action} for {source}")


def verify_approval_sources():
    find("更多页面", tap=True)
    # Tap the link after the two approvals arrive, not its moving text child.
    start = time.monotonic()
    find("待我审批 2", tap=True, clickable=True, timeout=15)
    print(f"Phone menu refreshed both pending approvals in {time.monotonic() - start:.1f}s", flush=True)
    find("2 条待审批操作", match="contains")
    targets = ("执行电脑 · 书房电脑（主电脑） · simulator", "执行电脑 · 笔记本 · studio")
    sources = [find(targets, match="contains", occurrence=i) for i in range(2)]
    if set(sources) != {label + "\n工作区 · sample" for label in targets}:
        raise RuntimeError("Approval previews must distinguish computers sharing a project name")
    for i, verb in enumerate(("批准", "拒绝")):
        open_approval_preview(sources[i], verb + "…")
        find("确认" + verb + "这次操作？")
        dialog = find("允许 Agent" if verb == "批准" else "仅拒绝本次操作", match="contains")
        if sources[i] not in dialog:
            raise RuntimeError("Approval confirmation changed the target computer")
        if verb == "批准":
            find("我已核对这是本次要执行的完整命令")
            if any(can_tap(n, "确认批准") for n in snapshot(reader)):
                raise RuntimeError("Command approval is enabled before confirmation")
        find("取消", tap=True)
        find("2 条待审批操作", match="contains")
    print("Both approval confirmations retained the selected computer and were cancelled", flush=True)
    # Only deny the disposable primary's request. Never assume row order
    # across a refresh. The other computer's same-title request stays open.
    marker = sys.argv[3] + ".denial"
    try:
        with open(marker, "x", encoding="utf-8"):
            for attempt in range(2):
                # The previous receipt can mention the original computer.
                # Only a complete row label identifies an actionable card.
                original = targets[0] + "\n工作区 · sample"
                open_approval_preview(original, "拒绝…")
                find("确认拒绝这次操作？")
                if original not in find("仅拒绝本次操作", match="contains"):
                    raise RuntimeError("Rejection changed the original computer")
                find("确认拒绝", tap=True, clickable=True)
                if not attempt:
                    find("工作台仍显示待审批", match="contains")
                    find("查看原会话", clickable=True)
                    if any(can_tap(n, "拒绝…") for n in snapshot(reader)):
                        raise RuntimeError("A pending decision was offered again before rechecking")
                    find("重新加载", tap=True, clickable=True)
                    find("2 条待审批操作", match="contains")
                else:
                    find("工作台已记录拒绝", match="contains")
                    find("执行电脑尚未确认收到", match="contains")
                    find("1 条待审批操作", match="contains")
                    find(targets[1], match="contains")
                    receipt = find("原任务 · simulator", match="contains")
                    if original not in receipt or "此前决定" in receipt or "echo sample" in receipt:
                        raise RuntimeError("The receipt no longer identifies the original request alone")
                    if any(original == n.get("text", "") for n in snapshot(reader)):
                        raise RuntimeError("A recorded rejection can be changed again")
    finally:
        if os.path.exists(marker):
            os.unlink(marker)
    find("查看原会话", tap=True, clickable=True)
    check_unconfirmed_turn()
    find("返回", tap=True, clickable=True)
    find("会话", tap=True, clickable=True)
    find("全部项目", clickable=True)
    print("Native approval receipt opened the primary's original task, not the remaining laptop request", flush=True)
    print("Phone distinguished pending and recorded decisions on the same computer after two HTTP 410 replies", flush=True)


def verify_task_reminder():
    """Open the shared task from this disposable phone's notification shade."""
    find("更多页面", tap=True)
    find("手机设置", tap=True)
    find("书房电脑")
    # Exercise the opt-in in Settings. Do not grant access to SMS or to
    # other apps' notifications, or use a shell permission override.
    width, height = map(int, re.findall(r"(\d+)x(\d+)", shell("wm", "size"))[-1])
    for _ in range(3):
        if any(can_tap(n, "允许显示通知") for n in snapshot(reader)):
            break
        shell("input", "swipe", str(width // 2), str(height * 3 // 4),
              str(width // 2), str(height // 2), "350")
        time.sleep(0.4)
    find("允许显示通知", tap=True)
    find("permission_allow_button", tap=True, match="contains")
    find("测试本机提醒")
    shell("input", "keyevent", "KEYCODE_BACK")
    find("切换工作台，当前为书房电脑", match="contains")
    find("关闭", tap=True)
    shell("input", "keyevent", "KEYCODE_HOME")
    marker = sys.argv[3] + ".reminder"
    with open(marker, "x", encoding="utf-8"):
        try:
            shell("cmd", "statusbar", "expand-notifications")
            find("任务完成 · 跨端接力", tap=True)
        finally:
            os.unlink(marker)
    find("phone-replied")
    find("desktop-replied")
    find("返回", tap=True)
    # An OS deep link has no in-app session list as its parent. Select
    # the Sessions tab explicitly before continuing with project filters.
    find("会话", tap=True, clickable=True)
    find("全部项目", clickable=True)
    print("Task notification reopened the four-turn conversation on the paired phone", flush=True)


def verify_approval_reminder():
    """Reject only the disposable laptop request and follow its 410 receipt."""
    # Start on the *other* computer's thread. Merely resuming the last
    # activity must not satisfy the check for a task-specific deep link.
    find("模拟器会话", tap=True, match="contains")
    check_unconfirmed_turn()
    shell("input", "keyevent", "KEYCODE_HOME")
    marker = sys.argv[3] + ".approval-reminder"
    with open(marker, "x", encoding="utf-8"):
        try:
            shell("cmd", "statusbar", "expand-notifications")
            title = find("需要审批 · 跨端接力", bounds=True)
            # Android can collapse the approval below the service status.
            nodes = snapshot(reader)
            if not any(can_tap(n, "拒绝") for n in nodes):
                def center(bounds):
                    left, top, right, bottom = map(int, re.findall(r"-?\d+", bounds))
                    return (left + right) // 2, (top + bottom) // 2
                buttons = [center(n["bounds"]) for n in nodes if n.get("resource-id", "").endswith("/expand_button")]
                if buttons:
                    x, y = min(buttons, key=lambda pos: abs(pos[1] - center(title)[1]))
                    shell("input", "tap", str(x), str(y))
            find("拒绝", tap=True, clickable=True, alongside="允许", timeout=15)
            # Android may finish closing the shade *after* the action returns.
            # Reopen the shade when the launcher reappears. Never tap a
            # decision twice, even if the response has not arrived yet.
            shell("cmd", "statusbar", "expand-notifications")
            deadline = time.monotonic() + 10
            while time.monotonic() < deadline:
                visible = snapshot(reader)
                if any(n.get("text") == "工作台已记录拒绝" for n in visible):
                    break
                if any(n.get("resource-id", "").startswith("com.android.launcher") for n in visible):
                    shell("cmd", "statusbar", "expand-notifications")
                time.sleep(0.35)
            find("工作台已记录拒绝")
            find("执行电脑尚未确认收到", match="contains")
            if any(can_tap(n, name) for n in snapshot(reader) for name in ("允许", "拒绝")):
                raise RuntimeError("The recorded notification decision is still actionable")
            find("工作台已记录拒绝", tap=True)
        finally:
            os.unlink(marker)
    find("phone-replied")
    find("desktop-replied")
    find("笔记本", match="contains")
    find("android.widget.EditText", clickable=True)
    find("返回", tap=True)
    find("会话", tap=True, clickable=True)
    find("全部项目", clickable=True)
    print("Approval notification kept the uncertain delivery receipt and reopened the laptop conversation", flush=True)


def check_project_filter(computer, conversation):
    # The two shortcuts follow recently used projects. A third project may
    # already occupy one, so exercise the same overflow menu a user sees.
    find("全部项目", clickable=True)
    label = "sample · " + computer
    if any(label in (n.get("text"), n.get("content-desc")) for n in snapshot(reader)):
        find(label, tap=True)
    else:
        find("选择项目", tap=True)
        find("sample / " + computer, tap=True, match="contains")
    find(label)
    find(conversation, match="contains")


def check_shared_sources():
    # The phone saved the conversation on the primary and executed it on
    # the laptop. Check a real body match before leaving for Usage.
    find("搜索会话", tap=True)
    find("搜正文", tap=True)
    find("android.widget.EditText", tap=True, clickable=True)
    shell("input", "text", "back186")
    find("sample · 笔记本", match="contains")
    find("hello182", tap=True, match="contains")
    find("正文搜索 · 只读片段", match="contains")
    find("笔记本 · sample", match="contains")
    find("打开完整会话")
    find("返回", tap=True, clickable=True)
    find("sample · 笔记本", match="contains")
    find("会话列表", tap=True, clickable=True)
    find("用量统计", tap=True)
    find("Token 用量", match="contains")
    width, height = map(int, re.findall(r"(\d+)x(\d+)", shell("wm", "size"))[-1])
    for _ in range(4):
        if any(can_tap(n, "项目") for n in snapshot(reader)):
            break
        shell("input", "swipe", str(width // 2), str(height * 3 // 4),
              str(width // 2), str(height // 4), "420")
        time.sleep(0.35)
    find("项目", tap=True, clickable=True)
    for label in ("sample · 书房电脑（主电脑）", "sample · 笔记本"):
        find(label, match="contains")
    print("Phone matched the laptop conversation and both same-named usage groups", flush=True)


def verify_remote_project():
    """Drive the shared workbench's real paired node with a disposable T3 CLI."""
    find("新建会话", tap=True, clickable=True)
    find("执行电脑 / 工作区，书房电脑（主电脑） / sample", tap=True, match="contains")
    find("执行电脑 · 笔记本", match="contains")
    marker = sys.argv[3] + ".node"
    try:
        with open(marker, "x", encoding="utf-8"):
            find("已配对，未连接 · 笔记本", match="contains")
            find("请在对应电脑上打开小刺，再刷新列表。")
    finally:
        os.unlink(marker)
    # No tap on refresh, no dismissal of the menu.
    find("执行电脑 · 笔记本", tap=True, match="contains")
    find("「笔记本」已连接，还没有可用项目")
    find("添加工作区", tap=True)
    find("从磁盘打开", tap=True, match="contains")
    find("磁盘位置")
    find("Shared", tap=True, match="contains")
    find("existing", tap=True, match="contains")
    find("读取子文件夹失败，请重试。")
    if any(n.get("text") in ("使用「Shared」", "使用「existing」") for n in snapshot(reader)):
        raise RuntimeError("A directory can still be registered after a failed read")
    find("重试", tap=True, clickable=True, alongside="取消")
    # A new title can appear before the folder read has finished. Require
    # the child's loaded body and the enabled bind action in the same dialog.
    find("这里没有子文件夹")
    find("使用「existing」", tap=True, clickable=True, alongside="取消")
    find("执行电脑 / 工作区，笔记本 / existing", tap=True, match="contains")
    find("添加工作区", tap=True)
    find("新建项目", tap=True)
    find("项目名称", match="contains")
    # Deliberately collide with simulator/sample on the other computer.
    shell("input", "text", "sample")
    find("创建并选用", tap=True, clickable=True)
    find("执行电脑 / 工作区，笔记本 / sample", match="contains")
    find("运行工具，选择工具", tap=True, match="contains")
    find("T3 Code / 在此项目启用", tap=True, match="contains")
    find("运行工具，T3 Code", match="contains")
    find("android.widget.EditText", tap=True, clickable=True)
    shell("input", "text", "hello182")
    find("发送", tap=True, clickable=True)
    find("ok")
    find("笔记本")
    find("sample")
    find("思考等级由原工具管理")
    find("android.widget.EditText", tap=True, clickable=True)
    shell("input", "text", "again182")
    find("发送", tap=True, clickable=True)
    find("未收到工作台回执", match="contains")
    lost_at = time.monotonic()
    if not current:
        find("continued")
        find("desktop186")
        find("desktop-replied")
    # The next request for a new document will return a 503. Returning
    # through the app icon must keep the live WebView and the lost receipt.
    running = shell("pidof", package).strip()
    shell("input", "keyevent", "KEYCODE_HOME")
    find("com.android.launcher", match="contains")
    if current:
        # The simulator sends the desktop turn only after the app leaves
        # the foreground and removes this marker once the reply is complete.
        marker = sys.argv[3] + ".background"
        with open(marker, "x", encoding="utf-8"):
            pass
        deadline = time.monotonic() + 30
        while os.path.exists(marker):
            if time.monotonic() >= deadline:
                raise RuntimeError("No desktop reply while the signed app was in the background")
            time.sleep(0.1)
        find("com.android.launcher", match="contains")
    # FLAG_ACTIVITY_NEW_TASK | FLAG_ACTIVITY_RESET_TASK_IF_NEEDED
    shell("am", "start", "-W", "-a", "android.intent.action.MAIN", "-c",
          "android.intent.category.LAUNCHER", "-f", "0x10200000", "-n", component)
    if not running or shell("pidof", package).strip() != running:
        raise RuntimeError("Phone process changed while checking the live editor")
    find("未收到工作台回执", match="contains")
    find("continued")
    find("desktop186")
    find("desktop-replied")
    if find("android.widget.EditText", clickable=True) != "again182":
        raise RuntimeError("Missing unconfirmed phone draft after launcher resume")
    print("Launcher resume retained the same conversation and unconfirmed turn", flush=True)
    # Terminate the phone app. Its first new page request returns 503.
    # No pairing code, launch URL or task ID is supplied on recovery.
    print(f"Force-stopping {time.monotonic() - lost_at:.2f}s after the missing receipt", flush=True)
    shell("am", "force-stop", package)
    shell("am", "start", "-W", "-n", component)
    find("暂时连不上工作台")
    find("书房电脑", match="contains")
    find("重试", tap=True)
    find("会话", tap=True, clickable=True)
    find("hello182", tap=True, match="contains")
    find("笔记本")
    find("sample")
    find("desktop186")
    find("desktop-replied")
    find("思考等级由原工具管理")
    find("上次发送未确认", match="contains")
    if find("android.widget.EditText", clickable=True) != "again182":
        raise RuntimeError("Missing unconfirmed phone draft after reconnect")
    find("android.widget.EditText", tap=True, clickable=True)
    recall_key("again182", "DPAD_UP")
    # Manually retry the unchanged draft after checking the shared thread.
    # The server checks the original receipt and counts actual executions.
    find("发送", tap=True, clickable=True)
    for _ in range(60):
        if any(n.get("class") == "android.widget.EditText" and n.get("text") != "again182"
               for n in snapshot(reader)):
            break
        time.sleep(0.15)
    else:
        raise RuntimeError("The retried phone draft was not acknowledged")
    find("android.widget.EditText", tap=True, clickable=True)
    shell("input", "text", "back186")
    recall_key("desktop186", "DPAD_UP")
    recall_key("again182", "DPAD_UP")
    recall_key("hello182", "P", control=True)
    recall_key("again182", "N", control=True)
    recall_key("desktop186", "DPAD_DOWN")
    recall_key("back186", "DPAD_DOWN")
    find("发送", tap=True, clickable=True)
    find("phone-replied")
    find("返回", tap=True)
    verify_approval_sources()
    verify_task_reminder()
    check_project_filter("书房电脑（主电脑）", "模拟器会话")
    verify_approval_reminder()
    check_project_filter("笔记本", "hello182")
    find("全部项目", tap=True, clickable=True)
    check_shared_sources()
    # The tab's accessible label now also contains its approval count.
    find("今天", tap=True, clickable=True, match="contains")
    find("新建会话", tap=True, clickable=True)
    find("执行电脑 / 工作区，笔记本 / sample", match="contains")
    # No draft yet. Reopening the composer must not silently choose the
    # primary's same-named project while the last computer reconnects.
    marker = sys.argv[3] + ".node"
    try:
        with open(marker, "x", encoding="utf-8"):
            find("「笔记本」未连接。要用「sample」", match="contains")
            find("返回", tap=True, clickable=True)
            find("新建会话", tap=True, clickable=True)
            find("「笔记本」未连接。要用「sample」", match="contains")
            find("执行电脑 / 工作区，选择工作区", match="contains")
            find("android.widget.EditText", tap=True, clickable=True)
            shell("input", "text", "wait186")
            find("wait186")
            send = [n for n in snapshot(reader) if "发送" in (n.get("text"), n.get("content-desc"))]
            if len(send) != 1 or send[0].get("enabled") != "false":
                raise RuntimeError("Reopened draft could target the wrong computer")
    finally:
        os.unlink(marker)
    find("执行电脑 / 工作区，笔记本 / sample", match="contains")
    find("wait186")
    find("发送", clickable=True)
    find("返回", tap=True, clickable=True)
    # No node event or workbench restart. A single failed list must
    # recover the exact laptop draft without a tap on Retry.
    marker = sys.argv[3] + ".list"
    try:
        with open(marker, "x", encoding="utf-8"):
            find("继续草稿", tap=True, clickable=True)
            find("暂时无法读取电脑和工作区", match="contains")
            find("wait186")
            send = [n for n in snapshot(reader) if "发送" in (n.get("text"), n.get("content-desc"))]
            if len(send) != 1 or send[0].get("enabled") != "false":
                raise RuntimeError("Draft could send while its original computer was unknown")
    finally:
        os.unlink(marker)
    find("执行电脑 / 工作区，笔记本 / sample", match="contains", timeout=16)
    find("wait186")
    find("发送", clickable=True)
    print("Computer list recovered the original laptop draft after HTTP 503 without manual retry", flush=True)
    find("清空草稿", tap=True)
    find("清空", tap=True, clickable=True)
    print("Same-name project stayed unselected until the laptop returned with the draft", flush=True)
    find("执行电脑 / 工作区，笔记本 / sample", tap=True, match="contains")
    # Go back to the saved workbench through the empty menu, without
    # changing where the last conversation ran or creating a new one.
    marker = sys.argv[3] + ".all"
    try:
        with open(marker, "x", encoding="utf-8"):
            find("电脑已离线")
            find("笔记本", match="contains")
            find("请切到保存会话的工作台", match="contains")
            find("切换工作台", tap=True)
            find("书房电脑 · 当前")
    finally:
        os.unlink(marker)
    print("Paired project browser, bind, create, tool selection and desktop handoff passed", flush=True)


def add_workbench(code):
    find("添加工作台", tap=True)
    find("连接保存会话的工作台。进入「新建会话」后可以选执行电脑。")
    find("输入配对码或粘贴邀请", tap=True)
    enter_invitation(code)


def verify_workspaces(draft):
    """Use only UI for pairing and switching, and the disposable workbenches."""
    find("更多页面", tap=True)
    find("切换工作台，当前为测试工作台", match="contains")
    find("手机设置", tap=True)
    find("测试工作台")
    find("切换工作台", tap=True)
    find("测试工作台 · 当前")
    find("想换执行电脑？在「新建会话」中点工作区即可。")
    find("本机备注", tap=True)
    find("android.widget.EditText", tap=True)
    shell("input", "text", "Desk185")
    find("保存", tap=True)
    find("Desk185 · 当前")
    find("保留当前连接", tap=True)
    find("Desk185")
    shell("input", "keyevent", "KEYCODE_BACK")
    find("切换工作台，当前为Desk185", tap=True, match="contains")
    # A phone paired only to the other computer starts with its own
    # history and no executor. The user follows the workbench's hint.
    add_workbench(sys.argv[4])
    find("切换工作台，当前为笔记本", match="contains")
    find("手机当前连接的是「笔记本」", match="contains")
    # The inline shortcut on Today opens the local, already paired list.
    # Cancelling must leave this computer's own history accessible.
    find("切换工作台", tap=True)
    find("笔记本 · 当前")
    find("保留当前连接", tap=True)
    find("会话", tap=True, clickable=True)
    find("本机任务", match="contains")
    find("今天", tap=True, clickable=True)
    find("新建会话", tap=True, clickable=True)
    find("请切到「书房电脑」查看共同会话", match="contains")
    find("执行电脑 / 工作区，选择工作区", tap=True, match="contains")
    find("这个工作台还没有连接电脑")
    find("切换工作台", tap=True)
    find("笔记本 · 当前")
    add_workbench(sys.argv[2])
    find("切换工作台，当前为书房电脑", match="contains")
    find("小刺", tap=True, clickable=True)
    find("近 7 天常提", match="contains")
    find("交互和文案", match="contains")
    find("3 个会话", match="contains")
    find("小刺单独记住的习惯」对应的答复", tap=True, match="contains")
    find("匹配消息", match="contains")
    find("先看逾期的那一件", match="contains")
    find("继续对话", tap=True, match="contains")
    find("已保存的偏好", tap=True, match="contains")
    find("手动整理", match="contains")
    find("今天", tap=True, clickable=True)
    # The second workbench has a single disconnected observation fixture.
    find("消息", tap=True, clickable=True)
    find("飞书消息托管", tap=True, clickable=True)
    find("托管样例", match="contains", tap=True, clickable=True)
    find("观察草稿", match="contains")
    find("早呀", match="contains")
    find("停止托管", tap=True, clickable=True)
    find("当前 · 关闭", match="contains")
    find("关闭托管回复", tap=True, clickable=True)
    find("飞书消息托管", tap=True, clickable=True)
    find("还没有托管的聊天")
    find("指令样例", match="contains", tap=True, clickable=True)
    find("当前 · 逐条确认", match="contains")
    find("关闭快捷指令", tap=True, clickable=True)
    find("已关闭快捷指令。", match="contains")
    find("关闭快捷指令设置", tap=True, clickable=True)
    find("飞书消息托管", tap=True, clickable=True)
    find("还没有托管的聊天")
    find("打开渠道管理", tap=True, clickable=True)
    find("如何恢复", match="contains")
    find("关闭", tap=True, clickable=True)
    find("今天", tap=True, clickable=True)
    print("Feishu: reviewed and revoked observation and shortcuts offline", flush=True)
    # This new workbench grants management. Open its empty project editor
    # without copying the other workbench's project or saving a fixture.
    find("更多页面", tap=True)
    find("记忆", tap=True, clickable=True)
    find("项目", tap=True, clickable=True)
    find("让 Agent 记住项目的做法", match="contains")
    find("添加项目", tap=True, clickable=True)
    find("执行电脑与项目目录", match="contains")
    find("全部项目", tap=True, clickable=True)
    find("添加项目", clickable=True)
    print("Managed work: managing phone opened and left the new workbench's empty project editor", flush=True)
    find("今天", tap=True, clickable=True)
    find("新建会话", clickable=True)
    verify_remote_project()
    find("Desk185", tap=True)
    find("切换工作台，当前为Desk185", match="contains")
    find("继续草稿", tap=True)
    find(draft)
    find("返回", tap=True)
    find("切换工作台，当前为Desk185", tap=True, match="contains")
    find("本机备注", tap=True)
    find("Desk185", tap=True)
    shell("input", "keyevent", "KEYCODE_MOVE_END")
    shell("input", "keyevent", *(["KEYCODE_DEL"] * len("Desk185")))
    find("保存", tap=True)
    find("测试工作台 · 当前")
    find("保留当前连接", tap=True)
    print("Local nickname updated, isolated across workspaces, draft preserved, cleared in place", flush=True)
    find("切换工作台，当前为测试工作台", tap=True, match="contains")
    try:
        with open(sys.argv[3], "w", encoding="utf-8"):
            find("书房电脑", tap=True)
            find("暂时连不上书房电脑", match="contains")
            find("测试工作台 · 当前")
    finally:
        os.unlink(sys.argv[3])
    find("书房电脑", tap=True)
    find("切换工作台，当前为书房工作台", tap=True, match="contains")
    find("书房工作台 · 当前")
    find("笔记本", tap=True)
    find("切换工作台，当前为笔记本", match="contains")
    find("请切到「书房工作台」查看共同会话", match="contains")
    find("新建会话", tap=True, clickable=True)
    # A usable local executor must not hide where this conversation will stay.
    find("新会话将保存在「笔记本」。共同会话在「书房工作台」。", match="contains")
    find("切换工作台", tap=True)
    find("笔记本 · 当前")
    find("保留当前连接", tap=True)
    find("执行电脑 / 工作区，资料机 / sample", tap=True, match="contains")
    find("当前工作台 · 笔记本", match="contains")
    find("切换工作台", tap=True)
    find("笔记本 · 当前")
    find("保留当前连接", tap=True)
    find("执行电脑 / 工作区，资料机 / sample", match="contains")
    find("返回", tap=True)
    find("会话", tap=True, clickable=True)
    find("本机任务", match="contains")
    find("今天", tap=True, clickable=True)
    find("切换工作台，当前为笔记本", tap=True, match="contains")
    find("测试工作台", tap=True)
    find("切换工作台，当前为测试工作台", match="contains")
    find("继续草稿")
    print("Three paired workspaces: isolated draft, switch back, HTTP 503 kept original host and retry succeeded", flush=True)


def recall_key(expected, key, control=False):
    if control:
        shell("input", "keycombination", "KEYCODE_CTRL_LEFT", "KEYCODE_" + key)
    else:
        shell("input", "keyevent", "KEYCODE_" + key)
    # A matching bubble in the transcript isn't proof of a changed editor.
    until = time.monotonic() + 6
    while time.monotonic() < until:
        if any(n.get("class") == "android.widget.EditText" and n.get("text") == expected
               for n in snapshot(reader)):
            print("Checked composer", "Ctrl+" if control else "", key, flush=True)
            return
        time.sleep(0.1)
    raise RuntimeError("Unexpected editor after " + key)


def check_unconfirmed_turn():
    find("已收到第二页进度", match="contains")
    find("结果待核对", match="contains")
    find("请先核对结果，再决定是否重试。", match="contains")
    page = json.dumps(snapshot(reader), ensure_ascii=False)
    assert "无法确认这轮任务是否完成" in page and "sample" in page and "Codex" in page
    assert "执行电脑的项目目录" in page and "对应平台" in page
    assert "节点重连后未找到运行中的任务" not in page


def open_unconfirmed_activity():
    # The same title is in Recent, at a different position. Wait for a
    # control unique to Activity before reading the row's tap coordinates.
    find("刷新会话动态")
    find("结果待核对", match="contains")
    find("请先核对结果，再决定是否重试。", match="contains")
    find("模拟器会话", tap=True, match="contains")
    check_unconfirmed_turn()


def verify_live_withdrawal():
    # The simulator accepts this input but loses its response. Check only
    # the original delivery before composing a different draft.
    find("android.widget.EditText", tap=True, clickable=True)
    shell("input", "text", "steer186")
    find("steer186")
    shell("input", "keyevent", "KEYCODE_BACK")
    find("插话", tap=True, clickable=True)
    find("核对插话", clickable=True)
    if find("android.widget.EditText") != "steer186":
        raise RuntimeError("Missing unconfirmed live input")
    find("核对插话", tap=True, clickable=True)
    for _ in range(80):
        nodes = snapshot(reader)
        if (not any("核对插话" in (n.get("text"), n.get("content-desc")) for n in nodes)
                and any(n.get("class") == "android.widget.EditText" and n.get("text") != "steer186"
                        and n.get("clickable") == "true" for n in nodes)):
            break
        time.sleep(0.15)
    else:
        raise RuntimeError("Live input receipt did not clear the original draft and check button")
    find("android.widget.EditText", tap=True, clickable=True)
    shell("input", "text", "draft131")
    find("draft131")
    shell("input", "keyevent", "KEYCODE_BACK")
    editor_before_stop = find("draft131", bounds=True)
    stop_bounds = find("停止本轮", tap=True, clickable=True, bounds=True)
    try:
        find("模拟停止失败，请重试", match="contains")
    except RuntimeError:
        print("Draft bounds before and after stop:", editor_before_stop, find("draft131", bounds=True, timeout=8), flush=True)
        raise
    def delayed_detail(stage):
        find(stage, match="contains", timeout=25)
        find("draft131")
        if any("已运行" in n.get("text", "") or "检查样例中的图片" in n.get("text", "") for n in snapshot(reader)):
            raise RuntimeError("A disconnected or recovering computer still shows a running clock")

    offline = "「simulator」未连接"
    syncing = "「simulator」已连接，正在核对进度"
    delayed_detail(offline)
    find("返回", tap=True)
    find("会话动态", tap=True)
    find("刷新会话动态")
    for label, stage in (("等待连接", offline), ("核对进度中", syncing)):
        find(label, match="contains", timeout=25)
        find(stage, match="contains")
        find("simulator · Codex · sample", match="contains")
        if any("检查样例中的图片" in str(n) for n in snapshot(reader)):
            raise RuntimeError("Activity still advertises the disconnected executor's last action")
    find("后台同步样例", tap=True, match="contains")
    delayed_detail(syncing)
    find("运行中", match="contains", timeout=25)
    find("检查样例中的图片", match="contains")
    find("draft131")
    # The other computer queued a message. The Hub commits the withdrawal,
    # drops its reply, and queues a different message before this cold launch.
    find("queued121", match="contains")
    find("撤回编辑", tap=True)
    find("核对撤回")
    find("next121", match="contains")
    find("draft131")
    shell("am", "force-stop", package)
    shell("am", "start", "-W", "-n", component)
    find("会话", tap=True, clickable=True)
    find("撤回待核对", match="contains")
    find("后台同步样例", tap=True, match="contains")
    find("draft131")
    find("next121", match="contains")
    find("核对撤回", tap=True)
    find("queued121", match="contains")
    if find("android.widget.EditText", clickable=True).split() != ["draft131", "queued121"]:
        raise RuntimeError("Withdrawal did not preserve both the original draft and queued message")
    find("next121", match="contains")
    find("停止本轮", tap=True, clickable=True, match="contains")
    find("已取消", match="contains")
    send_bounds = find("发送", clickable=True, bounds=True)
    if send_bounds != stop_bounds:
        raise RuntimeError(f"Stop {stop_bounds} and send {send_bounds} must share the same target")
    if find("android.widget.EditText", clickable=True).split() != ["draft131", "queued121"]:
        raise RuntimeError("Stopping the turn discarded the recovered draft")
    find("返回", tap=True)
    find("会话动态")


def verify_paired_release():
    # Never grant installation privileges. The signed file was independently
    # verified on the host. Replace only the app on this disposable device.
    find("运行概览")
    new_session_in_notes(first=True)
    find("android.widget.EditText", tap=True, clickable=True)
    shell("input", "text", "upgrade162")
    switch_workspace_with_draft("upgrade162")
    find("返回", tap=True)
    find("继续草稿")
    if previous:
        adb("install", "-r", signed_apk(current))
    for retry in (False, True):
        reopen_and_keep_hub(retry=retry)
        find("运行概览")
        find("继续草稿", tap=True)
        find("upgrade162")
        check_new_session_row("sample")
        find("返回", tap=True)
        find("运行概览")
    print("Signed APK kept the draft and pairing through delayed launch, HTTP 503 and retry")
    find("会话", tap=True, clickable=True)
    find("后台同步样例", tap=True, match="contains")
    find("已打开运行任务", match="contains")
    verify_live_withdrawal()
    find("会话动态", tap=True)
    open_unconfirmed_activity()
    shell("input", "keyevent", "KEYCODE_BACK")
    find("会话动态")
    verify_public_entries()
    verify_workspaces("upgrade162")
    find("更多页面", tap=True)
    check_phone_actions()
    find("手机设置", tap=True)
    open_phone_update(current, settings=True)
    anchors = update_anchors(current)
    if not update_status("已是最新版本。", "repositories/1462523931"):
        raise RuntimeError("Pairing retained, but current release check failed")
    find("再次检查", clickable=True)
    if update_anchors(current) != anchors:
        raise RuntimeError("Installed version or Close moved when the check finished")
    find("关闭", tap=True)
    find("局域网   使用中", match="contains")
    find("Tailscale   未配置", match="contains")
    versions = f"{previous} -> {current}" if previous else current
    print(f"Signed {versions}: pairing, task history and update check preserved")


reader = start_reader()
adb("install", signed_apk(previous or current) if current else "android/app/build/outputs/apk/debug/app-debug.apk")
shell("am", "start", "-W", "-n", component)
find("扫码连接", boot=True)
legacy_welcome = previous and tuple(map(int, previous.split("."))) < (0, 6, 10)
if not legacy_welcome:
    find("连接保存会话的工作台。进入「新建会话」后可以选执行电脑。")
refresh = "刷新附近的 Hub" if legacy_welcome else "刷新附近的工作台"
empty = "暂未发现可加入的 Hub" if legacy_welcome else "暂未发现附近的工作台"
before = find(refresh, bounds=True)
state = find((empty, "无法查找局域网设备", "连接 · 小刺", "申请加入 · 小刺", "局域网 · 配对", "Tailscale · 配对", "Tailscale · 免输码", "Tailscale · 申请免输码"), match="contains")
if state == empty and find(refresh, bounds=True) != before:
    raise RuntimeError("The empty discovery status moved the refresh button")
if previous and tuple(map(int, previous.split("."))) < (0, 6, 13):
    find("检查更新 · " + previous, tap=True, match="contains")
    find("小刺 Moki · " + previous)
else:
    open_phone_update(previous or current)
    check_workbench_count(0)
if previous:
    legacy = previous in {"0.5.0", "0.6.0", "0.6.1", "0.6.2", "0.6.3"}
    catalogue = "repos/yintamaa/life-agent" if legacy else "repositories/1462523931"
    if os.environ["GITHUB_REPOSITORY"].endswith("/moki-xiaoci") and legacy:
        checked = update_status("无法核实正式版信息", catalogue)
        if checked:
            print("Legacy catalogue stopped at the rename. Testing manual recovery.")
    else:
        checked = update_status("新版本 " + current, catalogue)
        if checked:
            find("下载并安装", tap=True)
            find("安装包已校验", match="contains", timeout=190)
    if not checked:
        print("Legacy release check failed. Exercising manual recovery before reporting failure.", flush=True)
find("关闭", tap=True)
find("输入配对码或粘贴邀请", tap=True)
find("粘贴邀请")
enter_invitation(sys.argv[1])
wait_for_pairing(sys.argv[1])
check_workbench_count(1)
if current:
    verify_paired_release()
    if previous and not checked:
        raise RuntimeError("Legacy release check failed after retries")
    sys.exit(0)
find("运行概览", tap=True)
find("Agent 动态", match="contains")
find("关闭概览", tap=True)
find("查看小刺答复", tap=True, match="contains")
find("纪要草稿已备好", match="contains")
find("继续对话", tap=True, match="contains")
find("历史对话", match="contains")
find("来自今日重点", match="contains")
find("纪要草稿已备好", match="contains")
find("先看逾期的那一件", match="contains")
find("核对青枫计划", tap=True, match="contains")
find("核对青枫计划", match="contains")
find("编辑", match="contains")
shell("input", "keyevent", "KEYCODE_BACK")
find("先看逾期的那一件", match="contains")
print("Today receipt and current assistant topic", flush=True)
verify_public_entries()
find("会话", tap=True, clickable=True)
find("会话动态")
find("结果待核对", match="contains")
find("图标对比 [图片] 小刺头像", match="contains")
find("空闲 未配对终端样例", tap=True, match="contains", clickable=True)
find("这个 agy 终端未配对", match="contains")
find("如何接入", tap=True, match="contains")
find("agy --conversation 11111111", match="contains")
find("返回", tap=True)
find("会话动态")
find("直连窗口样例", tap=True, match="contains", clickable=True)
find("断开连接", clickable=True)
if any("原会话已连接" in str(node) for node in snapshot(reader)):
    raise RuntimeError("A connected window still shows a permanent success message")
find("android.widget.EditText", tap=True, clickable=True)
shell("input", "text", "keep183")
# The input command can finish before the WebView handles the last keys.
# Establish the full draft before testing whether disconnect preserves it.
find("keep183")
find("断开连接", tap=True, clickable=True)
find("原会话未连接")
find("重新连接", tap=True, clickable=True)
find("断开连接", clickable=True)
find("keep183")
find("返回", tap=True)
find("会话动态")
new_session_in_notes(first=True)
check_new_session_row("notes")
find("返回", tap=True)
find("会话动态")
find("筛选会话", tap=True)
find("已隐藏", tap=True)
find("查看 0 条会话", tap=True)
find("没有匹配的会话", match="contains")
find("清除筛选条件", tap=True, match="contains")
find("筛选会话", tap=True)
find("紧凑模式", match="contains")
shell("input", "keyevent", "KEYCODE_BACK")
find("搜索会话", tap=True)
find("搜正文")
shell("input", "text", "nomatch157")
find("没有匹配的会话", match="contains")
find("清除并收起搜索", tap=True)
find("搜索会话")
find("后台同步样例", tap=True, match="contains")
find("已打开运行任务", match="contains")
find("重试加载图片 · 配图", tap=True, match="contains")
find("查看大图 · 配图", tap=True, match="contains")
find("放大", tap=True)
shell("input", "keyevent", "KEYCODE_BACK")
find("已打开运行任务", match="contains")
find("返回", tap=True)
find("会话动态")
find("用量统计", tap=True)
find("会话", clickable=True)
find("套餐额度", tap=True)
# The final quota request closes the fixture’s event window. Allow one
# background refresh (sessionSync.ts polls every 5s) while away.
refresh_by = time.monotonic() + 5.5
find("工具响应超时", match="contains")
find("仍显示上次结果", match="contains")
find("剩余 51%", match="contains")
time.sleep(max(0, refresh_by - time.monotonic()))
find("重试查询 Codex", tap=True, match="contains")
find("剩余 0%", match="contains")
find("剩余 73%", match="contains")
shell("input", "keyevent", "KEYCODE_BACK")
find("会话", tap=True, clickable=True)
find("后台同步样例", tap=True, match="contains")
find("切页期间的新进度", match="contains")
verify_live_withdrawal()
shell("input", "keyevent", "KEYCODE_BACK")
find("更多页面", tap=True)
find("切换工作台，当前为测试工作台", match="contains")
check_phone_actions()
# Android WebView joins the navigation label and its pending-decision badge.
find(("Agent 1", "Agent"), tap=True, clickable=True)
find(("托管 1", "托管"), tap=True, clickable=True)
find("近 30 天", tap=True)
find("成果统计", match="contains")
open_managed_sample()
find("核对文件名和格式", match="contains")
find("本次附带的知识", match="contains")
find("照片格式说明", tap=True, match="contains", clickable=True)
find("图片格式以文件头为准", match="contains")
find("相册规范", match="contains")
if any("确认验收" in str(n) for n in snapshot(reader)):
    raise RuntimeError("Read-only phone offered a management action")
find("返回看板", tap=True)
find("成果统计", match="contains")
print("Managed work: paired read-only phone checked the 30-day board, evidence and return path", flush=True)
find("运行记录", tap=True, match="contains")
find("原会话暂不可用", match="contains")
find("android.widget.EditText", tap=True, clickable=True)
shell("input", "text", "stillHere")
shell("input", "keyevent", "KEYCODE_BACK")
find("stillHere", match="contains")
find("重新检查会话", tap=True)
find("设计讨论", match="contains")
find("只读", match="contains")
find("stillHere", match="contains")
if any("确认发送" in str(node) for node in snapshot(reader)):
    raise RuntimeError("A read-only conversation must not offer to send a reply")
find("更多页面", tap=True)
find("记忆", tap=True)
find("知识库", clickable=True)
find("来源与整理", tap=True, match="contains")
find("自动归纳全库", match="contains")
find("关闭", tap=True)
find("以后周报写两段", match="contains")
find("项目 sample", match="contains")
find("7 天内附带 1 次", match="contains")
find("查看当时的答复", tap=True)
find("匹配消息", match="contains")
find("图标对比", match="contains")
find("返回", tap=True)
find("查看当时的答复")
find("我的偏好", tap=True)
find("小刺单独记住的习惯", match="contains")
find("手动整理", match="contains")
find("近 7 天常提", tap=True, match="contains")
find("3 个会话", match="contains")
find("查看原话", tap=True, match="contains")
find("匹配消息", match="contains")
find("能把头像旁的文案写得更自然吗", match="contains")
find("返回", tap=True)
find("近 7 天常提", tap=True, match="contains")
find("隐藏这类", tap=True)
find("记忆服务暂不可用", match="contains")
find("隐藏这类", tap=True)
find("恢复显示", tap=True)
find("已恢复显示", match="contains")
find("近 7 天常提", tap=True, match="contains")
find("添加偏好", tap=True, match="contains")
find("android.widget.EditText", tap=True, clickable=True)
shell("input", "text", "KeepItShort")
find("确认保存", tap=True, clickable=True)
find("当前连接无权修改记忆", match="contains")
find("KeepItShort")
find("确认保存", tap=True, clickable=True)
find("记忆已生效", match="contains")
find("KeepItShort")
find("管理记忆「KeepItShort」", tap=True)
find("归档", tap=True)
find("已更新", match="contains")
find("查看全部记忆", tap=True)
find("以后周报写两段", match="contains")
find("撤销记忆", tap=True)
find("模拟记忆服务中断", match="contains")
find("撤销记忆", tap=True)
find("已撤销，可从归档恢复", match="contains")
find("已归档", tap=True)
find("以后周报写两段", match="contains")
find("恢复记忆", tap=True)
find("当前连接无权修改记忆", match="contains")
find("恢复记忆", tap=True)
find("已恢复记忆", match="contains")
find("撤销记忆", match="contains")
find("更多页面", tap=True)
find("待我审批", tap=True)
find("暂无待审批操作")
shell("input", "keyevent", "KEYCODE_BACK")
find("手机设置", tap=True)
open_phone_update(settings=True)
shell("input", "keyevent", "KEYCODE_BACK")
find("局域网   使用中", match="contains")
find("Tailscale   未配置", match="contains")
find("公网中继   未配置", match="contains")
find("立即检测", tap=True)
shell("input", "keyevent", "KEYCODE_BACK")
# The native activity title also says 手机设置 while closing. Only the
# original WebView has the workbench menu and owns the next Back action.
find("切换工作台，当前为测试工作台", match="contains")
find("本机操作")
shell("input", "keyevent", "KEYCODE_BACK")
find("会话", tap=True, clickable=True)
new_session_in_notes()
find("思考等级，工作台默认（高）", tap=True, match="contains")
find("设置默认思考等级", tap=True, match="contains")
find("允许管理", match="contains")
find("返回新会话", tap=True)
find("思考等级，工作台默认（高）", match="contains")
find("android.widget.EditText", tap=True, clickable=True)
shell("input", "text", "draft137")
switch_workspace_with_draft("draft137")
find("模型，跟随默认", tap=True, match="contains")
find("关闭模型")
find("android.widget.EditText", tap=True, clickable=True)
shell("input", "text", "fast")
find("示例快速模型 / sample-fast", tap=True, match="contains")
find("当前模型不支持工作台默认", match="contains")
find("思考等级，默认（低）", tap=True, match="contains")
find("低 / low", match="contains")
shell("input", "keyevent", "KEYCODE_BACK")
find("思考等级，默认（低）", match="contains")
find("返回", tap=True)
find("继续草稿", tap=True)
find("draft137")
find("执行电脑 / 工作区，simulator / sample", match="contains")
find("思考等级，默认（低）", match="contains")
find("返回", tap=True)
find("会话动态")
shell("input", "keyevent", "KEYCODE_BACK")
find("消息", tap=True, clickable=True)
find("尚未连接消息渠道", match="contains")
find("飞书消息托管", tap=True, clickable=True)
find("允许管理", match="contains")
find("关闭托管回复", tap=True, clickable=True)
messages = snapshot(reader)
assert messages and "模拟器会话" not in json.dumps(messages, ensure_ascii=False)
find("如何恢复", tap=True, match="contains")
find("LarkAgentX", match="contains")
find("渠道管理", tap=True)
find("此设备只能查看渠道", match="contains")
find("关闭", tap=True)
find("会话", tap=True, clickable=True)
find("会话动态", tap=True)
open_unconfirmed_activity()
find("思考等级，高", tap=True, match="contains")
find("低 / low", tap=True, match="contains")
find("思考等级，低", match="contains")
# A full-screen preview must not expose the underlying list's search input.
find("android.widget.EditText", tap=True, clickable=True)
shell("input", "text", "reply137")
find("reply137")
recall_key("界面可以再简洁一点吗？", "DPAD_UP")
recall_key("reply137", "DPAD_DOWN")
# Close while browsing and reopen. Only the actual draft should survive.
recall_key("界面可以再简洁一点吗？", "DPAD_UP")
shell("input", "keyevent", "KEYCODE_BACK")
find("思考等级，低", match="contains")
shell("input", "keyevent", "KEYCODE_BACK")
find("会话动态")
open_unconfirmed_activity()
find("reply137")
find("思考等级，低", match="contains")
reopen_and_keep_hub()
find("消息")
find("继续草稿", tap=True)
find("draft137")
find("思考等级，默认（低）", match="contains")
find("清空草稿", tap=True, clickable=True)
find("取消", tap=True, clickable=True, alongside="清空")
find("draft137")
print("Paired Android WebView reopened without a new invite")
find("Switch to English", tap=True)
find("Clear draft")
# WebView reports the new locale before localStorage reaches disk. Keep
# a short persistence window before forcibly killing the app process.
time.sleep(6)
find("draft137")
reopen_and_keep_hub(retry=True)
find("Messages")
find("Resume draft", tap=True)
find("draft137")
find("切换到中文", tap=True)
find("清空草稿")
find("draft137")
print("Language and unsent draft survived Android restart")
verify_workspaces("draft137")
find("更多页面", tap=True)
find("设置", tap=True)
find("手机偏好", tap=True, match="contains")
find("省流模式", tap=True, match="contains")
find("已保存在本机", match="contains")
find("返回设置", tap=True)
find("手机偏好", tap=True, match="contains")
find("适合手机热点", match="contains")
find("省流模式", tap=True, match="contains")
find("已保存在本机", match="contains")
find("返回设置", tap=True)
print("Paired WebView: enabled Data Saver, reopened preferences and switched it off")
check_settings_update_search()
find("手机连接", tap=True, match="contains")
find("已连接电脑工作台")
check_workbench_update()
find("已连接电脑工作台")
find("手机设置", tap=True)
find("局域网   使用中", match="contains")
find("Tailscale   未配置", match="contains")
find("公网中继   未配置", match="contains")
print("Paired WebView opened native connection status")
find("重新配对", tap=True)
find("保留当前连接")
find("输入配对码或粘贴邀请", tap=True)
find("android:id/edit", tap=True)
shell("input", "text", "012345678")
find("粘贴邀请")
# With an IME open, Back dismisses it. With a hardware keyboard it already
# returns to the pairing screen.
shell("input", "keyevent", "KEYCODE_BACK")
if find(("返回", "保留当前连接")) == "返回":
    find("返回", tap=True)
find("保留当前连接", tap=True)
find("局域网   使用中", match="contains")
print("Leaving a new pairing attempt kept the current computer")
