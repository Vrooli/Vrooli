import concurrent.futures
import hashlib
import json
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

import deliverable_records as records


PNG = b"\x89PNG\r\n\x1a\ncanary"


class DeliverableRecordsTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.owner = self.root / "owner"
        self.owner.mkdir()
        (self.owner / "work.png").write_bytes(PNG)
        self.manifest = {
            "deliverable_id": "work",
            "version": "v1",
            "at": "2026-11-24",
            "path": "work.png",
            "kind": "cover",
            "title": "Work",
            "provenance": {"source": "owner", "ref": "RETURN.md"},
            "summary": "The front cover at print size.",
            "made_with": [{"name": "FLUX.2 Klein 9B", "use": "cover painting", "license": "non-commercial",
                           "concern": "Selling the book needs a commercial license or a repaint."}],
            "partner_summary": "A book cover.",
        }

    def register(self, **changes):
        version = changes.get("version", "v1")
        if version != "v1" and "path" not in changes:
            (self.owner / f"{version}.png").write_bytes(PNG + version.encode())
            changes["path"] = f"{version}.png"
        return records.register(self.owner, self.manifest | changes)

    def test_a_new_record_names_a_listed_kind_and_says_what_an_outcome_shows(self):
        for kind, message in (("made-up-kind", "unknown kind"), ("strategy", "use 'strategy-memo'")):
            with self.subTest(kind=kind), self.assertRaisesRegex(records.RecordError, message):
                self.register(kind=kind)
        outcome = dict(self.manifest)
        del outcome["summary"]
        with self.assertRaisesRegex(records.RecordError, "summary is required for a cover"):
            records.register(self.owner, outcome)
        with self.assertRaisesRegex(records.RecordError, "summary must be printable text on one line"):
            self.register(summary="Two\nlines")
        with self.assertRaisesRegex(records.RecordError, "summary is required for a cover"):
            records.register(self.delegation_owner(), outcome)
        self.assertFalse((self.owner / records.DIRECTORY).exists())
        # A record an owner keeps about how work was done needs no reader's summary.
        process = records.register(self.owner, outcome | {"kind": "work-record"})
        self.assertNotIn("summary", process)
        self.assertEqual(records.kind_info("work-record"), {"label": "Work record", "group": "process", "listed": True,
                                                            "operator_review": False})
        self.assertEqual(records.kind_info("made-up-kind"), {"label": "Deliverable", "group": "outcome", "listed": False,
                                                             "operator_review": True})

    def test_media_records_say_what_shaped_them_and_carry_any_license_concern(self):
        recorded = self.register()
        self.assertEqual(recorded["made_with"][0]["concern"], "Selling the book needs a commercial license or a repaint.")
        silent = {key: value for key, value in self.manifest.items() if key != "made_with"}
        with self.assertRaisesRegex(records.RecordError, "made_with is required for a cover"):
            records.register(self.owner, silent | {"version": "v2"})
        for bad, message in (("FLUX", "made_with must be a list"), ([{"name": "FLUX"}], "missing"),
                             ([{"name": "FLUX", "use": "art", "terms": "x"}], "terms")):
            with self.subTest(bad=bad), self.assertRaisesRegex(records.RecordError, message):
                self.register(version="v3", made_with=bad)
        self.assertEqual(self.register(version="v4", made_with=[])["made_with"], [])  # nothing licensed went in: said, not skipped
        (self.owner / "notes.png").write_bytes(PNG + b"notes")
        records.register(self.owner, silent | {"deliverable_id": "notes", "kind": "report", "path": "notes.png"})

    def test_records_made_before_the_rules_still_scan_and_retry(self):
        registered = self.register()
        path = self.owner / records.DIRECTORY / "work" / "v1" / "manifest.json"
        old = json.loads(path.read_text())
        del old["summary"]
        old["kind"] = "strategy"
        path.chmod(0o600)
        path.write_text(json.dumps(old))
        entry, = records.scan([self.owner])["entries"]
        self.assertEqual((entry["status"], entry["manifest"]["kind"]), ("verified", "strategy"))
        self.assertEqual(records.kind_info("strategy")["label"], "Strategy memo")
        retry = {key: value for key, value in old.items() if key not in ("bytes", "sha256", "schema_version")}
        self.assertEqual(records.register(self.owner, retry)["recorded_at"], registered["recorded_at"])

    def test_every_listed_kind_has_a_label_a_group_and_a_live_replacement(self):
        for kind, row in records.KINDS.items():
            with self.subTest(kind=kind):
                self.assertRegex(kind, records.TOKEN)
                self.assertTrue(row["label"])
                self.assertIn(row["group"], ("outcome", "process"))
                if "use" in row:
                    self.assertNotIn("use", records.KINDS[row["use"]])
                    self.assertEqual(row["group"], records.KINDS[row["use"]]["group"])

    def test_a_version_recorded_by_one_portfolio_owner_is_refused_in_another(self):
        home = self.root / "home"
        first, second = (home / "portfolio" / "steward" / "delegations" / name for name in ("first", "second"))
        for owner in (first, second):
            shutil.copytree(self.owner, owner)
        for root in records.owner_roots(home):
            root.mkdir(parents=True, exist_ok=True)
        recorded = records.register(first, self.manifest, runtime_home=home)
        with self.assertRaisesRegex(records.RecordError, f"work@v1 is already recorded by {first}"):
            records.register(second, self.manifest | {"title": "A retry of the same work"}, runtime_home=home)
        self.assertFalse((second / records.DIRECTORY).exists())
        self.assertEqual(records.register(first, self.manifest, runtime_home=home), recorded)
        records.register(second, self.manifest | {"deliverable_id": "work-retry"}, runtime_home=home)
        result = records.scan_portfolio(home)
        self.assertEqual(([row["status"] for row in result["entries"]], result["issues"]), (["verified", "verified"], []))

    def test_an_owner_withdraws_a_mistaken_record_and_describes_an_old_one_without_rewriting_either(self):
        home = self.root / "home"
        first, second = (home / "portfolio" / "steward" / "delegations" / name for name in ("first", "second"))
        for root in records.owner_roots(home):
            root.mkdir(parents=True, exist_ok=True)
        for owner in (first, second):
            shutil.copytree(self.owner, owner)
            records.register(owner, self.manifest | {"kind": "work-record"})  # no runtime home: the old collision
        self.assertEqual({row["status"] for row in records.scan_portfolio(home)["entries"]}, {"duplicate"})
        kept = (first / records.DIRECTORY / "work" / "v1" / "manifest.json").read_bytes()
        event = {"deliverable_id": "work", "version": "v1", "action": "withdraw", "by": "second packet",
                 "note": "Recorded under an ID the first packet holds.", "replaced_by": "work-second@v1",
                 "at": "2026-12-02T20:00:00Z"}
        recorded = records.record_amendment(second, event)
        self.assertEqual(records.record_amendment(second, event), recorded)
        result = records.scan_portfolio(home)
        self.assertEqual(([(Path(row["owner"]).name, row["status"]) for row in result["entries"]], result["issues"]),
                         ([("first", "verified")], []))
        self.assertEqual([(row["replaced_by"], Path(row["manifest_path"]).parents[3].name) for row in result["withdrawn"]],
                         [("work-second@v1", "second")])
        self.assertTrue((second / records.DIRECTORY / "work" / "v1" / "files" / "work.png").is_file())
        # The withdrawn copy no longer holds the identity or its bytes.
        records.register(second, self.manifest | {"deliverable_id": "work-second", "kind": "work-record"}, runtime_home=home)
        described = records.record_amendment(first, {
            "deliverable_id": "work", "version": "v1", "action": "describe", "by": "first packet",
            "note": "Recorded before summaries were required.", "summary": "The cover as first drawn.",
            "at": "2026-12-02T20:05:00Z"})
        entries = {Path(row["owner"]).name: row for row in records.scan_portfolio(home)["entries"]}
        self.assertEqual((entries["first"]["summary"], entries["first"]["amendments"]), ("The cover as first drawn.", [described]))
        self.assertEqual(entries["second"]["summary"], "The front cover at print size.")
        self.assertEqual((first / records.DIRECTORY / "work" / "v1" / "manifest.json").read_bytes(), kept)
        for bad, message in (({"action": "describe"}, "describe carries the summary"),
                             ({"action": "withdraw", "summary": "x"}, "only describe does"),
                             ({"action": "retire"}, "action must be one of"), ({"version": "v9"}, "no recorded version")):
            with self.subTest(bad=bad), self.assertRaisesRegex(records.RecordError, message):
                records.record_amendment(first, event | {"at": "2026-12-02T21:00:00Z"} | bad)
        # A record that no longer parses can still be withdrawn by its folder.
        broken = first / records.DIRECTORY / "Hand-Made" / "v1"
        broken.mkdir(parents=True)
        (broken / "manifest.json").write_text('{"deliverable_id": "other"}')
        self.assertEqual([issue["code"] for issue in records.scan_portfolio(home)["issues"]], ["invalid_manifest"])
        with self.assertRaisesRegex(records.RecordError, "lowercase identifier"):
            records.record_amendment(first, event | {"deliverable_id": "../escape"})
        records.record_amendment(first, event | {"deliverable_id": "Hand-Made", "replaced_by": "work@v1"})
        self.assertEqual(records.scan_portfolio(home)["issues"], [])

    def delegation_owner(self):
        owner = self.root / "portfolio" / "steward" / "delegations" / "packet"
        shutil.copytree(self.owner, owner)
        return owner

    def event(self, manifest=None, *, show=None, **changes):
        version = changes.get("version", "v1")
        path = self.owner / records.DIRECTORY / "work" / version / "manifest.json"
        recorded = json.loads(path.read_text())
        if show is not None and "partner" not in changes:
            changes["partner"] = {"show": show, "preview_sha256": (recorded.get("preview") or recorded)["sha256"],
                                  **({"summary": "A book cover.", "summary_source": "owner"} if show else {})}
        return {
            "deliverable_id": "work",
            "version": version,
            "sha256": manifest["sha256"] if manifest else recorded["sha256"],
            "manifest_sha256": hashlib.sha256(path.read_bytes()).hexdigest(),
            "decision": "approve",
            "source": "hub",
            "ref": "request-id/answer-id",
            "at": "2026-11-24T15:30:00Z",
        } | changes

    def test_register_pins_bytes_and_repeated_registration_is_atomic(self):
        with concurrent.futures.ThreadPoolExecutor(max_workers=4) as executor:
            results = list(executor.map(lambda _: self.register(), range(8)))
        self.assertTrue(all(row == results[0] for row in results))
        self.assertEqual(results[0]["sha256"], hashlib.sha256(PNG).hexdigest())
        self.assertEqual(results[0]["bytes"], len(PNG))
        with self.assertRaises(records.RecordError):
            self.register(title="Changed")
        self.assertEqual(records.scan(self.root)["entries"][0]["manifest"], results[0])

    def test_rejects_relative_escape_symlink_and_bad_identity(self):
        outside = self.root / "outside.png"
        outside.write_bytes(PNG)
        (self.owner / "escape").symlink_to(outside)
        (self.owner / "alias").symlink_to(self.root, target_is_directory=True)
        for path in ("../outside.png", str(outside), "escape", "alias/outside.png", "./work.png", "a/../work.png"):
            with self.subTest(path=path), self.assertRaises((records.RecordError, OSError)):
                self.register(path=path)
        with self.assertRaises(records.RecordError):
            self.register(sha256="0" * 64)
        self.assertFalse((self.owner / records.DIRECTORY).exists())

    def test_drift_and_missing_are_reported(self):
        self.register()
        (self.owner / "work.png").write_bytes(PNG.replace(b"canary", b"broken"))
        drift = records.scan(self.root)
        self.assertEqual(drift["entries"][0]["status"], "invalid")
        self.assertEqual(drift["issues"][0]["code"], "artifact_invalid")
        (self.owner / "work.png").unlink()
        missing = records.scan(self.root)
        self.assertEqual(missing["entries"][0]["status"], "missing")
        self.assertEqual(missing["issues"][0]["code"], "artifact_missing")

    def test_delegation_cli_seals_one_copy_of_each_file(self):
        owner = self.delegation_owner()
        screen = owner / "shots" / "preview.png"
        screen.parent.mkdir()
        screen.write_bytes(PNG + b"preview")
        (owner / "proof.md").write_bytes(b"Stable evidence\n")
        (owner / "RETURN.md").write_text("Finishing the return\n")
        request = self.manifest | {
            "parts": [{"role": "screenshot", "path": "shots/preview.png"}],
            "preview": {"path": "shots/preview.png"},
            "evidence": {"path": "proof.md"},
        }
        run = subprocess.run([sys.executable, records.__file__, "register", "--owner", str(owner), "--record", "-"],
                             input=json.dumps(request), text=True, capture_output=True, check=True)
        manifest = json.loads(run.stdout)
        retained = owner / records.DIRECTORY / "work" / "v1" / "files"
        self.assertEqual(owner / manifest["path"], retained / "work.png")
        self.assertEqual(owner / manifest["preview"]["path"], retained / "shots" / "preview.png")
        self.assertEqual(manifest["preview"]["path"], manifest["parts"][0]["path"])
        self.assertEqual({path for path in retained.rglob("*") if path.is_file()},
                         {retained / "work.png", retained / "shots" / "preview.png", retained / "proof.md"})
        self.assertEqual(records.register(owner, request), manifest)

        (owner / "work.png").write_bytes(PNG + b"new revision")
        screen.unlink()
        (owner / "proof.md").write_bytes(b"New evidence\n")
        (owner / "RETURN.md").write_text("Deliverable: work@v1\n")
        with self.assertRaises((OSError, records.RecordError)):
            records.register(owner, request)
        self.assertEqual(records.register(owner, manifest), manifest)
        result = records.scan(owner)
        self.assertFalse(result["issues"])
        entry, = result["entries"]
        self.assertEqual(Path(entry["path"]).read_bytes(), PNG)
        self.assertEqual(Path(entry["preview_path"]).read_bytes(), PNG + b"preview")
        self.assertEqual(Path(entry["evidence_path"]).read_bytes(), b"Stable evidence\n")
        records.record_verdict(owner, {
            "deliverable_id": "work", "version": "v1", "sha256": manifest["sha256"],
            "manifest_sha256": entry["manifest_sha256"], "decision": "approve", "source": "operator-file",
            "ref": "proof-of-approval", "at": "2026-11-24T15:30:00Z",
            "partner": {"show": True, "summary": "A book cover.", "summary_source": "owner",
                        "preview_sha256": manifest["preview"]["sha256"]},
        })
        highlight, = records.partner_entries(records.scan(owner))
        self.assertEqual(Path(highlight["preview_path"]), retained / "shots" / "preview.png")

    def test_delegation_failed_attempt_leaves_no_version_and_retries(self):
        owner = self.delegation_owner()
        (owner / "RETURN.md").write_text("May change after registration.\n")
        with self.assertRaisesRegex(records.RecordError, "use RETURN.md as provenance"):
            records.register(owner, self.manifest | {"evidence": {"path": "RETURN.md"}})
        with self.assertRaisesRegex(records.RecordError, "does not match"):
            records.register(owner, self.manifest | {"sha256": "0" * 64})
        with self.assertRaises(FileNotFoundError):
            records.register(owner, self.manifest | {"parts": [{"role": "print", "path": "missing.pdf"}]})
        identity = owner / records.DIRECTORY / "work"
        self.assertFalse(list(identity.iterdir()))
        self.assertEqual(records.scan(owner), {"entries": [], "withdrawn": [], "issues": []})
        sealed = records.register(owner, self.manifest)
        self.assertEqual(records.register(owner, self.manifest), sealed)

    def test_delegation_version_publication_is_atomic_for_concurrent_registrations(self):
        owner = self.delegation_owner()
        (owner / "second.png").write_bytes(PNG + b"different artifact")
        other = self.manifest | {"path": "second.png"}
        with concurrent.futures.ThreadPoolExecutor(max_workers=8) as executor:
            attempts = [executor.submit(records.register, owner, request) for request in [self.manifest, other] * 4]
            successes = []
            for attempt in attempts:
                try:
                    successes.append(attempt.result())
                except records.RecordError as error:
                    self.assertIn("version already exists with different content or metadata", str(error))
        self.assertEqual(len(successes), 4)
        self.assertTrue(all(result == successes[0] for result in successes))
        version = owner / records.DIRECTORY / "work" / "v1"
        self.assertEqual(list(version.parent.iterdir()), [version])
        self.assertEqual(list((version / "files").iterdir()), [owner / successes[0]["path"]])
        self.assertFalse(records.scan(owner)["issues"])

    def test_delegation_sealed_paths_cannot_reference_other_versions_or_record_files(self):
        owner = self.delegation_owner()
        v1 = records.register(owner, self.manifest)
        (owner / "work2.png").write_bytes(PNG + b"v2")
        with self.assertRaisesRegex(records.RecordError, "already work@v1"):
            records.register(owner, self.manifest | {"version": "v2"})
        v2 = self.manifest | {"version": "v2", "path": "work2.png"}
        for path in (v1["path"], ".deliverables/work/v2/manifest.json", ".deliverables/work/v2/files",
                     ".deliverables/work/v2/files/.deliverables/nested"):
            with self.subTest(path=path), self.assertRaises(records.RecordError):
                records.register(owner, v2 | {"path": path})
        records.register(owner, v2)
        v2_path = owner / records.DIRECTORY / "work" / "v2" / "manifest.json"
        manifest = json.loads(v2_path.read_text())
        v2_path.write_text(json.dumps(manifest | {"path": v1["path"]}))
        self.assertEqual([issue["code"] for issue in records.scan(owner)["issues"]], ["invalid_manifest"])

    def test_prior_delegation_record_can_be_retried_without_rewriting(self):
        (self.owner / "RETURN.md").write_text("Historical return\n")
        request = self.manifest | {"evidence": {"path": "RETURN.md"}}
        original = records.register(self.owner, request)
        owner = self.delegation_owner()
        self.assertEqual(records.register(owner, request), original)
        self.assertEqual(records.scan(owner)["entries"][0]["manifest"], original)
        (owner / "work.png").write_bytes(PNG + b"updated")
        self.assertEqual(records.scan(owner)["issues"][0]["code"], "artifact_invalid")

    def test_backup_copy_and_overlapping_roots_do_not_duplicate_authority(self):
        self.register()
        shutil.copytree(self.owner, self.root / "backups" / "owner")
        (self.root / "alias").symlink_to(self.owner, target_is_directory=True)
        result = records.scan([self.owner, self.root])
        self.assertEqual(len(result["entries"]), 1)
        self.assertFalse(result["issues"])
        shutil.copytree(self.owner, self.root / "extra")
        result = records.scan(self.root)
        self.assertEqual([row["status"] for row in result["entries"]], ["duplicate", "duplicate"])
        self.assertEqual({issue["code"] for issue in result["issues"]}, {"duplicate_version"})

    def test_portfolio_scope_probes_canonical_owners_only(self):
        runtime = self.root / "runtime"
        portfolio = self.root / "custom-portfolio"
        topic_run = runtime / "research" / "topics" / "books" / "runs" / "launch"
        page = portfolio / "pages" / "reports"
        delegation = portfolio / "steward" / "delegations" / "work"
        backup = topic_run / "backups" / "snapshot"
        for index, owner in enumerate((topic_run, page, delegation, backup, self.owner)):
            owner.mkdir(parents=True, exist_ok=True)
            (owner / "work.png").write_bytes(PNG)
            records.register(owner, self.manifest | {"deliverable_id": f"work-{index}"})
        result = records.scan_portfolio(runtime, portfolio=portfolio, extra_owners=[self.owner])
        self.assertFalse(result["issues"])
        self.assertEqual({entry["manifest"]["deliverable_id"] for entry in result["entries"]},
                         {"work-0", "work-1", "work-2", "work-4"})
        self.assertTrue(records.is_portfolio_owner(topic_run, runtime, portfolio=portfolio))
        self.assertFalse(records.is_portfolio_owner(backup, runtime, portfolio=portfolio))

    def test_scoped_cli_never_writes_a_record_discovery_would_skip(self):
        runtime = self.root / "runtime"
        owner = runtime / "research" / "topics" / "books" / "work" / "edition"
        nested = owner / "evidence"
        nested.mkdir(parents=True)
        (runtime / "portfolio" / "pages").mkdir(parents=True)
        (runtime / "portfolio" / "steward" / "delegations").mkdir(parents=True)
        (nested / "work.png").write_bytes(PNG)
        args = [sys.executable, records.__file__, "register", "--runtime-home", str(runtime), "--record", "-", "--owner"]
        rejected = subprocess.run([*args, str(nested)], input=json.dumps(self.manifest), text=True, capture_output=True)
        self.assertEqual(rejected.returncode, 1)
        self.assertIn("outside the portfolio discovery layout", rejected.stderr)
        self.assertFalse((nested / records.DIRECTORY).exists())

        request = self.manifest | {"path": "evidence/work.png"}
        accepted = subprocess.run([*args, str(owner)], input=json.dumps(request), text=True, capture_output=True, check=True)
        inventory = records.scan_portfolio(runtime)
        self.assertFalse(inventory["issues"])
        entry, = inventory["entries"]
        self.assertEqual(entry["status"], "verified")
        self.assertEqual(entry["manifest"], json.loads(accepted.stdout))

    def test_weekly_outcome_is_explicit_validated_and_pinned_to_the_version(self):
        outcome = {"title": "Layout verified", "summary": "The final print layout passed review."}
        for invalid in (None, {}, outcome | {"path": "private.md"}, outcome | {"title": "Two\nlines"},
                        outcome | {"summary": "a" * 401}, outcome | {"summary": "A\u202eB"}):
            with self.subTest(invalid=invalid), self.assertRaises(records.RecordError):
                self.register(weekly_outcome=invalid)
        self.assertFalse((self.owner / records.DIRECTORY).exists())

        self.register(weekly_outcome=outcome)
        with self.assertRaisesRegex(records.RecordError, "version already exists"):
            self.register(weekly_outcome=outcome | {"summary": "Changed summary"})
        inventory = records.scan(self.owner)
        self.assertFalse(inventory["issues"])
        self.assertEqual(inventory["entries"][0]["manifest"]["weekly_outcome"], outcome)
        self.assertEqual(records.partner_entries(inventory), [])

    def test_verdict_exact_binding_and_repeat_not_mutating(self):
        manifest = self.register(review_requested=True)
        entry = records.scan(self.root)["entries"][0]
        with self.assertRaises(records.RecordError):
            records.record_verdict(self.owner, self.event(manifest, manifest_sha256="1" * 64))
        with self.assertRaises(records.RecordError):
            records.record_verdict(self.owner, self.event(manifest, sha256="1" * 64))
        event = self.event(manifest, manifest_sha256=entry["manifest_sha256"])
        with self.assertRaisesRegex(records.RecordError, "manifest the operator reviewed"):
            records.record_verdict(self.owner, {k: v for k, v in event.items() if k != "manifest_sha256"})
        with concurrent.futures.ThreadPoolExecutor(max_workers=4) as executor:
            results = list(executor.map(lambda _: records.record_verdict(self.owner, event), range(8)))
        self.assertTrue(all(row == results[0] for row in results))
        with self.assertRaises(records.RecordError):
            records.record_verdict(self.owner, event | {"decision": "revise"})
        exact = records.scan(self.root)["entries"][0]
        self.assertEqual(len(exact["verdicts"]), 1)
        self.assertEqual(results[0], records.effective_verdict(exact))
        path = Path(exact["manifest_path"])
        path.write_text(json.dumps(manifest | {"partner_summary": "Edited text"}))
        edited = records.scan(self.root)
        self.assertIn("invalid_verdict", {i["code"] for i in edited["issues"]})
        self.assertFalse(records.partner_entries(edited))

    def test_partner_entries_window_and_explicit_consent(self):
        self.register()
        self.register(version="v2", at="2026-11-25")
        self.register(version="v3", at="2026-11-26")
        self.assertEqual(records.partner_entries(records.scan(self.root)), [])
        records.record_verdict(self.owner, self.event(score=8, show=True, decision="rate_only"))
        records.record_verdict(self.owner, self.event(version="v2", ref="v2", at="2026-11-25T16:00:00Z", show=False))
        records.record_verdict(self.owner, self.event(version="v3", ref="v3", at="2026-11-26T16:00:00Z"))
        result = records.scan(self.root)
        self.assertEqual([e["manifest"]["version"] for e in records.partner_entries(result)], ["v1"])
        records.record_verdict(self.owner, self.event(version="v3", ref="v3-show", at="2026-11-26T17:00:00Z", show=True,
                                                      decision="feedback_only",
                                                      partner={"show": True, "summary": "His words.", "summary_source": "operator",
                                                               "preview_sha256": hashlib.sha256(PNG + b"v3").hexdigest()}))
        result = records.scan(self.root)
        latest, = records.partner_entries(result)
        self.assertEqual((latest["manifest"]["version"], latest["partner_summary"]), ("v3", "His words."))
        highlight, = records.partner_entries(result, "2026-11-25T17:00:00Z", start="2026-11-24", end="2026-11-25")
        self.assertEqual(highlight["manifest"]["version"], "v1")
        self.assertEqual(highlight["partner_preview"]["mime"], "image/png")
        self.assertEqual(highlight["partner_verdict"]["score"], 8)
        self.assertFalse(records.partner_entries(result, "2026-11-24T14:00:00Z"))
        with self.assertRaisesRegex(records.RecordError, "exact preview"):
            records.record_verdict(self.owner, self.event(ref="wrong-preview", show=True, decision="feedback_only",
                                                          partner={"show": True, "summary": "x", "summary_source": "owner",
                                                                   "preview_sha256": "0" * 64}))

    def test_preview_drift_fails_closed_without_falling_back_to_primary(self):
        preview = self.owner / "preview.mp4"
        preview.write_bytes(b"\x00\x00\x00\x10ftypisom")
        self.register(preview={"path": "preview.mp4"})
        records.record_verdict(self.owner, self.event(show=True))
        highlight, = records.partner_entries(records.scan(self.root))
        self.assertEqual(highlight["partner_preview"]["mime"], "video/mp4")
        preview.write_bytes(b"\x00\x00\x00\x10ftypiso2")
        result = records.scan(self.root)
        self.assertIn("preview_invalid", {i["code"] for i in result["issues"]})
        self.assertEqual(records.partner_entries(result), [])
        revoke = self.event(ref="revoke", decision="feedback_only", at="2026-11-25T00:00:00Z", show=False)
        self.assertFalse(records.record_verdict(self.owner, revoke)["partner"]["show"])

    def test_verdict_source_reuse_across_versions_is_reported(self):
        self.register()
        self.register(version="v2")
        records.record_verdict(self.owner, self.event(show=True))
        records.record_verdict(self.owner, self.event(version="v2", show=True))
        result = records.scan(self.root)
        self.assertEqual({issue["code"] for issue in result["issues"]}, {"duplicate_verdict_source"})
        self.assertEqual(records.partner_entries(result), [])

    def test_package_drift_and_ratings_keep_their_own_scope(self):
        alternate = self.owner / "print.pdf"
        alternate.write_bytes(b"%PDF-1.4 print format")
        self.register(parts=[{"role": "print", "path": alternate.name}])
        records.record_verdict(self.owner, self.event(show=True))
        rating = self.event(ref="operator-score", at="2026-11-25T00:00:00Z", decision="rate_only")
        rating["score"] = 7
        records.record_verdict(self.owner, rating)
        result = records.scan(self.root)
        entry, = result["entries"]
        self.assertEqual(records.effective_verdict(entry)["score"], 7)
        self.assertEqual(records.partner_entries(result)[0]["partner_verdict"]["decision"], "approve")

        alternate.write_bytes(b"%PDF-1.4 different print format")
        result = records.scan(self.root)
        self.assertIn("package_part_invalid", {row["code"] for row in result["issues"]})
        self.assertEqual(records.partner_entries(result), [])

    def test_revocation_and_same_time_conflict_drop_the_partner_answer(self):
        self.register()
        self.register(version="v2")
        records.record_verdict(self.owner, self.event(show=True))
        records.record_verdict(self.owner, self.event(ref="operator-reversal", at="2026-11-25T01:00:00Z",
                                                       decision="feedback_only", show=False))
        records.record_verdict(self.owner, self.event(ref="v2-approve", version="v2", show=True))
        records.record_verdict(self.owner, self.event(ref="v2-revise", version="v2", decision="revise", show=False))
        records.record_verdict(self.owner, self.event(ref="v2-score", version="v2", decision="rate_only", score=8))
        result = records.scan(self.root)
        self.assertFalse(records.partner_entries(result))
        disputed = next(entry for entry in result["entries"] if entry["manifest"]["version"] == "v2")
        self.assertIsNone(records.partner_choice(disputed))
        self.assertIn("conflicting_verdicts", {i["code"] for i in result["issues"]})
        highlight, = records.partner_entries(result, "2026-11-24T16:00:00Z")
        self.assertEqual(highlight["manifest"]["version"], "v1")

    def test_identical_bytes_are_one_version_and_audit_names_old_pairs(self):
        self.register()
        with self.assertRaisesRegex(records.RecordError, "already work@v1"):
            self.register(version="v1-weekly", path="work.png")
        twin = self.owner / records.DIRECTORY / "work" / "v1-weekly"
        shutil.copytree(self.owner / records.DIRECTORY / "work" / "v1", twin)
        manifest = json.loads((twin / "manifest.json").read_text())
        (twin / "manifest.json").write_text(json.dumps(manifest | {"version": "v1-weekly"}))
        codes = [i["code"] for i in records.scan(self.root)["issues"]]
        self.assertEqual(codes, ["identical_versions", "identical_versions"])

    def test_owner_disposition_binds_to_an_operator_verdict(self):
        self.register()
        records.record_verdict(self.owner, self.event(decision="revise", ref="hub-answer"))
        promise = {"deliverable_id": "work", "version": "v1", "verdict_ref": "hub-answer", "action": "revising",
                   "owner": "niche-book-production", "note": "Second observation block moves to page 2.",
                   "due": "2026-12-04", "at": "2026-12-01T10:00:00Z"}
        with self.assertRaisesRegex(records.RecordError, "revising needs due"):
            records.record_disposition(self.owner, {k: v for k, v in promise.items() if k != "due"})
        with self.assertRaisesRegex(records.RecordError, "verdict_ref"):
            records.record_disposition(self.owner, promise | {"verdict_ref": "unknown"})
        self.assertEqual(records.record_disposition(self.owner, promise), records.record_disposition(self.owner, promise))
        entry, = records.scan(self.root)["entries"]
        self.assertEqual([(d["action"], d["due"]) for d in entry["dispositions"]], [("revising", "2026-12-04")])

    def relocatable(self):
        run = self.owner / "run-20261201" / "media"
        run.mkdir(parents=True)
        (run / "cut.mp4").write_bytes(b"\x00\x00\x00\x18ftypisom" + b"cut")
        (run / "SHA256SUMS").write_text("sums\n")
        (run / "preview.png").write_bytes(PNG + b"run")
        self.manifest |= {"path": "run-20261201/media/cut.mp4", "kind": "video",
                          "parts": [{"role": "shell", "path": "work.png"}],
                          "preview": {"path": "run-20261201/media/preview.png"},
                          "evidence": {"path": "run-20261201/media/SHA256SUMS"},
                          "provenance": {"source": "owner-evidence", "ref": "run-20261201/media/SHA256SUMS"}}
        recorded = self.register()
        records.record_verdict(self.owner, self.event(decision="revise", ref="hub-answer", show=True))
        records.record_disposition(self.owner, {"deliverable_id": "work", "version": "v1", "verdict_ref": "hub-answer",
                                                "action": "applied", "owner": "tool-sites", "note": "Recut.",
                                                "at": "2026-12-01T10:00:00Z"})
        return recorded

    def test_recover_primary_preserves_other_version_at_shared_path(self):
        self.register()
        source = self.owner / "work.png"
        archive = self.owner / "old.png"
        original = source.read_bytes()
        source.write_bytes(PNG + b"new")
        self.register(version="v2", path="work.png")
        archive.write_bytes(b"x" * len(original))
        def recover():
            return records.recover_primary(self.owner, "work", "v1", "work.png", "old.png",
                                           by="test", note="Recovered archived copy.")
        with self.assertRaises(records.RecordError):
            recover()
        archive.write_bytes(original)
        recover()
        entries = records.scan(self.owner, recursive=False)["entries"]
        self.assertEqual({e["manifest"]["version"]: (e["status"], e["manifest"]["path"]) for e in entries},
                         {"v1": ("verified", "old.png"), "v2": ("verified", "work.png")})
        self.assertEqual(source.read_bytes(), PNG + b"new")
        with self.assertRaises(records.RecordError):
            recover()

    def test_relocate_moves_pinned_files_and_keeps_digests_verdicts_and_history(self):
        recorded = self.relocatable()
        version = self.owner / records.DIRECTORY / "work" / "v1"
        before = {path.relative_to(version): path.read_bytes() for path in version.rglob("*.json")}
        result = records.relocate(self.owner, "run-20261201", "runs/run-20261201", by="tool-sites", note="Dated run.",
                                  at="2026-12-01T12:00:00Z")
        self.assertTrue(result["moved"])
        self.assertEqual([row["version"] for row in result["versions"]], ["v1"])
        self.assertFalse((self.owner / "run-20261201").exists())
        # The manifest, verdict and disposition bytes are untouched; one relocation event is added.
        after = {path.relative_to(version): path.read_bytes() for path in version.rglob("*.json")}
        self.assertEqual({k: v for k, v in after.items() if k.parts[0] != "relocations"}, before)
        self.assertEqual([k.parts[0] for k in after.keys() - before.keys()], ["relocations"])
        scan = records.scan(self.root)
        entry, = scan["entries"]
        self.assertEqual((scan["issues"], entry["status"], entry["verdicts_valid"]), ([], "verified", True))
        self.assertEqual(entry["manifest"]["path"], "runs/run-20261201/media/cut.mp4")
        self.assertEqual(entry["manifest"]["parts"][0]["path"], "work.png")  # outside the moved folder
        self.assertEqual(entry["manifest"]["provenance"]["ref"], "runs/run-20261201/media/SHA256SUMS")
        self.assertEqual(entry["evidence_path"], str(self.owner / "runs/run-20261201/media/SHA256SUMS"))
        self.assertEqual(entry["manifest"]["sha256"], recorded["sha256"])
        self.assertEqual([d["action"] for d in entry["dispositions"]], ["applied"])
        self.assertEqual(records.partner_entries(scan)[0]["preview_path"], str(self.owner / "runs/run-20261201/media/preview.png"))
        # An approval after the move verifies the files at their new place against the same manifest digest.
        records.record_verdict(self.owner, self.event(ref="hub-approve", at="2026-12-02T09:00:00Z"))
        # A second move chains through both events.
        records.relocate(self.owner, "runs/run-20261201/media", "runs/run-20261201/final", by="tool-sites", note="Rename.",
                         at="2026-12-01T13:00:00Z")
        entry, = records.scan(self.root)["entries"]
        self.assertEqual((entry["status"], entry["manifest"]["path"]), ("verified", "runs/run-20261201/final/cut.mp4"))

    def test_relocate_refuses_unsafe_moves_and_completes_an_interrupted_one(self):
        self.relocatable()
        (self.owner / "taken").mkdir()
        (self.owner / "loose").mkdir()
        (self.owner / "loose" / "notes.md").write_text("x")
        move = dict(by="tool-sites", note="Dated run.")
        for source, target, message in (("run-20261201", "taken", "already exists"),
                                        ("run-20261201", "run-20261201/inner", "separate paths"),
                                        ("loose", "runs/loose", "no registered version pins"),
                                        ("missing", "runs/missing", "nothing to relocate"),
                                        ("run-20261201", "../outside", "normalized relative")):
            with self.assertRaisesRegex(records.RecordError, message):
                records.relocate(self.owner, source, target, **move)
        (self.owner / "run-20261201" / "media" / "SHA256SUMS").write_text("drifted\n")
        with self.assertRaisesRegex(records.RecordError, "repair these records"):
            records.relocate(self.owner, "run-20261201", "runs/run-20261201", **move)
        (self.owner / "run-20261201" / "media" / "SHA256SUMS").write_text("sums\n")

        def interrupted(old, new):
            old.rename(new)
            raise OSError("interrupted after the move")

        with self.assertRaisesRegex(OSError, "interrupted"):
            records.relocate(self.owner, "run-20261201", "runs/run-20261201", move=interrupted, **move)
        entry, = records.scan(self.root)["entries"]
        self.assertEqual(entry["status"], "missing")  # detected, not silently wrong
        result = records.relocate(self.owner, "run-20261201", "runs/run-20261201", **move)
        self.assertFalse(result["moved"])
        entry, = records.scan(self.root)["entries"]
        self.assertEqual(entry["status"], "verified")
        with self.assertRaisesRegex(records.RecordError, "nothing to relocate"):
            records.relocate(self.owner, "run-20261201", "runs/run-20261201", **move)

    def test_a_tampered_relocation_is_an_audit_issue(self):
        self.relocatable()
        records.relocate(self.owner, "run-20261201", "runs/run-20261201", by="tool-sites", note="Dated run.")
        event, = (self.owner / records.DIRECTORY / "work" / "v1" / "relocations").iterdir()
        event.write_text(json.dumps(json.loads(event.read_text()) | {"to": "elsewhere"}))
        result = records.scan(self.root)
        self.assertIn("invalid_relocation", [issue["code"] for issue in result["issues"]])
        self.assertEqual(result["entries"][0]["status"], "missing")

    def critique(self, version="v1", **changes):
        return self.event(version=version, decision="rate_only", score=6, judge="critic:book-reader-v1",
                          source="critic-file", ref=f"runs/critic/{version}/scorecard.json", at="2026-11-26T10:00:00Z",
                          comparisons=[{"reference": "peer-1", "result": "lose", "critical": 1, "cites": ["p. 12"]}]) | changes

    def test_a_critic_verdict_names_its_judge_and_never_reads_as_the_operators(self):
        self.register()
        records.record_verdict(self.owner, self.event(decision="rate_only", score=9, ref="hub-rating"))
        recorded = records.record_verdict(self.owner, self.critique(scale="absolute", publish_as_is=False))
        self.assertEqual(recorded["comparisons"][0], {"reference": "peer-1", "result": "lose", "critical": 1, "cites": ["p. 12"]})
        entry, = records.scan(self.root)["entries"]
        self.assertEqual([records.judge_of(v) for v in entry["verdicts"]], ["operator"])
        self.assertEqual([v["judge"] for v in entry["critiques"]], ["critic:book-reader-v1"])
        # His latest decision is still his own, though the critique is newer.
        self.assertEqual(records.effective_verdict(entry)["ref"], "hub-rating")
        with self.assertRaisesRegex(records.RecordError, "verdict_ref"):
            records.record_disposition(self.owner, {"deliverable_id": "work", "version": "v1", "action": "applied",
                                                    "verdict_ref": "runs/critic/v1/scorecard.json", "owner": "books",
                                                    "note": "A critique is not his verdict.", "at": "2026-11-27T10:00:00Z"})

    def test_judge_scale_publish_and_comparisons_are_validated_strictly(self):
        self.register()
        comparison = {"reference": "peer-1", "result": "win", "critical": 0, "cites": ["0:12"]}
        refused = {
            "critic with an operator source": ({"source": "hub"}, "source is critic-file"),
            "operator with a critic source": ({"judge": "operator"}, "source must be one of hub"),
            "unstated judge with a critic source": ({"judge": None}, "source must be one of hub"),
            "critic approval": ({"decision": "approve"}, "only the operator approves"),
            "critic revise": ({"decision": "revise"}, "only the operator approves"),
            "critic partner answer": ({"decision": "feedback_only", "partner": {"show": False, "preview_sha256": "0" * 64}},
                                      "only the operator"),
            "critic review rating": ({"review_scope": "review-experience"}, "only the operator"),
            "anonymous critic": ({"judge": "critic:"}, "judge must be operator or critic"),
            "uppercase critic": ({"judge": "critic:Reader"}, "judge must be operator or critic"),
            "unprefixed judge": ({"judge": "reader"}, "judge must be operator or critic"),
            "scale": ({"scale": "huge"}, "scale must be relative"),
            "publish_as_is": ({"publish_as_is": "no"}, "publish_as_is must be a boolean"),
            "no comparisons": ({"comparisons": []}, "nonempty list"),
            "result": ({"comparisons": [comparison | {"result": "better"}]}, "result must be one of"),
            "negative critical": ({"comparisons": [comparison | {"critical": -1}]}, "critical must be a whole number"),
            "boolean critical": ({"comparisons": [comparison | {"critical": True}]}, "critical must be a whole number"),
            "cites text": ({"comparisons": [comparison | {"cites": "0:12"}]}, "cites must be a list"),
            "cite line": ({"comparisons": [comparison | {"cites": ["0:12\n0:13"]}]}, "comparisons.cites must be printable"),
            "missing cites": ({"comparisons": [{k: v for k, v in comparison.items() if k != "cites"}]}, "missing"),
            "extra field": ({"comparisons": [comparison | {"why": "x"}]}, "unknown"),
            "same reference twice": ({"comparisons": [comparison, comparison | {"result": "lose"}]}, "twice"),
        }
        for name, (changes, message) in refused.items():
            event = self.critique(**changes)
            event = {key: value for key, value in event.items() if value is not None}
            with self.subTest(name), self.assertRaisesRegex(records.RecordError, message):
                records.record_verdict(self.owner, event)
        self.assertFalse((self.owner / records.DIRECTORY / "work" / "v1" / "verdicts").exists())

    def test_his_later_words_on_a_rated_version_keep_his_score(self):
        self.register()
        records.record_verdict(self.owner, self.event(decision="rate_only", score=9, ref="hub-rating"))
        records.record_verdict(self.owner, self.event(decision="feedback_only", judge="operator", scale="relative",
                                                      publish_as_is=False, source="operator-chat", ref="chat-clarification",
                                                      at="2026-12-04T11:21:31-05:00", note="I would not publish it."))
        entry, = records.scan(self.root)["entries"]
        self.assertEqual([v.get("score") for v in entry["verdicts"]], [9, None])
        self.assertEqual(records.scores(entry)["operator"]["score"], 9)
        work, = records.anchors(self.owner)["works"]
        rated, = work["operator"]
        self.assertEqual((rated["score"], rated["scale"], rated["publish_as_is"]), (9, "relative", False))
        self.assertEqual(rated["verdicts"][-1]["note"], "I would not publish it.")

    def test_a_critic_source_used_for_two_versions_is_reported(self):
        self.register()
        self.register(version="v2")
        records.record_verdict(self.owner, self.critique())
        records.record_verdict(self.owner, self.critique(version="v2", ref="runs/critic/v1/scorecard.json"))
        result = records.scan(self.root)
        self.assertEqual({issue["code"] for issue in result["issues"]}, {"duplicate_verdict_source"})
        self.assertFalse(any(entry["verdicts_valid"] for entry in result["entries"]))

    def topic_with_runs(self):
        """A topic whose work was revised across run owners and registered after the fact, out of order."""
        topic = self.root / "topic"
        runs = {name: topic / "runs" / name for name in ("first", "callouts", "graphics", "revised", "next")}
        for owner in runs.values():
            owner.mkdir(parents=True)
        recorded = {}
        for name, at in (("first", "2026-11-30T07:00:00Z"), ("graphics", "2026-11-30T15:14:00Z"),
                         ("revised", "2026-11-30T15:16:00Z"), ("callouts", "2026-11-30T16:07:00Z"),
                         ("next", "2026-12-05T09:00:00Z")):
            (runs[name] / "cut.png").write_bytes(PNG + name.encode())
            day = "2026-12-05" if name == "next" else "2026-11-27"
            recorded[name] = records.register(runs[name], self.manifest | {"version": name, "path": "cut.png", "at": day,
                                                                           "recorded_at": at, "title": f"Work · {name}"})

        def verdict(name, **changes):
            path = runs[name] / records.DIRECTORY / "work" / name / "manifest.json"
            event = {"deliverable_id": "work", "version": name, "sha256": recorded[name]["sha256"],
                     "manifest_sha256": hashlib.sha256(path.read_bytes()).hexdigest(), "decision": "rate_only",
                     "source": "hub", "ref": f"{name}-answer"} | changes
            return records.record_verdict(runs[name], event)
        return topic, runs, verdict

    def test_anchors_order_back_registered_versions_and_keep_only_what_beat_the_last_kept(self):
        topic, runs, verdict = self.topic_with_runs()
        verdict("first", score=7, at="2026-11-27T20:49:00Z", note="Much better. A 7.")
        verdict("callouts", decision="feedback_only", at="2026-11-27T23:33:00Z", note="Still a 7. Maybe a 6.")
        verdict("graphics", score=8.5, at="2026-11-28T03:43:00Z", note="An 8.5. The ending says pick one.")
        verdict("revised", score=9, at="2026-11-30T15:33:00Z")
        anchors = records.anchors(topic)
        work, = anchors["works"]
        self.assertEqual([row["version"] for row in work["operator"]], ["first", "callouts", "graphics", "revised"])
        self.assertEqual(work["best_kept"], {
            "version": "revised", "at": "2026-11-27", "decided_by": "operator", "beat": "graphics",
            "path": "runs/revised/cut.png",
            "sha256": hashlib.sha256((runs["revised"] / "cut.png").read_bytes()).hexdigest(),
            "status": work["operator"][-1]["status"],
        })
        # The newest version is the candidate; nobody has scored it.
        self.assertEqual((work["candidate"]["version"], work["candidate"]["kept"], work["candidate"]["path"]),
                         ("next", None, "runs/next/cut.png"))
        self.assertEqual([p["version"] for p in work["open_problems"]], ["first", "callouts", "graphics"])

        # A critic scores the candidate; it decides nothing until it also scores the version to beat.
        critic = {"judge": "critic:film-v1", "source": "critic-file", "at": "2026-12-05T10:00:00Z"}
        verdict("next", score=9.5, ref="critic/next.json", **critic)
        self.assertIsNone(records.anchors(topic, "work")["works"][0]["candidate"]["kept"])
        verdict("revised", score=8, ref="critic/revised.json", **critic)
        work, = records.anchors(topic, "work")["works"]
        self.assertEqual(work["best_kept"], {
            "version": "next", "at": "2026-12-05", "decided_by": "critics", "beat": "revised",
            "path": "runs/next/cut.png",
            "sha256": hashlib.sha256((runs["next"] / "cut.png").read_bytes()).hexdigest(),
            "status": work["candidate"]["status"],
        })
        self.assertTrue(work["candidate"]["kept"])
        # His scores outrank the critic's: when he scores both, his order decides.
        verdict("next", score=8.5, ref="next-answer", at="2026-12-06T10:00:00Z")
        work, = records.anchors(topic, "work")["works"]
        self.assertEqual((work["best_kept"]["version"], work["candidate"]["kept"]), ("revised", False))

    def test_anchors_close_a_problem_when_the_owner_applies_or_declines_it(self):
        topic, runs, verdict = self.topic_with_runs()
        verdict("first", decision="revise", at="2026-11-27T20:49:00Z")
        verdict("graphics", score=8.5, at="2026-11-28T03:43:00Z", note="The ending says pick one.")
        verdict("revised", decision="approve", at="2026-11-30T15:33:00Z", note="Good.")

        def dispose(name, action, **changes):
            records.record_disposition(runs[name], {"deliverable_id": "work", "version": name, "verdict_ref": f"{name}-answer",
                                                    "action": action, "owner": "video", "note": "Handled.",
                                                    "at": "2026-12-01T10:00:00Z"} | changes)
        dispose("first", "revising", due="2026-12-03")
        work, = records.anchors(topic)["works"]
        self.assertEqual(work["open_problems"], [{"version": "first", "ref": "first-answer", "state": "revising", "due": "2026-12-03"},
                                                 {"version": "graphics", "ref": "graphics-answer", "state": "open"}])
        dispose("first", "applied", at="2026-12-02T10:00:00Z")
        dispose("graphics", "declined")
        work, = records.anchors(topic)["works"]
        self.assertEqual(work["open_problems"], [])
        self.assertNotIn("problem", work["operator"][-1]["verdicts"][0])  # an approval is not a problem
        with self.assertRaisesRegex(records.RecordError, "no recorded version of 'other'"):
            records.anchors(topic, "other")

    def test_keep_respects_corrected_scales_and_preserves_within_study_preference(self):
        topic, _, verdict = self.topic_with_runs()
        verdict("first", score=8.5, scale="absolute", at="2026-11-27T20:49:00Z")
        verdict("next", score=9, scale="absolute", at="2026-12-05T10:00:00Z")
        work = lambda: records.anchors(topic, "work")["works"][0]
        self.assertTrue(work()["candidate"]["kept"])
        verdict("first", decision="feedback_only", scale="relative", ref="correction", at="2026-12-06T10:00:00Z")
        corrected = work()
        self.assertIsNone(corrected["candidate"]["kept"])
        self.assertEqual(corrected["best_kept"]["version"], "first")
        self.assertEqual([v["scale"] for v in corrected["operator"][0]["verdicts"]], ["absolute", "relative"])
        verdict("next", decision="feedback_only", scale="relative", ref="same-study", at="2026-12-06T11:00:00Z")
        self.assertTrue(work()["candidate"]["kept"])
        self.assertEqual(work()["best_kept"]["decided_by"], "operator")

    def test_only_comparable_whole_work_scores_vote_and_receive_credit(self):
        topic, _, verdict = self.topic_with_runs()
        verdict("first", score=8.5, scale="relative", at="2026-11-27T20:49:00Z")
        verdict("next", score=7, scale="absolute", at="2026-12-05T10:00:00Z")
        self.assertIsNone(records.anchors(topic, "work")["works"][0]["candidate"]["kept"])
        for judge, aspect, scales, values in (
                ("pair", "overall", ("absolute", "absolute"), (5, 7)),
                ("mixed", "overall", ("relative", "absolute"), (8, 6)),
                ("partial", "mechanics", ("absolute", "absolute"), (10, 1))):
            for version, scale, score in zip(("first", "next"), scales, values):
                verdict(version, judge=f"critic:{judge}", aspect=aspect, scale=scale, score=score,
                        source="critic-file", ref=f"{judge}/{version}", at="2026-12-05T11:00:00Z")
        work, = records.anchors(topic, "work")["works"]
        self.assertTrue(work["candidate"]["kept"])
        self.assertEqual(work["best_kept"]["decided_by"], "critics")
        self.assertEqual(work["best_kept"]["beat"], "first")

    def test_applied_disposition_links_to_a_verified_replacement_in_another_run(self):
        topic, runs, verdict = self.topic_with_runs()
        verdict("first", decision="revise", at="2026-11-27T20:49:00Z")
        disposition = {"deliverable_id": "work", "version": "first", "verdict_ref": "first-answer",
                       "action": "applied", "owner": "video", "note": "Revised the ending.",
                       "at": "2026-12-05T10:00:00Z", "applied_version": "next"}
        with self.assertRaisesRegex(records.RecordError, "one verified artifact"):
            records.record_disposition(runs["first"], disposition | {"applied_version": "missing"})
        with self.assertRaisesRegex(records.RecordError, "cannot predate"):
            records.record_disposition(runs["first"], disposition | {"at": "2026-12-05T08:00:00Z"})
        self.assertEqual(records.record_disposition(runs["first"], disposition),
                         records.record_disposition(runs["first"], disposition))
        work, = records.anchors(topic)["works"]
        result = work["operator"][0]["verdicts"][0]
        self.assertEqual(result["problem"], {"state": "applied", "applied_version": "next"})
        self.assertEqual(result["applied_artifact"]["path"], "runs/next/cut.png")

    def test_anchors_cli_prints_text_and_json(self):
        topic, runs, verdict = self.topic_with_runs()
        verdict("graphics", score=8.5, at="2026-11-28T03:43:00Z", note="An 8.5.\nThe ending says pick one.",
                scale="relative", publish_as_is=False)
        tool = Path(records.__file__)
        text = subprocess.run([sys.executable, "-I", str(tool), "anchors", "--topic", str(topic)],
                              check=True, capture_output=True, text=True).stdout
        self.assertIn("operator on graphics (2026-11-27): 8.5/10, relative scale, not publishable as is", text)
        self.assertIn("      The ending says pick one.", text)
        self.assertIn("best kept: graphics (2026-11-27; decided by operator, the first scored version)", text)
        self.assertIn("candidate: next (2026-12-05) runs/next/cut.png · undecided · unscored", text)
        data = json.loads(subprocess.run([sys.executable, "-I", str(tool), "anchors", "--topic", str(topic), "--work", "work",
                                          "--json"], check=True, capture_output=True, text=True).stdout)
        rated = data["works"][0]["operator"][0]
        self.assertEqual(rated["score"], 8.5)
        self.assertEqual(rated["path"], "runs/graphics/cut.png")
        self.assertEqual(rated["sha256"], hashlib.sha256((runs["graphics"] / "cut.png").read_bytes()).hexdigest())
        self.assertIn(f"artifact: {rated['path']} · {rated['status']} · SHA-256 {rated['sha256']}", text)

    def test_scenario_storage_entry_is_an_owner_without_copying_bytes(self):
        runtime = self.root / "runtime"
        for root in records.owner_roots(runtime):
            root.mkdir(parents=True, exist_ok=True)
        scenario = runtime / "data" / "vrooli" / "book-studio"
        entry = scenario / "editions"
        nested = entry / "edition-1"
        nested.mkdir(parents=True)
        source = nested / "interior.pdf"
        source.write_bytes(b"%PDF-1.7 book proof")
        manifest = self.manifest | {"kind": "report", "path": "edition-1/interior.pdf"}
        del manifest["made_with"]
        records.register(entry, manifest, runtime_home=runtime)
        result = records.scan_portfolio(runtime)
        self.assertFalse(result["issues"])
        self.assertEqual((result["entries"][0]["owner"], result["entries"][0]["path"]),
                         (str(entry), str(source)))
        self.assertTrue(records.is_portfolio_owner(entry, runtime))
        self.assertTrue(records.is_portfolio_owner(scenario, runtime))
        with self.assertRaisesRegex(records.RecordError, "outside the portfolio discovery layout"):
            records.register(nested, manifest | {"deliverable_id": "nested"}, runtime_home=runtime)

    def test_empty_version_directory_is_an_audit_issue(self):
        directory = self.owner / records.DIRECTORY / "work" / "v1"
        directory.mkdir(parents=True)
        result = records.scan(self.root)
        self.assertFalse(result["entries"])
        self.assertTrue(any(issue["path"].endswith("manifest.json") for issue in result["issues"]))


if __name__ == "__main__":
    unittest.main()
