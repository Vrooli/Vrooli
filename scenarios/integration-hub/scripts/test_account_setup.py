import runpy
import unittest
from pathlib import Path
from unittest.mock import patch, Mock

module = runpy.run_path(str(Path(__file__).with_name("account-setup.py")))


class HandoffTest(unittest.TestCase):
    def test_existing_browser_is_kept_and_notification_says_leave_open(self):
        request = module["request"]
        runner = Mock()
        runner.check_output.return_value = "invocation"
        with patch.dict(request.__globals__, desktop_state=lambda: ("sign-in", 123), subprocess=runner):
            request(module["config"]())
        runner.run.assert_called_once()
        command = runner.run.call_args.args[0]
        self.assertEqual(command[:3], ["notification-hub", "notifications", "send"])
        body = command[command.index("--body") + 1]
        for value in ("OPEN", module["HOST"], module["config"]()["url"]):
            self.assertIn(value, body)

    def test_no_request_after_login(self):
        request = module["request"]
        runner = Mock()
        with patch.dict(request.__globals__, desktop_state=lambda: ("management-window", 123), subprocess=runner):
            request(module["config"]())
        runner.run.assert_not_called()

    def test_launch_preserves_owner_extensions(self):
        launch = module["launch"]
        runner = Mock()
        url = module["config"]()["url"]
        with patch.dict(launch.__globals__, subprocess=runner):
            launch(url)
        args = runner.run.call_args.args[0]
        self.assertEqual(args[args.index("/usr/bin/google-chrome"):],
                         ["/usr/bin/google-chrome", "--profile-directory=Default", "--new-window", url])


class ProvisionTest(unittest.TestCase):
    def test_storage_survives_failed_quote(self):
        save = module["save_billing"]
        setup = module["config"]()
        key = b"sk-or-" + b"x" * 50
        for exists, accepted in [(True, True), (False, False), (False, True)]:
            runner = Mock()
            runner.run.return_value = Mock(returncode=0 if accepted else 1, stdout=b"unpaid", stderr=b"HTTP 403")
            with patch.dict(save.__globals__, configured=Mock(side_effect=[exists, True]), subprocess=runner):
                result = save(setup, key)
            self.assertEqual(runner.run.call_count, 0 if exists else 2)
            if not exists:
                self.assertIn("provision", runner.run.call_args_list[0].args[0])
                self.assertIn("openrouter-quote", runner.run.call_args_list[1].args[0])
                self.assertEqual("failed" in result, not accepted)
            self.assertNotIn(key.decode(), result)
            for call in runner.run.call_args_list:
                self.assertNotIn(key.decode(), str(call.args))
                self.assertEqual(call.kwargs["input"], key)
