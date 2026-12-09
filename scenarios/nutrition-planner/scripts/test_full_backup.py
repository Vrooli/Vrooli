import importlib.util
import hashlib
import json
from pathlib import Path
import sqlite3
import tempfile
import unittest
import zipfile
from unittest import mock

MODULE_PATH = Path(__file__).with_name("full-backup.py")
spec = importlib.util.spec_from_file_location("full_backup", MODULE_PATH)
full_backup = importlib.util.module_from_spec(spec)
spec.loader.exec_module(full_backup)


class FullBackupTest(unittest.TestCase):
    def make_database(self, path):
        connection = sqlite3.connect(path)
        connection.execute("CREATE TABLE workspaces (id TEXT PRIMARY KEY)")
        connection.execute("INSERT INTO workspaces VALUES ('local')")
        connection.commit()
        connection.close()

    def test_round_trip_includes_artwork_and_config_and_removes_stale_files(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            db = root / "live.sqlite"
            data = root / "live-data"
            config = root / "live-config"
            self.make_database(db)
            artwork = data / "artwork/sha256/abc123"
            artwork.parent.mkdir(parents=True)
            artwork.write_bytes(b"generated image")
            (config / "artwork-prompts.json").parent.mkdir(parents=True)
            (config / "artwork-prompts.json").write_text('{"version":"local"}')
            bundle = root / "nooch.zip"
            full_backup.create(db, data, config, bundle)

            restored_db = root / "restored.sqlite"
            restored_data = root / "restored-data"
            restored_config = root / "restored-config"
            restored_data.mkdir()
            (restored_data / "stale").write_text("remove")
            full_backup.restore(bundle, restored_db, restored_data, restored_config)

            self.assertEqual("ok", sqlite3.connect(restored_db).execute("PRAGMA integrity_check").fetchone()[0])
            self.assertEqual(b"generated image", (restored_data / "artwork/sha256/abc123").read_bytes())
            self.assertFalse((restored_data / "stale").exists())
            self.assertEqual('{"version":"local"}', (restored_config / "artwork-prompts.json").read_text())

    def test_restore_rejects_corrupt_bundle_before_writing(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            db, data, config = root / "db", root / "data", root / "config"
            self.make_database(db)
            data.mkdir()
            config.mkdir()
            bundle = root / "backup.zip"
            full_backup.create(db, data, config, bundle)
            corrupt = root / "corrupt.zip"
            with zipfile.ZipFile(bundle) as source, zipfile.ZipFile(corrupt, "w") as target:
                for info in source.infolist():
                    payload = source.read(info.filename)
                    target.writestr(info, b"changed" if info.filename == "database/database.sqlite" else payload)
            restored = root / "restored.sqlite"
            with self.assertRaisesRegex(ValueError, "integrity"):
                full_backup.restore(corrupt, restored, root / "restored-data", root / "restored-config")
            self.assertFalse(restored.exists())

    def test_create_captures_committed_wal_pages_in_the_database_snapshot(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            db, data, config = root / "live.sqlite", root / "data", root / "config"
            data.mkdir()
            config.mkdir()
            connection = sqlite3.connect(db)
            connection.execute("PRAGMA journal_mode=WAL")
            connection.execute("PRAGMA wal_autocheckpoint=0")
            connection.execute("CREATE TABLE workspaces (id TEXT PRIMARY KEY)")
            connection.execute("INSERT INTO workspaces VALUES ('local')")
            connection.commit()
            wal = Path(f"{db}-wal")
            self.assertTrue(wal.exists() and wal.stat().st_size > 0)

            bundle = root / "backup.zip"
            full_backup.create(db, data, config, bundle)

            extracted = root / "snapshot.sqlite"
            with zipfile.ZipFile(bundle) as archive:
                extracted.write_bytes(archive.read("database/database.sqlite"))
            with sqlite3.connect(extracted) as restored:
                self.assertEqual("local", restored.execute("SELECT id FROM workspaces").fetchone()[0])
            connection.close()

    def test_restore_rejects_hash_valid_but_unusable_database_before_replacing_live_data(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            db, data, config = root / "db", root / "data", root / "config"
            self.make_database(db)
            data.mkdir()
            config.mkdir()
            bundle = root / "backup.zip"
            full_backup.create(db, data, config, bundle)
            invalid = root / "invalid-database.zip"
            with zipfile.ZipFile(bundle) as source:
                members = {info.filename: source.read(info.filename) for info in source.infolist()}
            members["database/database.sqlite"] = b"not sqlite"
            manifest = json.loads(members["manifest.json"])
            manifest["files"]["database/database.sqlite"] = {
                "bytes": len(members["database/database.sqlite"]),
                "sha256": hashlib.sha256(members["database/database.sqlite"]).hexdigest(),
            }
            members["manifest.json"] = (json.dumps(manifest) + "\n").encode()
            with zipfile.ZipFile(invalid, "w") as target:
                for name, payload in members.items():
                    target.writestr(name, payload)

            live_db = root / "live.sqlite"
            self.make_database(live_db)
            original = live_db.read_bytes()
            with self.assertRaisesRegex(ValueError, "usable SQLite"):
                full_backup.restore(invalid, live_db, root / "live-data", root / "live-config")
            self.assertEqual(original, live_db.read_bytes())

    def test_restore_rolls_back_all_destinations_when_install_fails_midway(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            source_db, source_data, source_config = root / "source.sqlite", root / "source-data", root / "source-config"
            self.make_database(source_db)
            source_data.mkdir()
            source_config.mkdir()
            (source_data / "artwork.bin").write_bytes(b"from backup")
            (source_config / "prompts.json").write_text('{"theme":"backup"}')
            bundle = root / "backup.zip"
            full_backup.create(source_db, source_data, source_config, bundle)

            live_db, live_data, live_config = root / "live.sqlite", root / "live-data", root / "live-config"
            self.make_database(live_db)
            live_db.write_bytes(b"original database bytes")
            live_data.mkdir()
            live_config.mkdir()
            (live_data / "keep.txt").write_text("original data")
            (live_config / "keep.txt").write_text("original config")
            original_replace = full_backup.os.replace

            def fail_config_install(source, destination):
                if Path(source).name.startswith(".live-config.restore-"):
                    raise OSError("simulated config installation failure")
                return original_replace(source, destination)

            with mock.patch.object(full_backup.os, "replace", side_effect=fail_config_install):
                with self.assertRaisesRegex(OSError, "simulated config installation failure"):
                    full_backup.restore(bundle, live_db, live_data, live_config)

            self.assertEqual(b"original database bytes", live_db.read_bytes())
            self.assertEqual("original data", (live_data / "keep.txt").read_text())
            self.assertEqual("original config", (live_config / "keep.txt").read_text())
            self.assertFalse((live_data / "artwork.bin").exists())
            self.assertFalse((live_config / "prompts.json").exists())

    def test_create_does_not_replace_an_existing_backup_without_explicit_flag(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            db, data, config, bundle = root / "db", root / "data", root / "config", root / "backup.zip"
            db.write_bytes(b"db")
            data.mkdir()
            config.mkdir()
            bundle.write_bytes(b"older backup")
            with self.assertRaisesRegex(ValueError, "already exists"):
                full_backup.create(db, data, config, bundle)
            self.assertEqual(b"older backup", bundle.read_bytes())

    def test_restore_rejects_filesystem_roots_before_touching_them(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            bundle = root / "not-needed.zip"
            with self.assertRaisesRegex(ValueError, "separate paths"):
                full_backup.restore(bundle, Path("/"), root / "data", root / "config")
            with self.assertRaisesRegex(ValueError, "separate paths"):
                full_backup.restore(bundle, Path.home(), root / "data", root / "config")

    def test_validate_rejects_archive_path_traversal(self):
        with tempfile.TemporaryDirectory() as temporary:
            archive = Path(temporary) / "unsafe.zip"
            payload = b"outside"
            manifest = {
                "format": "nooch.full-backup",
                "schemaVersion": 1,
                "files": {
                    "database/database.sqlite": {"bytes": 1, "sha256": hashlib.sha256(b"x").hexdigest()},
                    "../outside": {"bytes": len(payload), "sha256": hashlib.sha256(payload).hexdigest()},
                },
            }
            with zipfile.ZipFile(archive, "w") as bundle:
                bundle.writestr("manifest.json", json.dumps(manifest))
                bundle.writestr("database/database.sqlite", b"x")
                bundle.writestr("../outside", payload)
            with zipfile.ZipFile(archive) as bundle:
                with self.assertRaisesRegex(ValueError, "unsafe path"):
                    full_backup.validate(bundle)


if __name__ == "__main__":
    unittest.main()
