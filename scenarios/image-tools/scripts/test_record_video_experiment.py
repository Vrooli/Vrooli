import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

SCRIPT = Path(__file__).with_name('record-video-experiment.py')
spec = importlib.util.spec_from_file_location('record_video_experiment', SCRIPT)
recorder = importlib.util.module_from_spec(spec)
spec.loader.exec_module(recorder)

class ReceiptInspectionTest(unittest.TestCase):
    def test_boot_and_process_classification(self):
        current = {'machine': '11111111-1111-1111-1111-111111111111', 'boot': '22222222-2222-2222-2222-222222222222'}
        owner = {'pid': 42, 'start_ticks': '123'}
        receipt = {'state': 'running', 'boot_identity': current, 'recorder_identity': owner}
        with patch.object(recorder, 'boot_identity', return_value=current), patch.object(recorder, 'process_identity', return_value=owner):
            self.assertEqual(recorder.inspect_receipt(receipt)['classification'], 'recorder_live')
            older = dict(receipt, boot_identity=dict(current, boot='33333333-3333-3333-3333-333333333333'))
            self.assertEqual(recorder.inspect_receipt(older)['classification'], 'interrupted_previous_boot')
            foreign = dict(receipt, boot_identity=dict(current, machine='44444444-4444-4444-4444-444444444444'))
            self.assertEqual(recorder.inspect_receipt(foreign)['classification'], 'unknown')
            malformed = dict(receipt, boot_identity=dict(current, boot='garbage'))
            self.assertEqual(recorder.inspect_receipt(malformed)['classification'], 'unknown')
            self.assertEqual(recorder.inspect_receipt({'state':'running'})['classification'], 'unknown')
        with patch.object(recorder, 'boot_identity', return_value=current), patch.object(recorder, 'process_identity', return_value={'pid':42,'start_ticks':'different'}):
            self.assertEqual(recorder.inspect_receipt(receipt)['classification'], 'recorder_not_observed_child_unknown')

    @unittest.skipUnless(Path('/proc/self/stat').exists() and recorder.boot_identity(), 'Linux boot identity required')
    def test_live_recorder_and_completed_receipt(self):
        with tempfile.TemporaryDirectory(prefix='video-recorder-test-', dir=Path.home()) as root:
            proc = subprocess.Popen([sys.executable, str(SCRIPT), '--root', root, '--', sys.executable, '-c', 'import time; time.sleep(1.5)'], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
            try:
                directory = Path(proc.stdout.readline().strip())
                receipt = directory / 'receipt.json'
                before = receipt.read_bytes()
                result = subprocess.run([sys.executable, str(SCRIPT), '--inspect', str(receipt)], check=True, capture_output=True, text=True)
                self.assertEqual(json.loads(result.stdout)['classification'], 'recorder_live')
                self.assertEqual(receipt.read_bytes(), before)
                _, err = proc.communicate(timeout=10)
                self.assertEqual(proc.returncode, 0, err)
                self.assertEqual(json.loads(receipt.read_text())['state'], 'complete')
                result = subprocess.run([sys.executable, str(SCRIPT), '--inspect', str(receipt)], check=True, capture_output=True, text=True)
                self.assertEqual(json.loads(result.stdout)['classification'], 'terminal')
            finally:
                if proc.poll() is None:
                    proc.kill()
                    proc.wait()

if __name__ == '__main__':
    unittest.main()
