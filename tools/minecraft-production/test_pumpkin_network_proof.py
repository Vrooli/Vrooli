"""Offline contract tests for the bound in-child Pumpkin network proof."""

from datetime import datetime, timezone
import hashlib
import json
from pathlib import Path
import tempfile
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import record_pumpkin_exchange as runner


class CaptureProofTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        root = Path(self.temp.name)
        self.binary = root / "pumpkin"
        self.binary.write_bytes(b"fixture-pumpkin-binary")
        self.world = root / "world"
        self.world.mkdir()
        (self.world / "pumpkin.toml").write_text("fixture world source\n")
        self.invocation = "fixture-invocation-123"
        self.pumpkin_pid = 1234
        self.proc_root = root / "proc"
        process = self.proc_root / str(self.pumpkin_pid)
        (process / "net").mkdir(parents=True)
        (process / "fd").mkdir()
        (process / "ns").mkdir()
        (process / "exe").symlink_to(self.binary)
        net_namespace = root / "net-namespace"
        net_namespace.touch()
        (process / "ns" / "net").symlink_to(net_namespace)
        self.namespace = (process / "ns" / "net").stat().st_ino
        (process / "net" / "tcp").write_text(
            "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt uid timeout inode\n"
            "   0: 0100007F:63F5 00000000:0000 0A 00000000:00000000 00:00000000 00000000 "
            " 1000 0 424242\n")
        (process / "fd" / "7").symlink_to("socket:[424242]")
        self.listener_owner = {
            "pid": self.pumpkin_pid, "executable_matches_pumpkin": True,
            "namespace_inode": self.namespace,
            "local_address": "127.0.0.1", "local_port": 25589,
            "socket_inode": 424242,
        }
        self.proof = {
            "schema": "vrooli.private-game-capture-network-check/v3",
            "status": "pass", "network_namespace": "bwrap --unshare-net",
            "namespace_inode": self.namespace, "invocation_id": self.invocation,
            "world_source_sha256": runner.world_source_sha256(self.world),
            "pumpkin_binary_sha256": hashlib.sha256(self.binary.read_bytes()).hexdigest(),
            "pumpkin_pid": self.pumpkin_pid, "listener_owner": self.listener_owner,
            "local_pumpkin_listener": "127.0.0.1:25589",
            "local_pumpkin_tcp_probe": {"connected": True,
                "peer_address": ["127.0.0.1", 25589],
                "local_address": ["127.0.0.1", 40000]},
            "external_connect_errno": 101, "external_connect_error": "Network is unreachable",
            "interfaces": ["lo"], "routes": [],
            "recorded_at": datetime.now(timezone.utc).isoformat(),
        }

    def tearDown(self):
        self.temp.cleanup()

    def validate(self, proof=None):
        return runner.require_private_network(
            proof if proof is not None else self.proof, self.binary, 25589,
            namespace_inode=self.namespace, invocation_id=self.invocation,
            world_sha256=runner.world_source_sha256(self.world),
            pumpkin_pid=self.pumpkin_pid, proc_root=self.proc_root)

    def test_accepts_correctly_bound_proof(self):
        self.assertIs(self.validate(), self.proof)

    def test_accepts_listener_owned_by_matching_pumpkin_pid(self):
        owner = runner.require_listener_owned_by(
            self.pumpkin_pid, self.binary, 25589, namespace_inode=self.namespace,
            proc_root=self.proc_root)
        self.assertEqual(owner, self.listener_owner)

    def test_rejects_receipt_with_wrong_pumpkin_pid(self):
        self.proof["pumpkin_pid"] = self.pumpkin_pid + 1
        with self.assertRaisesRegex(RuntimeError, "different Pumpkin PID"):
            self.validate()

    def test_rejects_listener_owned_by_foreign_pid(self):
        (self.proc_root / str(self.pumpkin_pid) / "fd" / "7").unlink()
        foreign = self.proc_root / str(self.pumpkin_pid + 1)
        (foreign / "net").mkdir(parents=True)
        (foreign / "fd").mkdir()
        (foreign / "ns").mkdir()
        (foreign / "exe").symlink_to(self.binary)
        (foreign / "ns" / "net").symlink_to(self.proc_root / str(self.pumpkin_pid) / "ns" / "net")
        (foreign / "net" / "tcp").write_text(
            "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt uid timeout inode\n"
            "   0: 0100007F:63F5 00000000:0000 0A 00000000:00000000 00:00000000 00000000 "
            " 1000 0 525252\n")
        (foreign / "fd" / "7").symlink_to("socket:[525252]")
        with self.assertRaisesRegex(RuntimeError, "not owned by the selected Pumpkin PID"):
            runner.require_listener_owned_by(
                self.pumpkin_pid, self.binary, 25589, namespace_inode=self.namespace,
                proc_root=self.proc_root)

    def test_rejects_stale_proof(self):
        self.proof["recorded_at"] = "2000-01-01T00:00:00+00:00"
        with self.assertRaisesRegex(RuntimeError, "stale"):
            self.validate()

    def test_rejects_wrong_port_25590(self):
        self.proof["local_pumpkin_listener"] = "127.0.0.1:25590"
        self.proof["local_pumpkin_tcp_probe"]["peer_address"][1] = 25590
        with self.assertRaisesRegex(RuntimeError, "port"):
            self.validate()

    def test_rejects_foreign_namespace(self):
        self.proof["namespace_inode"] += 1
        with self.assertRaisesRegex(RuntimeError, "different network namespace"):
            self.validate()

    def test_rejects_non_loopback_interface(self):
        self.proof["interfaces"].append("eth0 UP 192.0.2.5/24")
        with self.assertRaisesRegex(RuntimeError, "loopback-only namespace"):
            self.validate()

    def test_rejects_nonempty_routes(self):
        self.proof["routes"] = ["default via 192.0.2.1"]
        with self.assertRaisesRegex(RuntimeError, "loopback-only namespace"):
            self.validate()

    def test_rejects_missing_deny(self):
        del self.proof["external_connect_errno"]
        with self.assertRaisesRegex(RuntimeError, "egress denial"):
            self.validate()

    def test_rejects_external_success(self):
        self.proof["external_connect_errno"] = 0
        self.proof["external_connect_error"] = "Success"
        with self.assertRaisesRegex(RuntimeError, "egress denial"):
            self.validate()

    def test_rejects_foreign_invocation_and_world(self):
        self.proof["invocation_id"] = "other"
        with self.assertRaisesRegex(RuntimeError, "different capture invocation"):
            self.validate()
        self.proof["invocation_id"] = self.invocation
        self.proof["world_source_sha256"] = "0" * 64
        with self.assertRaisesRegex(RuntimeError, "world source"):
            self.validate()


if __name__ == "__main__":
    unittest.main()
