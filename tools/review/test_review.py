"""The shared review reader: one view over any owner's deliverable records."""
from __future__ import annotations

from pathlib import Path
import sys
import tempfile
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import review_reader  # noqa: E402

records, _ = review_reader._imports()

BODY = ("Hi Sam - your last note about the billing export stuck with me. I built a small tool that turns a messy "
        "invoice CSV into a one-page summary, and I ran it on the two sample files you shared. Would a ten-minute "
        "call this week be useful to see if it fits how you work?\n")


class SharedReviewTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.owner = Path(self.temp.name) / "owner"
        self.owner.mkdir()
        for identity, kind in (("copy-one", "copy"), ("doc-one", "documentation")):
            (self.owner / f"{identity}.md").write_text(BODY, encoding="utf-8")
            records.register(self.owner, {
                "deliverable_id": identity, "version": "v1", "at": "2026-12-18", "path": f"{identity}.md",
                "kind": kind, "title": identity, "summary": "A draft.",
                "provenance": {"source": "owner", "ref": "RETURN.md"}})

    def test_build_can_limit_to_the_kinds_a_studio_reviews(self):
        everything = review_reader.build(self.owner)
        self.assertEqual(everything["count"], 2)
        copies = review_reader.build(self.owner, kinds=["copy"])
        self.assertEqual([item["deliverable_id"] for item in copies["items"]], ["copy-one"])

    def test_show_returns_the_exact_artifact(self):
        item = review_reader.show(self.owner, "copy-one")
        self.assertIn("billing export", item["artifact"])
        self.assertTrue(item["artifact_path"].endswith("copy-one.md"))

    def test_verified_version_does_not_borrow_the_first_artifact(self):
        (self.owner / "v2.md").write_text("Revised copy", encoding="utf-8")
        records.register(self.owner, {
            "deliverable_id": "copy-one", "version": "v2", "at": "2026-12-19", "path": "v2.md",
            "kind": "copy", "title": "Revised", "summary": "Next draft.",
            "provenance": {"source": "owner", "ref": "RETURN.md"}})
        self.assertEqual(review_reader.show(self.owner, "copy-one", version="v2")["artifact"], "Revised copy")
        (self.owner / "copy-one.md").write_text("Unverified", encoding="utf-8")
        self.assertEqual(review_reader.show(self.owner, "copy-one")["artifact"], "Revised copy")
        with self.assertRaises(KeyError):
            review_reader.show(self.owner, "copy-one", version="v1")

    def test_owner_for_names_the_scenario_storage_entry(self):
        path = review_reader.owner_for("prose-studio", "outreach", Path("/home/u/.vrooli"))
        self.assertEqual(path, Path("/home/u/.vrooli/data/vrooli/prose-studio/outreach"))
        self.assertEqual(review_reader.owner_for("video-studio", runtime_home=Path("/home/u/.vrooli")),
                         Path("/home/u/.vrooli/data/vrooli/video-studio"))

    def test_aspects_come_from_the_shared_vocabulary(self):
        ids = [row["id"] for row in review_reader.aspects("copy")]
        self.assertEqual(ids[:2], ["overall", "prose"])

    def test_owners_come_from_the_one_registry(self):
        rows = {row["id"]: row for row in review_reader.owners()}
        self.assertIn("prose-studio", rows)
        self.assertEqual(rows["prose-studio"]["kind"], "scenario")
        self.assertTrue(rows["prose-studio"]["path"])

    def test_the_studio_registry_names_each_studios_owner_entry_and_kinds(self):
        studios = review_reader.STUDIOS
        self.assertEqual(studios["prose-studio"]["entry"], "outreach")
        self.assertEqual(studios["prose-studio"]["kinds"], ["copy"])
        self.assertEqual(studios["book-studio"]["entry"], "editions")
        self.assertIn("book", studios["book-studio"]["kinds"])
        self.assertIn("film", studios["video-studio"]["kinds"])
        self.assertIn("landing-page", studios["web-studio"]["kinds"])

    def test_a_related_work_flag_surfaces_through_the_reader(self):
        review_reader.propagate(self.owner, "copy-one", "mechanics", ["doc-one"], by="review")
        items = {item["deliverable_id"]: item for item in review_reader.build(self.owner)["items"]}
        self.assertTrue(any(row["finding"] == "related work flagged" for row in items["doc-one"]["open"]))
        self.assertEqual(len(review_reader.show(self.owner, "doc-one")["flags"]), 1)


if __name__ == "__main__":
    unittest.main()
