from __future__ import annotations

import importlib.util
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("validate-terminal-free-guidance.py")
SPEC = importlib.util.spec_from_file_location("terminal_free_guidance", SCRIPT)
assert SPEC and SPEC.loader
validator = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(validator)


class TerminalFreeGuidanceTest(unittest.TestCase):
    def test_rejects_each_prohibited_command_in_operator_guides(self) -> None:
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            docs = root / "scenarios/example/docs/guides"
            docs.mkdir(parents=True)
            commands = (
                "ssh-keygen -t ed25519",
                "ssh-copy-id user@example.com",
                "sudo ufw allow 443/tcp",
                "vrooli-bridge onboard connect --host server",
                "scenario-to-cloud edge tls-renew \"$DEPLOYMENT_ID\"",
            )
            for index, command in enumerate(commands):
                (docs / f"guide-{index}.md").write_text(f"Run this setup step: `{command}`\n", encoding="utf-8")
            findings = validator.scan(root)
            self.assertEqual(
                {finding[2] for finding in findings},
                {"ssh-keygen", "ssh-copy-id", "ufw", "vrooli-bridge onboard", "edge tls-renew"},
            )

    def test_allows_provider_console_guidance_and_internal_technical_docs(self) -> None:
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            docs = root / "scenarios/example/docs/guides"
            internal = root / "scenarios/example/docs/internal"
            docs.mkdir(parents=True)
            internal.mkdir(parents=True)
            (docs / "provider.md").write_text("Create the server in the provider console and save its address.\n", encoding="utf-8")
            (internal / "security.md").write_text(
                "The implementation invokes `ssh-keygen`, Bridge onboarding, and `edge tls-renew` internally.\n",
                encoding="utf-8",
            )
            self.assertEqual(validator.scan(root), [])


if __name__ == "__main__":
    unittest.main()
