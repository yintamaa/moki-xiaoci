"""Exercise the emulator driver's pairing decisions with synthetic UI snapshots."""
import ast
import contextlib
import io
import re
import subprocess
import unittest
from pathlib import Path
from unittest.mock import patch


# The driver installs and launches an APK at module scope. Load functions only.
source = Path(__file__).with_name("android-emulator-test.py")
tree = ast.parse(source.read_text(encoding="utf-8"))
tree.body = [n for n in tree.body if isinstance(n, ast.FunctionDef)]
driver = compile(tree, str(source), "exec")


def node(text, resource="", enabled=True):
    return {"text": text, "resource-id": resource, "bounds": "[10,10][30,30]",
            "enabled": "true" if enabled else "false", "clickable": "true"}


class PairingTest(unittest.TestCase):
    code = "synthetic-invitation"
    overview = [node("运行概览")]
    progress = [node("正在连接电脑…"), node("取消配对")]

    def setUp(self):
        self.now = 0
        self.taps = []
        self.enters = 0
        self.screen = lambda: []
        self.output = io.StringIO()
        capture = contextlib.redirect_stdout(self.output)
        capture.__enter__()
        self.addCleanup(capture.__exit__, None, None, None)
        self.addCleanup(self.assert_redacted)
        self.app = dict(time=self, re=re, subprocess=subprocess, reader=None)
        exec(driver, self.app)
        self.app.update(snapshot=lambda _: self.screen(), shell=self.shell)

    def monotonic(self):
        return self.now

    def sleep(self, duration):
        self.now += duration

    def shell(self, *args):
        if args[:2] == ("input", "tap"):
            self.taps.append(self.now)
        elif args == ("input", "keyevent", "KEYCODE_ENTER"):
            self.enters += 1
        elif args != ("input", "text", self.code):
            self.fail("Unexpected driver action")

    def assert_redacted(self):
        self.assertNotIn(self.code, self.output.getvalue())

    def failure(self, code=code, enabled=True):
        return [node("未连上电脑。请连接同一网络。"), node(code, "android:id/edit"), node("请求配对", enabled=enabled)]

    def wait(self):
        self.app["wait_for_pairing"](self.code)

    def test_boot_wait_requires_system_ui_and_is_bounded(self):
        title = node("System UI isn't responding", "android:id/alertTitle")
        wait = node("Wait", "android:id/aerr_wait")
        dialog = [title, node("Close app", "android:id/aerr_close"), wait]
        self.screen = lambda: dialog if not self.taps else [node("扫码连接")]
        self.app["find"]("扫码连接", boot=True, timeout=2)
        self.assertEqual(len(self.taps), 1)
        self.taps.clear()
        self.screen = lambda: dialog
        with self.assertRaises(RuntimeError):
            self.app["find"]("扫码连接", boot=True, timeout=2)
        self.assertEqual(len(self.taps), 1)
        self.taps.clear()
        for screen, boot in (
            ([node("Moki isn't responding", "android:id/alertTitle"), wait], True),
            ([title, node("Wait", "android:id/aerr_close")], True),
            ([title, node("Wait", "android:id/aerr_wait", False)], True),
            (dialog, False),
        ):
            self.screen = lambda: screen
            with self.assertRaises(RuntimeError):
                self.app["find"]("扫码连接", boot=boot, timeout=1)
            self.assertFalse(self.taps)

    def test_slow_install_waits_once_and_preserves_normal_input_timeout(self):
        self.app["serial"] = "emulator-5554"
        with patch.object(subprocess, "check_output", return_value=b"Success") as invoke:
            self.app["adb"]("install", "-t", "test.apk")
            invoke.assert_called_once_with(["adb", "-s", "emulator-5554", "install", "-t", "test.apk"],
                                           timeout=180, stderr=None)
            invoke.reset_mock()
            self.app["adb"]("shell", "input", "text", self.code)
            self.assertEqual(invoke.call_count, 1)
            self.assertEqual(invoke.call_args.kwargs, {"timeout": 30, "stderr": subprocess.PIPE})

    def test_input_must_match_before_enter(self):
        self.screen = lambda: [node(self.code if self.now >= 0.7 else "partial", "android:id/edit")]
        self.app["enter_invitation"](self.code)
        self.assertEqual(self.enters, 1)
        self.assertGreaterEqual(self.now, 0.7)
        self.screen = lambda: self.overview
        self.wait()
        self.assertEqual(len(self.taps), 1)  # focus, no retry

    def test_wrong_input_is_never_submitted(self):
        self.screen = lambda: [node("partial", "android:id/edit"), node(self.code)]
        with self.assertRaisesRegex(RuntimeError, "did not match") as error:
            self.app["enter_invitation"](self.code)
        self.assertNotIn(self.code, str(error.exception))
        self.assertEqual(self.enters, 0)

    def test_slow_accessibility_update_does_not_repeat_input(self):
        self.screen = lambda: [node(self.code if self.now >= 7 else "partial", "android:id/edit")]
        actions = []
        self.app["shell"] = lambda *args: (actions.append(args[:2]), self.shell(*args))
        self.app["enter_invitation"](self.code)
        self.assertEqual(actions.count(("input", "text")), 1)
        self.assertEqual(self.enters, 1)
        self.assertGreaterEqual(self.now, 7)

    def test_typing_error_hides_command(self):
        self.screen = lambda: [node("", "android:id/edit")]
        self.app.update(serial="synthetic", shell=lambda *args: self.app["adb"]("shell", *args))

        def fake_command(cmd, timeout, stderr=None):
            if self.code in cmd:
                self.assertEqual(stderr, subprocess.PIPE)
                raise subprocess.CalledProcessError(1, cmd, stderr=self.code)
            return b""

        with patch.object(subprocess, "check_output", fake_command):
            with self.assertRaisesRegex(RuntimeError, "Could not type") as error:
                self.app["enter_invitation"](self.code)
        self.assertNotIn(self.code, str(error.exception))
        self.assertTrue(error.exception.__suppress_context__)

    def test_old_error_outlives_tap_then_connects(self):
        def screen():
            if not self.taps or self.now - self.taps[0] < 0.9:
                return self.failure()
            return self.progress if self.now - self.taps[0] < 1.4 else self.overview

        self.screen = screen
        self.wait()
        self.assertEqual(len(self.taps), 1)
        self.assertGreaterEqual(self.taps[0], 1)
        self.assertIn("progress after retry", self.output.getvalue())

    def test_immediate_recovery(self):
        self.screen = lambda: self.overview if self.taps else self.failure()
        self.wait()
        self.assertEqual(len(self.taps), 1)

    def test_late_original_success_needs_no_retry(self):
        self.screen = lambda: self.failure() if self.now < 0.5 else self.overview
        self.wait()
        self.assertFalse(self.taps)

    def test_progress_alone_cannot_pass(self):
        self.screen = lambda: self.progress
        with self.assertRaisesRegex(RuntimeError, "Timed out waiting for 运行概览"):
            self.wait()
        self.assertFalse(self.taps)

    def test_persistent_error_cannot_establish_second_failure(self):
        self.screen = lambda: self.progress if self.now < 0.5 else self.failure()
        with self.assertRaisesRegex(RuntimeError, "No new pairing progress"):
            self.wait()
        self.assertEqual(len(self.taps), 1)
        self.assertGreaterEqual(self.now - self.taps[0], 45)

    def test_distinct_second_failure_does_not_trigger_third_attempt(self):
        self.screen = lambda: self.progress if self.taps and self.now - self.taps[0] < 0.6 else self.failure()
        with self.assertRaisesRegex(RuntimeError, "failed again"):
            self.wait()
        self.assertEqual(len(self.taps), 1)

    def test_changed_invitation_stops_retry(self):
        self.screen = lambda: self.failure(self.code if self.now < 0.8 else "changed")
        with self.assertRaisesRegex(RuntimeError, "changed before retry"):
            self.wait()
        self.assertFalse(self.taps)

    def test_disabled_button_never_tapped(self):
        self.screen = lambda: self.failure(enabled=False)
        with self.assertRaisesRegex(RuntimeError, "without a stable"):
            self.wait()
        self.assertFalse(self.taps)

    def test_explicit_rejections_are_not_retried(self):
        for label in ("配对码错误或已过期", "尝试过于频繁", "无法核实工作台身份", "电脑已取消或配对已过期"):
            with self.subTest(label=label):
                self.screen = lambda: [node(label + "。"), *self.failure()[1:]]
                with self.assertRaisesRegex(RuntimeError, label):
                    self.wait()
                self.assertFalse(self.taps)

    def test_timeout_never_reports_invitation_or_confirmation(self):
        for screen in (self.failure(), [node(self.code), node("取消配对")]):
            self.screen = lambda: screen
            with self.assertRaisesRegex(RuntimeError, "pairing screen") as error:
                self.app["find"]("missing", timeout=1)
            self.assertNotIn(self.code, str(error.exception))


if __name__ == "__main__":
    unittest.main()
