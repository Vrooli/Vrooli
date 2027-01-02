import os
import tempfile
import unittest
from pathlib import Path

from native_tools import AGENTS, native_tools


class NativeToolsTest(unittest.TestCase):
    def setUp(self):
        home = tempfile.TemporaryDirectory()
        self.addCleanup(home.cleanup)
        self.root = Path(home.name)
        self.browser = self.root / 'chromium-1200/chrome-linux/chrome'
        self.env = {'PATH': os.pathsep.join(['.', str(self.root / 'shims'), str(self.root)])}
        launcher = self.program('vrooli-agent-launcher')
        (self.root / 'shims').mkdir()
        for name in AGENTS.values():
            (self.root / 'shims' / name).symlink_to(launcher)
            self.program(name)

    def program(self, name):
        path = self.root / name
        path.parent.mkdir(exist_ok=True, parents=True)
        path.touch(mode=0o700)
        return path

    def test_skips_launcher_and_prefers_pinned_browser(self):
        self.program('chromium_headless_shell-1199/chrome-linux/headless_shell')
        self.program('chromium_headless_shell-999/chrome-linux/headless_shell')
        tools = native_tools(self.env, self.browser)
        self.assertIn('shell-1199/', tools['CHROME_BIN'])
        for key, name in AGENTS.items():
            self.assertEqual(tools[key], str(self.root / name))
        self.program(self.browser)
        self.assertEqual(native_tools(self.env, self.browser)['CHROME_BIN'], str(self.browser))

    def test_overrides_are_never_silently_replaced(self):
        self.program(self.browser)
        key = 'WC_TEST_CODEX_EXECUTABLE'
        custom = self.program('custom')
        self.assertEqual(native_tools({**self.env, key: str(custom)}, self.browser)[key], str(custom))
        for path in ['codex', '', str(self.root / 'shims/codex'), str(self.root / 'missing')]:
            with self.assertRaisesRegex(ValueError, key):
                native_tools({**self.env, key: path}, self.browser)

    def test_archive_only_needs_a_browser(self):
        self.program(self.browser)
        self.assertEqual(native_tools({}, self.browser, agents=False), {'CHROME_BIN': str(self.browser)})

    def test_reports_all_missing_dependencies(self):
        with self.assertRaises(ValueError) as failure:
            native_tools({'PATH': '.'}, self.browser)
        for key in [*AGENTS, 'CHROME_BIN']:
            self.assertIn(key, str(failure.exception))
