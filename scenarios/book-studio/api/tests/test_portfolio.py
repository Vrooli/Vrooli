"""Concepts and books: server-side grouping, cover choice, review state, completion and book records."""
from __future__ import annotations

import contextlib
import io
import json
from pathlib import Path
import tempfile
import unittest

from book_studio.editions import EDITABLE, FileEditionRepository, digest
from book_studio.portfolio import Portfolio, PortfolioError, concept_base_title, main, newest_first
from book_studio.quality import QualityLedger
from book_studio.releases import readiness


def _id(seed: int) -> str:
    return f"{seed:064x}"


class PortfolioFixture:
    """A temp data root laid out like the scenario's: editions, quality, portfolio, proofs."""

    def __init__(self, root: Path):
        self.root = root
        self.store = root / "editions"
        self.quality = root / "quality"
        self.proofs = root / "proofs"
        self.store.mkdir(parents=True)
        self.proof_rows: list[dict] = []
        self.latest: list[dict] = []

    def portfolio(self) -> Portfolio:
        portfolio = Portfolio(self.root / "portfolio", self.store, self.quality, self.proofs)
        portfolio.config["production_briefs"] = {"test-book": "Complete field guide"}
        return portfolio

    def snapshot(self, edition_id: str, title: str, version: str | None, *, template: str | None = None,
                 audit: bool | None = None, requested: bool = False, latest: bool = False,
                 book_type: str | None = None) -> None:
        path = self.quality / "snapshots" / f"{edition_id}.json"
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(json.dumps({
            "schema_version": "book-studio.production-snapshot.v1",
            "snapshot_id": edition_id,
            "edition_id": edition_id,
            "book": {"key": "fixture", "title": title, "version": version, "template_id": template,
                     "book_type": book_type or template, "subtitle": None, "page_count": 24},
            "guidance": {"posture": "open"},
            "evidence": {"audit": {"passed": audit}, "deliverable": {"review_requested": requested, "at": "2026-12-10"}},
            "recipe": {},
        }), encoding="utf-8")
        if latest:
            self.latest.append({"key": edition_id[:8], "latest_edition_id": edition_id})
            (self.store / "catalog.json").write_text(json.dumps({"books": self.latest}), encoding="utf-8")

    def proof(self, edition_id: str, covers: list[tuple[str, str]], *, template: str | None = None,
              version: str | None = None) -> None:
        record = {
            "proof_id": edition_id, "edition_id": edition_id, "version": version, "template_id": template,
            "updated_at": "2026-12-16T19:54:08Z", "page_count": 24,
            "covers": [{"slug": slug, "style_id": style, "style_name": style.title(),
                        "front_asset": f"covers/{slug}-front.png",
                        "palette": {"paper": "#ffffff", "ink": "#121820", "accent": "#84b2bd"}}
                       for slug, style in covers],
        }
        (self.proofs / edition_id).mkdir(parents=True, exist_ok=True)
        (self.proofs / edition_id / "proof.json").write_text(json.dumps(record), encoding="utf-8")
        self.proof_rows.append({"proof_id": edition_id, "edition_id": edition_id, "version": version,
                                "template_id": template, "cover_count": len(covers),
                                "whole_book_asset": None, "updated_at": record["updated_at"]})
        (self.proofs / "index.json").write_text(json.dumps({"proofs": self.proof_rows}), encoding="utf-8")

    def finding(self, finding_id: str, edition_id: str, *, status: str = "open", severity: str = "medium",
                facet: str = "cover", rating: int | None = None, decision: str | None = None,
                updated_at: str = "2026-12-16T00:00:00Z", facets: list[str] | None = None,
                ratings: dict[str, int] | None = None, actor: str = "agent") -> None:
        """Write a finding as stored on disk: the legacy single facet/rating form unless facets/ratings are given."""
        path = self.quality / "findings" / f"{finding_id}.json"
        path.parent.mkdir(parents=True, exist_ok=True)
        record = {
            "id": finding_id, "edition_id": edition_id, "status": status, "severity": severity,
            "facet": facet, "rating": rating, "decision": decision, "created_at": updated_at,
            "updated_at": updated_at, "actor": actor,
        }
        if facets is not None:
            record.update(facets=facets, facet=facets[0])
        if ratings is not None:
            record.update(ratings=ratings, rating=ratings.get("overall"))
        path.write_text(json.dumps(record), encoding="utf-8")

    def flag(self, flag_id: str, edition_id: str, *, status: str = "open",
             finding_facets: list[str] | None = None) -> None:
        """Write a flag; without finding_facets it has the legacy single finding_facet form."""
        path = self.quality / "flags" / f"{flag_id}.json"
        path.parent.mkdir(parents=True, exist_ok=True)
        record = {
            "id": flag_id, "edition_id": edition_id, "status": status, "finding_facet": "illustration",
            "source_edition_title": "Another Book", "created_at": "2026-12-16T00:00:00Z",
        }
        if finding_facets is not None:
            record.update(finding_facets=finding_facets, finding_facet=finding_facets[0])
        path.write_text(json.dumps(record), encoding="utf-8")

    def retained_edition(self, title: str, version: str) -> str:
        package = self.root / f"package-{version}"
        package.mkdir()
        files = {"interior.pdf": b"pdf " + version.encode(), "interior.epub": b"epub " + version.encode(),
                 "source.json": b'{"title":"Test Book"}', "page-map.json": b'{"pages":[{"index":1,"blocks":[]}]}'}
        for name, data in files.items():
            (package / name).write_bytes(data)
        manifest = package / "manifest.json"
        manifest.write_text(json.dumps({"schema": EDITABLE, "book": title, "version": version,
                                        "files": {name: digest(package / name) for name in files}}), encoding="utf-8")
        edition_id = FileEditionRepository(self.store).import_package(manifest, digest(manifest)).identity
        QualityLedger(self.quality, self.store).capture_snapshot(edition_id)
        return edition_id


