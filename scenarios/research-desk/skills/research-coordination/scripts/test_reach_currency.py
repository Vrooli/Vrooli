"""Regression for stale reach passes in status and explain."""
import hashlib
import json
from pathlib import Path
import sys
import tempfile
from types import SimpleNamespace
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import model_checks
from research_model.shapes import check_cells


class ReachCurrency(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        home = Path(tmp.name)
        directory = home / 'topics/demo/model'
        directory.mkdir(parents=True)
        self.file = directory / 'MODEL.json'
        self.file.write_bytes(b'{}')
        topic = SimpleNamespace(home=home, dir=directory, name='demo', reading_errors=lambda row: [])
        self.check = dict(id='probe', workstream='w', name='test', targets=['linux'], command='run')
        self.ctx = SimpleNamespace(topic=topic, model={'checks': [self.check]})
        self.result = dict(value=1, command='run', exit_code=0, detail={}, finished_at='2026-01-01T00:00:00Z',
                           verified_inputs_sha256={'model/MODEL.json': hashlib.sha256(b'{}').hexdigest()})
        model_checks.record(topic, self.check, 'linux', 'command', self.result, None)
        self.row = json.loads((directory / 'readings.jsonl').read_text())
        self.assertEqual(self.state(), ('pass', True))

    def state(self):
        cells, lean, runs = check_cells(self.ctx, {'id': 'w'}, [self.row])
        self.assertEqual(runs, [self.row])
        return cells[0]['state'], lean[0]['now']

    def test_input_change_invalidates_pass_without_rewriting_history(self):
        self.file.write_bytes(b'{ }')
        self.assertEqual(self.state(), ('unrun', None))

    def test_unknown_supersedes_previous_pass(self):
        model_checks.record(self.ctx.topic, self.check, 'linux', 'command',
                            dict(self.result, value=None, exit_code=75), None)
        self.assertEqual(self.state(), ('unrun', None))

    def test_changed_command_requires_rerun(self):
        self.check['command'] = 'other'
        self.assertEqual(self.state(), ('unrun', None))

    def test_modified_receipt(self):
        Path(self.row['source']['ref']).write_text('{}')
        self.assertEqual(self.state(), ('unrun', None))


if __name__ == '__main__':
    unittest.main()