class FixtureCase(unittest.TestCase):
    def setUp(self) -> None:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.fx = PortfolioFixture(Path(directory.name))

    def concepts(self) -> dict[str, dict]:
        return {item["key"]: item for item in self.fx.portfolio().list_concepts()["concepts"]}


class GroupingTests(FixtureCase):
    def test_requested_pdf_features_the_latest_review_copy_without_claiming_an_audit(self):
        self.fx.snapshot(_id(1), "Test Book", "1.0", template="interactive-lesson", audit=True)
        portfolio = self.fx.portfolio()
        for number in (2, 3):
            self.fx.snapshot(_id(number), "Test Book", None)
            path = self.fx.quality / "snapshots" / f"{_id(number)}.json"
            snapshot = json.loads(path.read_text())
            snapshot["book"]["schema"] = "book-studio.fixed-layout-pdf-review-handoff.v1"
            path.write_text(json.dumps(snapshot))
            portfolio.config["fixed_pdf_reviews"][_id(number)] = {
                "cover_group": "pair", "cover_slug": f"variant-{number}",
                "version": f"0.{number}", "book_type": "exercise-workbook", "review_requested": True}
        concept = portfolio.show_concept("test-book")
        self.assertEqual(concept["featured_edition_id"], _id(3))
        self.assertEqual(concept["review"]["state"], "awaiting")
        self.assertIsNone(concept["audit_passed"])
        self.assertEqual(sum(v["pdf_only"] for v in concept["versions"]), 2)
        portfolio.prefer_cover("test-book", {"edition_id": _id(2), "cover_slug": "variant-2"}, actor="test")
        saved = portfolio.show_concept("test-book")
        self.assertEqual(saved["preview_edition_id"], _id(2))
        self.assertEqual(saved["featured_edition_id"], _id(3))
        self.assertEqual(saved["preferred_cover"]["edition_id"], _id(2))

    def test_base_title_strips_only_copy_suffixes(self) -> None:
        self.assertEqual(concept_base_title("A Place Out of the Rain · Page 7 candidate"), "A Place Out of the Rain")
        self.assertEqual(concept_base_title("A Place Out of the Rain — current print proof · publisher packet"),
                         "A Place Out of the Rain")
        self.assertEqual(concept_base_title("A Place Out of the Rain — publisher packet with exact print wrap"),
                         "A Place Out of the Rain")
        self.assertEqual(concept_base_title("A Place Out of the Rain — Board Book"), "A Place Out of the Rain — Board Book")
        self.assertEqual(concept_base_title("Tap, Tap · seller candidate"), "Tap, Tap")

    def test_versions_compare_numerically(self) -> None:
        rows = [{"edition_id": _id(1), "version": "0.9.0"}, {"edition_id": _id(2), "version": "0.10.0"},
                {"edition_id": _id(3), "version": "0.9.0-open-proof"}, {"edition_id": _id(4), "version": None}]
        self.assertEqual([row["version"] for row in newest_first(rows)], ["0.10.0", "0.9.0-open-proof", "0.9.0", None])

    def test_copies_join_their_concept_and_board_book_stays_separate(self) -> None:
        fx = self.fx
        fx.snapshot(_id(1), "A Place Out of the Rain", "0.3.0-generated-proof", template="picture-book", audit=True)
        fx.snapshot(_id(2), "A Place Out of the Rain", "0.9.0-open-proof", template="picture-book", audit=True)
        fx.snapshot(_id(3), "A Place Out of the Rain — current print proof", None)
        fx.snapshot(_id(4), "A Place Out of the Rain · Page 7 candidate", None)
        fx.snapshot(_id(5), "A Place Out of the Rain — Board Book", "0.3.1-open-proof", template="board-book", audit=True)
        fx.snapshot(_id(6), "A Place Out of the Rain", "0.2.0-interactive", template="interactive-lesson", audit=True)
        fx.proof(_id(1), [("a", "s1")], template="picture-book")
        fx.proof(_id(2), [("b", "s2")], template="picture-book")
        fx.proof(_id(6), [("c", "s3")], template="interactive-lesson")
        concepts = self.concepts()
        self.assertEqual(sorted(concepts), ["a-place-out-of-the-rain", "a-place-out-of-the-rain-board-book"])
        rain = concepts["a-place-out-of-the-rain"]
        self.assertEqual(rain["title"], "A Place Out of the Rain")
        self.assertEqual(rain["featured_edition_id"], _id(2))
        self.assertEqual(rain["version_count"], 5)
        self.assertEqual(sorted(rain["edition_ids"]), sorted([_id(1), _id(2), _id(3), _id(4), _id(6)]))
        detail = fx.portfolio().show_concept("a-place-out-of-the-rain")
        kinds = {row["edition_id"]: row["kind"] for row in detail["versions"]}
        self.assertEqual(kinds, {_id(2): "primary", _id(1): "primary", _id(6): "other",
                                 _id(3): "other", _id(4): "other"})
        self.assertEqual(concepts["a-place-out-of-the-rain-board-book"]["version_count"], 1)

    def test_featured_choice_falls_back_from_proof_to_audited_to_latest(self) -> None:
        fx = self.fx
        # Proof beats a newer audited edition.
        fx.snapshot(_id(1), "Proofed", "0.1.0", template="novel", audit=True)
        fx.snapshot(_id(2), "Proofed", "0.2.0", template="novel", audit=True)
        fx.proof(_id(1), [("x", "sx")], template="novel")
        # Audited template edition beats a newer publisher copy.
        fx.snapshot(_id(3), "Audited", "0.9.0", template="journal", audit=True)
        fx.snapshot(_id(4), "Audited", "0.9.1-publisher-packet", template="journal", audit=True)
        # Legacy: the edition marked latest beats a newer one.
        fx.snapshot(_id(5), "Legacy", "0.7.8", latest=True)
        fx.snapshot(_id(6), "Legacy", "0.7.9-publisher-packet")
        concepts = self.concepts()
        self.assertEqual(concepts["proofed"]["featured_edition_id"], _id(1))
        self.assertEqual(concepts["audited"]["featured_edition_id"], _id(3))
        self.assertEqual(concepts["legacy"]["featured_edition_id"], _id(5))
        self.assertEqual(concepts["legacy"]["review"]["state"], "none")
        self.assertIsNone(concepts["legacy"]["thumbnail"])
        self.assertEqual(list(concepts)[:2], ["proofed", "audited"])  # proofed concepts sort first
        book_types = next(row for row in fx.portfolio().config_payload()["groupings"] if row["id"] == "book_type")
        self.assertEqual(book_types["order"], ["journal", "novel"])
        self.assertEqual(book_types["labels"], {"journal": "Journal", "novel": "Novel"})


class CoverTests(FixtureCase):
    def test_default_is_second_cover_and_preferred_survives_newer_version_by_style(self) -> None:
        fx = self.fx
        fx.snapshot(_id(1), "Puddle", "0.1.0", template="early-reader", audit=True)
        fx.proof(_id(1), [("v1-bright", "bright"), ("v2-quiet", "quiet"), ("v3-bold", "bold")], template="early-reader")
        concept = self.concepts()["puddle"]
        self.assertEqual(concept["thumbnail"]["cover_slug"], "v2-quiet")
        self.assertEqual(concept["thumbnail"]["source"], "default")
        detail = fx.portfolio().prefer_cover("puddle", {"edition_id": _id(1), "cover_slug": "v3-bold"}, actor="test")
        self.assertEqual(detail["thumbnail"]["style_id"], "bold")
        self.assertEqual(detail["thumbnail"]["source"], "preferred")
        self.assertEqual(detail["preferred_cover"]["style_id"], "bold")
        # A newer version renames and reorders its covers; the preferred style still wins.
        fx.snapshot(_id(2), "Puddle", "0.2.0", template="early-reader", audit=True)
        fx.proof(_id(2), [("w1-bold", "bold"), ("w2-bright", "bright")], template="early-reader")
        concept = self.concepts()["puddle"]
        self.assertEqual(concept["featured_edition_id"], _id(2))
        self.assertEqual((concept["thumbnail"]["cover_slug"], concept["thumbnail"]["source"]), ("w1-bold", "preferred"))
        # A newer version without that style falls back to its own default (second cover).
        fx.snapshot(_id(3), "Puddle", "0.3.0", template="early-reader", audit=True)
        fx.proof(_id(3), [("z1-calm", "calm"), ("z2-warm", "warm")], template="early-reader")
        self.assertEqual(self.concepts()["puddle"]["thumbnail"]["cover_slug"], "z2-warm")
        cleared = fx.portfolio().prefer_cover("puddle", {"edition_id": _id(3), "cover_slug": None}, actor="test")
        self.assertIsNone(cleared["preferred_cover"])

    def test_single_cover_is_default_and_unknown_slug_is_rejected(self) -> None:
        fx = self.fx
        fx.snapshot(_id(1), "Solo", "0.1.0", template="novel", audit=True)
        fx.snapshot(_id(2), "Other", "0.1.0", template="novel", audit=True)
        fx.proof(_id(1), [("only", "only")], template="novel")
        self.assertEqual(self.concepts()["solo"]["thumbnail"]["cover_slug"], "only")
        with self.assertRaises(PortfolioError) as caught:
            fx.portfolio().prefer_cover("solo", {"edition_id": _id(1), "cover_slug": "missing"}, actor="test")
        self.assertEqual(caught.exception.status, "rejected")
        with self.assertRaises(PortfolioError) as caught:
            fx.portfolio().prefer_cover("solo", {"edition_id": _id(2), "cover_slug": "only"}, actor="test")
        self.assertEqual(caught.exception.status, "rejected")


class ReviewStateTests(FixtureCase):
    def test_review_state_precedence(self) -> None:
        fx = self.fx
        fx.snapshot(_id(1), "Book", "0.1.0", template="novel", audit=True, requested=True)
        fx.proof(_id(1), [("a", "a")], template="novel")
        fx.finding("f" * 32, _id(1), severity="high", facet="cover")
        fx.flag("e" * 32, _id(1))
        review = self.concepts()["book"]["review"]
        self.assertEqual(review["state"], "awaiting")  # awaiting wins over attention
        self.assertEqual((review["open_findings"], review["open_flags"], review["blockers"]), (1, 1, 1))
        self.assertEqual(review["priority"], 100 + 50 + 20)
        self.assertIn("Flagged by feedback on Another Book · Illustrations", review["reasons"])
        # An operator rating on the featured edition ends the wait; open items keep it in attention.
        # A legacy single rating reads back as the overall rating, not as its facet's rating.
        fx.finding("d" * 32, _id(1), status="accepted", facet="illustration", rating=7)
        review = self.concepts()["book"]["review"]
        self.assertEqual((review["state"], review["rating"]), ("attention", 7))
        facets = {row["id"]: row for row in review["facets"]}
        self.assertEqual((facets["illustration"]["rating"], facets["illustration"]["flagged"]), (None, 1))
        self.assertEqual(facets["cover"]["open"], 1)
        fx.finding("f" * 32, _id(1), status="fixed", severity="high")
        fx.flag("e" * 32, _id(1), status="dismissed")
        self.assertEqual(self.concepts()["book"]["review"]["state"], "reviewed")

    def test_multi_facet_messages_count_under_every_facet_and_rate_per_aspect(self) -> None:
        fx = self.fx
        fx.snapshot(_id(1), "Book", "0.1.0", template="novel", audit=True)
        fx.proof(_id(1), [("a", "a")], template="novel")
        fx.finding("a" * 32, _id(1), facets=["cover", "typography"], ratings={"overall": 5, "cover": 4},
                   updated_at="2026-12-16T00:00:00Z")
        fx.finding("b" * 32, _id(1), status="accepted", facets=["cover"], ratings={"cover": 8, "typography": 6},
                   updated_at="2026-12-16T01:00:00Z")
        fx.flag("c" * 32, _id(1), finding_facets=["illustration", "interior"])
        review = self.concepts()["book"]["review"]
        facets = {row["id"]: row for row in review["facets"]}
        self.assertEqual((facets["cover"]["open"], facets["typography"]["open"], facets["prose"]["open"]), (1, 1, 0))
        self.assertEqual((facets["illustration"]["flagged"], facets["interior"]["flagged"], facets["cover"]["flagged"]),
                         (1, 1, 0))
        # Newest ratings[facet] per facet; the concept rating is the newest ratings.overall.
        self.assertEqual((facets["cover"]["rating"], facets["typography"]["rating"]), (8, 6))
        self.assertEqual(review["rating"], 5)
        self.assertIn("Flagged by feedback on Another Book · Illustrations + Interior layout", review["reasons"])

    def test_a_facet_rated_well_is_filed_under_but_is_not_open_work(self) -> None:
        fx = self.fx
        fx.snapshot(_id(1), "Book", "0.1.0", template="novel", audit=True)
        fx.proof(_id(1), [("a", "a")], template="novel")
        fx.finding("a" * 32, _id(1), facets=["cover", "illustration"], ratings={"cover": 4, "illustration": 9},
                   updated_at="2026-12-16T00:00:00Z")
        facets = {row["id"]: row for row in self.concepts()["book"]["review"]["facets"]}
        self.assertEqual((facets["cover"]["open"], facets["illustration"]["open"]), (1, 0))
        self.assertEqual(facets["illustration"]["rating"], 9)

    def test_the_operators_rating_outranks_a_later_ai_rating_and_versions_say_who_rated(self) -> None:
        fx = self.fx
        fx.snapshot(_id(1), "Book", "0.1.0", template="novel", audit=True)
        fx.snapshot(_id(2), "Book", "0.2.0", template="novel", audit=True)
        fx.proof(_id(2), [("a", "a")], template="novel")
        fx.finding("a" * 32, _id(1), facets=["cover"], ratings={"overall": 3, "cover": 4}, actor="local",
                   updated_at="2026-12-15T00:00:00Z")
        fx.finding("b" * 32, _id(1), facets=["cover"], ratings={"overall": 8, "illustration": 7}, actor="critic",
                   updated_at="2026-12-16T00:00:00Z")
        fx.finding("c" * 32, _id(2), facets=["cover"], ratings={"overall": 6}, actor="critic",
                   updated_at="2026-12-16T00:00:00Z")
        versions = {row["edition_id"]: row for row in fx.portfolio().show_concept("book")["versions"]}
        self.assertEqual(versions[_id(1)]["rating"], 3)
        self.assertEqual(versions[_id(1)]["ratings"], {
            "overall": {"value": 3, "assessor": "operator"},
            "cover": {"value": 4, "assessor": "operator"},
            "illustration": {"value": 7, "assessor": "ai"},
        })
        self.assertEqual(versions[_id(2)]["ratings"], {"overall": {"value": 6, "assessor": "ai"}})

    def test_any_operator_message_ends_the_wait(self) -> None:
        fx = self.fx
        fx.snapshot(_id(1), "Book", "0.1.0", template="novel", audit=True, requested=True)
        fx.proof(_id(1), [("a", "a")], template="novel")
        fx.finding("a" * 32, _id(1), status="accepted", actor="agent")
        self.assertEqual(self.concepts()["book"]["review"]["state"], "awaiting")
        fx.finding("b" * 32, _id(1), status="accepted", actor="local")
        self.assertEqual(self.concepts()["book"]["review"]["state"], "reviewed")

    def test_a_verdict_or_rating_from_anyone_ends_the_wait(self) -> None:
        fx = self.fx
        fx.snapshot(_id(1), "Book", "0.1.0", template="novel", audit=True, requested=True)
        fx.proof(_id(1), [("a", "a")], template="novel")
        fx.finding("a" * 32, _id(1), status="accepted", actor="agent", facets=["cover"], ratings={"cover": 6})
        self.assertEqual(self.concepts()["book"]["review"]["state"], "reviewed")

    def test_failed_audit_is_attention(self) -> None:
        self.fx.snapshot(_id(1), "Broken", "0.1.0", template="novel", audit=False)
        self.fx.snapshot(_id(2), "Broken", "0.0.9", template="novel", audit=True)
        self.fx.proof(_id(1), [("a", "a")], template="novel")
        concept = self.concepts()["broken"]
        self.assertEqual((concept["review"]["state"], concept["audit_passed"]), ("attention", False))
        self.assertIn("Audit failed", concept["review"]["reasons"])
        counts = self.fx.portfolio().list_concepts()["counts"]
        self.assertEqual(counts, {"concepts": 0, "showcases": 1, "awaiting": 0, "attention": 1, "books": 0})


class BookTests(FixtureCase):
    def setUp(self) -> None:
        super().setUp()
        self.first = self.fx.retained_edition("Test Book", "0.1.0")
        self.second = self.fx.retained_edition("Test Book", "0.2.0")

    def test_library_preserves_editions_and_requires_brief_for_completion(self):
        portfolio = self.fx.portfolio()
        portfolio.config["production_briefs"].clear()
        example = portfolio.show_concept("test-book")
        self.assertEqual(example["stage"], "showcase")
        self.assertEqual(set(example["edition_ids"]), {self.first, self.second})
        with self.assertRaisesRegex(PortfolioError, "production brief"):
            portfolio.complete("test-book", {"edition_id": self.first}, actor="test")
        portfolio.config["production_briefs"]["test-book"] = "A full guide"
        self.assertEqual(portfolio.show_concept("test-book")["stage"], "concept")

    def ready(self, edition_id: str) -> bool:
        rows = [row for book in readiness(self.fx.store)["books"] for row in book["editions"]]
        return next(row for row in rows if row["edition_id"] == edition_id)["production_ready"]

    def test_complete_and_reopen_round_trip_readiness(self) -> None:
        portfolio = self.fx.portfolio()
        self.assertFalse(self.ready(self.first))
        with self.assertRaises(PortfolioError) as caught:
            portfolio.complete("test-book", {"edition_id": _id(9)}, actor="test")
        self.assertEqual(caught.exception.status, "rejected")
        detail = portfolio.complete("test-book", {"edition_id": self.first, "note": "Ship it"}, actor="test")
        self.assertEqual(detail["stage"], "book")
        self.assertEqual(detail["book"]["lifecycle"], "ready")
        self.assertTrue(detail["book"]["release"]["production_ready"])
        self.assertTrue(self.ready(self.first))
        self.assertFalse(self.ready(self.second))
        verdict = next(row for book in readiness(self.fx.store)["books"] for row in book["editions"]
                       if row["edition_id"] == self.first)["operator_verdict"]
        self.assertEqual((verdict["decision"], verdict["publish_as_is"]), ("approve", True))
        # Completing at another edition moves the approval.
        portfolio.complete("test-book", {"edition_id": self.second}, actor="test")
        self.assertEqual((self.ready(self.first), self.ready(self.second)), (False, True))
        books = portfolio.list_books()
        self.assertEqual(books["counts"]["books"], 1)
        self.assertEqual(books["books"][0]["edition_id"], self.second)
        reopened = portfolio.reopen("test-book", {"note": "More work"}, actor="test")
        self.assertEqual(reopened["stage"], "concept")
        self.assertEqual(reopened["book"]["lifecycle"], "withdrawn")
        self.assertFalse(self.ready(self.second))
        books = portfolio.list_books()
        self.assertEqual((books["counts"]["books"], books["counts"]["by_lifecycle"]["withdrawn"]), (0, 1))
        self.assertEqual([row["action"] for row in reopened["book"]["history"]],
                         ["completed", "approval_withdrawn", "completed", "reopened"])
        with self.assertRaises(PortfolioError):
            portfolio.reopen("test-book", None, actor="test")
        with self.assertRaises(PortfolioError) as caught:
            portfolio.update_book("test-book", {"lifecycle": "ready"}, actor="test")
        self.assertEqual(caught.exception.status, "rejected")

    def test_lifecycle_listing_and_vocabulary_rules(self) -> None:
        portfolio = self.fx.portfolio()
        portfolio.complete("test-book", {"edition_id": self.first}, actor="test")
        for patch in ({"lifecycle": "published"}, {"lifecycle": "selling"}, {"lifecycle": "withdrawn"}):
            with self.assertRaises(PortfolioError) as caught:
                portfolio.update_book("test-book", patch, actor="test")
            self.assertEqual(caught.exception.status, "rejected", patch)
        for url in ("ftp://example.test/book", "javascript:alert(1)", "https://", "not a url"):
            with self.assertRaises(PortfolioError) as caught:
                portfolio.add_listing("test-book", {"channel": "kdp", "url": url}, actor="test")
            self.assertEqual(caught.exception.status, "invalid", url)
        with self.assertRaises(PortfolioError) as caught:
            portfolio.add_listing("test-book", {"channel": "bookshop", "url": "https://example.test/b"}, actor="test")
        self.assertEqual(caught.exception.status, "rejected")
        with self.assertRaises(PortfolioError) as caught:
            portfolio.update_book("test-book", {"title": "x"}, actor="test")
        self.assertEqual(caught.exception.status, "invalid")
        detail = portfolio.add_listing("test-book", {"channel": "kdp", "url": "https://example.test/book",
                                                     "label": "Amazon paperback"}, actor="test")
        listing = detail["listings"][0]
        self.assertEqual(detail["primary_listing"]["url"], "https://example.test/book")
        detail = portfolio.update_book("test-book", {"lifecycle": "published", "category": "Children's"}, actor="test")
        self.assertEqual((detail["lifecycle"], detail["category"]), ("published", "Children's"))
        self.assertEqual(detail["completed_year"], int(detail["completed_at"][:4]))
        groupings = {row["id"]: row for row in portfolio.config_payload()["groupings"]}
        self.assertEqual(set(groupings), {"lifecycle", "book_type", "category", "year_completed"})
        for row in groupings.values():
            self.assertEqual(set(row), {"id", "label", "field", "order", "labels"})
            self.assertTrue(all(isinstance(value, str) and value in row["labels"] for value in row["order"]))
        self.assertEqual(groupings["lifecycle"]["order"], ["ready", "published", "archived"])
        self.assertEqual(groupings["lifecycle"]["labels"]["published"], "Published")
        self.assertEqual(groupings["category"]["order"], ["Children's"])
        self.assertEqual(groupings["year_completed"]["order"], [detail["completed_at"][:4]])
        self.assertEqual(groupings["year_completed"]["field"], "completed_year")
        with self.assertRaises(PortfolioError) as caught:
            portfolio.remove_listing("test-book", listing["id"], actor="test")
        self.assertEqual(caught.exception.status, "rejected")
        portfolio.update_book("test-book", {"lifecycle": "archived"}, actor="test")
        self.assertEqual(portfolio.remove_listing("test-book", listing["id"], actor="test")["listing_count"], 0)
        with self.assertRaises(PortfolioError) as caught:
            portfolio.add_source("test-book", {"kind": "api", "label": "KDP API"}, actor="test")
        self.assertEqual(caught.exception.status, "rejected")
        with self.assertRaises(PortfolioError) as caught:
            portfolio.add_source("test-book", {"kind": "telepathy", "label": "x"}, actor="test")
        self.assertEqual(caught.exception.status, "rejected")
        source = portfolio.add_source("test-book", {"kind": "manual", "channel": "kdp", "label": "KDP royalty report"},
                                      actor="test")["analytics_sources"][0]
        self.assertEqual((source["status"], source["last_import_at"]), ("manual", None))
        self.assertEqual(portfolio.remove_source("test-book", source["id"], actor="test")["analytics_sources"], [])
        with self.assertRaises(PortfolioError) as caught:
            portfolio.remove_source("test-book", "a" * 32, actor="test")
        self.assertEqual(caught.exception.status, "not_found")

    def test_events_feed_metrics_with_recorded_label(self) -> None:
        portfolio = self.fx.portfolio()
        portfolio.complete("test-book", {"edition_id": self.first}, actor="test")
        self.assertEqual(portfolio.show_book("test-book")["metrics"]["evidence"], "none")
        portfolio.record_event("test-book", {"kind": "sale", "amount": 9.99, "currency": "usd", "channel": "kdp",
                                             "at": "2026-12-17T10:00:00Z"}, actor="test")
        portfolio.record_event("test-book", {"kind": "sale", "quantity": 2, "amount": 19.98, "currency": "USD",
                                             "at": "2026-12-17T11:00:00Z"}, actor="test")
        portfolio.record_event("test-book", {"kind": "royalty", "amount": 4.5, "currency": "USD"}, actor="test")
        detail = portfolio.record_event("test-book", {"kind": "review", "note": "Five stars"}, actor="test")
        metrics = detail["metrics"]
        self.assertEqual((metrics["units"], metrics["reviews"], metrics["evidence"]), (3, 1, "recorded"))
        self.assertEqual(metrics["revenue"]["amount"], 29.97)
        self.assertEqual(metrics["revenue"]["currency"], "USD")
        self.assertEqual(metrics["royalties"]["amount"], 4.5)
        self.assertTrue(detail["release"]["packet_prepared"])
        self.assertEqual({row["evidence_label"] for row in detail["events"]}, {"recorded"})
        self.assertEqual({row["origin"] for row in detail["events"]}, {"operator"})
        self.assertTrue(all(len(row["id"]) == 32 for row in detail["events"]))
        with self.assertRaises(PortfolioError) as caught:
            portfolio.record_event("test-book", {"kind": "refund"}, actor="test")
        self.assertEqual(caught.exception.status, "rejected")
        with self.assertRaises(PortfolioError) as caught:
            portfolio.record_event("test-book", {"kind": "sale", "amount": 3}, actor="test")
        self.assertEqual(caught.exception.status, "invalid")

    def test_worker_exit_codes(self) -> None:
        args = ["--portfolio-dir", str(self.fx.root / "portfolio"), "--store-dir", str(self.fx.store),
                "--quality-dir", str(self.fx.quality), "--proofs-dir", str(self.fx.proofs)]
        with contextlib.redirect_stdout(io.StringIO()) as out, contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(main([*args, "concepts"]), 0)
            self.assertEqual(main([*args, "concept", "missing"]), 3)
            self.assertEqual(main([*args, "book", "test-book"]), 3)
        self.assertIn('"test-book"', out.getvalue())


if __name__ == "__main__":
    unittest.main()
