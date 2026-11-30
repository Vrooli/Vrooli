import contextlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import threading
import unittest
from unittest.mock import patch

import evaluate
import providers


@contextlib.contextmanager
def endpoint(respond):
    class Handler(BaseHTTPRequestHandler):
        def do_POST(self):
            size = int(self.headers.get("Content-Length", 0))
            self.respond(json.loads(self.rfile.read(size)))

        def do_GET(self):
            self.respond(None)

        def respond(self, body):
            status, headers, payload = respond(self.path, body)
            self.send_response(status)
            for name, value in headers.items():
                self.send_header(name, value)
            self.end_headers()
            if payload:
                self.wfile.write(payload)

        def log_message(self, *args):
            pass

    with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
        thread = threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.02})
        thread.start()
        try:
            yield f"http://127.0.0.1:{server.server_port}"
        finally:
            server.shutdown()
            thread.join()


def corpus_case(case_id):
    return next(case for case in json.loads(evaluate.CASES.read_text())["cases"] if case["id"] == case_id)


def json_response(payload, status=200, **headers):
    return status, headers, json.dumps(payload).encode()


class ScoringTests(unittest.TestCase):
    def test_corpus_is_valid_and_contains_disjoint_holdout(self):
        cases = json.loads(evaluate.CASES.read_text())["cases"]
        self.assertEqual(len(cases), len({case["id"] for case in cases}))
        self.assertGreaterEqual(sum(case["split"] == "holdout" for case in cases), 4)
        for case in cases:
            with self.subTest(case=case["id"]):
                self.assertIn(case["kind"], ("lookup", "search", "lemma"))
                self.assertTrue(set(case["sources"]) <= set(providers.DIRECT))
                self.assertTrue(case["evidence"])
                if case["kind"] == "lookup":
                    self.assertTrue(case["identifier"])
                for category in ("exact", *evaluate.RELATED_CATEGORIES):
                    for item in case.get(category, []):
                        self.assertTrue(item["keys"])
                        for identity in item["keys"]:
                            self.assertEqual(identity, identity.lower())

    def test_work_identity_retains_requested_revision_without_guessing(self):
        case = corpus_case("arxiv-withdrawal")
        rows = [
            {"url": "https://arxiv.org/abs/2607.04365", "publication_status": "withdrawn"},
            {"url": "http://arxiv.org/pdf/2607.04365v1.pdf", "publication_status": "active"},
            {"doi": "https://doi.org/10.48550/arXiv.2607.04365", "version": "v2",
             "publication_status": "active"},
            {"url": "https://arxiv.org/html/2607.04365v2", "publication_status": "withdrawn"},
        ]
        metrics, evidence = evaluate.assess(case, rows, {"status": "ok"}, [1, 3, 5])
        self.assertEqual(metrics["exact_hits"], {"1": 1, "3": 1, "5": 1})
        self.assertEqual(metrics["first_version_exact_rank"], 3)
        self.assertEqual(metrics["first_status_exact_rank"], 4)
        self.assertEqual(metrics["mislabeled_candidates"], 1)
        self.assertNotIn("effective_version", evidence[0])
        self.assertEqual(evidence[1]["effective_version"], "1")

    def test_neighbor_and_support_are_only_mislabeled_when_promoted(self):
        case = corpus_case("dinov-3-12-problem-specific-lead")
        rows = [
            {"url": "https://github.com/Okidoki9903/unsolved-science/pull/1307", "relationship": "exact"},
            {"doi": "10.3390/E18110410", "relationship": "resolution"},
            {"url": "https://arxiv.org/abs/2607.07851v1"},
            {"url": "https://github.com/Okidoki9903/unsolved-science/pull/1838/files"},
            {"url": "https://unjudged.example/result"},
        ]
        metrics, evidence = evaluate.assess(case, rows, {"status": "ok"}, [1, 3, 5])
        self.assertEqual([item["category"] for item in evidence],
                         ["neighbors", "support", "context", "exact", "unjudged"])
        self.assertEqual(metrics["exact_hits"], {"1": 0, "3": 0, "5": 1})
        self.assertEqual(metrics["mislabeled_candidates"], 2)

    def test_conflicting_revisions_do_not_count_as_exact_revision(self):
        case = corpus_case("arxiv-withdrawal")
        rows = [{"url": "https://arxiv.org/pdf/2607.04365v1", "version": "2",
                 "publication_status": "withdrawn"}]
        metrics, evidence = evaluate.assess(case, rows, {"status": "ok"}, [1, 3, 5])
        self.assertEqual(metrics["first_exact_rank"], 1)
        self.assertIsNone(metrics["first_version_exact_rank"])
        self.assertIsNone(metrics["first_status_exact_rank"])
        self.assertEqual(metrics["mislabeled_candidates"], 1)
        self.assertEqual(evidence[0]["conflicting_versions"], ["1", "2"])

    def test_required_statement_is_scored_separately_from_document(self):
        case = corpus_case("geiger-kubin-entropy-identity")
        rows = [
            {"doi": "doi.org/10.3390/e18110410", "name": "Proposition 4"},
            {"doi": "doi.org/10.3390/e18110410", "name": "Proposition 5.", "statement": "body"},
        ]
        metrics, evidence = evaluate.assess(case, rows, {"status": "ok"}, [1, 3, 5])
        self.assertEqual(metrics["first_exact_rank"], 2)
        self.assertEqual(evidence[0]["category"], "context")
        self.assertNotIn("statement", evidence[1])
        self.assertEqual(evidence[1]["statement_sha256"], evaluate.hash_bytes(b"body"))

    def test_known_hexagon_and_palomar_aliases_are_equivalent_for_case(self):
        case = corpus_case("wowii-268-prior-resolution")
        rows = [
            {"url": "https://hexagonmath.org/abs/2611.01277v1"},
            {"page": "https://delphi.science/r/palomar/PALOMAR-2026-11-28-000041"},
        ]
        metrics, evidence = evaluate.assess(case, rows, {"status": "ok"}, [1, 3, 5])
        self.assertEqual(metrics["gold_targets"], 1)
        self.assertEqual(metrics["exact_hits"]["5"], 1)
        self.assertEqual([item["category"] for item in evidence], ["exact", "exact"])

    def test_quantum_walk_alias_pass_requires_the_same_paper_identity(self):
        corpus = evaluate.CASES.with_name("cases-arxp-30034-2026-11-30.json")
        cases = {case["id"]: case for case in json.loads(corpus.read_text())["cases"]}
        rows = [
            {"title": "Arithmetic of Bohr Frequencies Governs Uniform Mixing in Randomly Timed Quantum Spin Chains"},
            {"url": "https://arxiv.org/abs/2607.25490v1", "relationship": "resolution"},
            {"doi": "10.48550/arXiv.2609.14463"},
            {"url": "https://arxiv.org/html/2609.14463v1"},
        ]
        for case_id in ("arxp-30034-path-mixing-prior-work", "arxp-30034-xy-chain-alias"):
            with self.subTest(case=case_id):
                metrics, evidence = evaluate.assess(cases[case_id], rows, {"status": "ok"}, [1, 3, 5])
                self.assertEqual([row["category"] for row in evidence],
                                 ["unjudged", "support", "exact", "exact"])
                self.assertEqual(metrics["exact_hits"], {"1": 0, "3": 1, "5": 1})
                self.assertEqual(metrics["mislabeled_candidates"], 1)

    def test_quantum_walk_pr_case_distinguishes_partial_result_from_rank_work(self):
        corpus = evaluate.CASES.with_name("cases-arxp-30034-2026-11-30.json")
        case = next(case for case in json.loads(corpus.read_text())["cases"]
                    if case["id"] == "arxp-30034-random-time-paths-pr")
        rows = [
            {"url": "https://github.com/Okidoki9903/unsolved-science/pull/1219"},
            {"url": "https://arxiv.org/abs/2609.14463v1"},
            {"url": "https://github.com/Okidoki9903/unsolved-science/pull/1963/files"},
        ]
        metrics, evidence = evaluate.assess(case, rows, {"status": "ok"}, [1, 3])
        self.assertEqual([row["category"] for row in evidence], ["neighbors", "support", "exact"])
        self.assertEqual(metrics["first_exact_rank"], 3)


class TransportTests(unittest.TestCase):
    def test_all_failed_sources_do_not_report_confirmed_absence(self):
        case = corpus_case("missing-arxiv-identifier")

        def rejected(path, body):
            self.assertEqual(body, {"id": "2607.99999"})
            self.assertEqual(path, providers.SCHOLARLY_RPC + "LookupPaper")
            return json_response({"coverage": [{"provider": "arxiv", "status": "quota"},
                                                {"provider": "delphi", "status": "timeout"}]})

        with endpoint(rejected) as url:
            records = evaluate.run_route("vrooli-scholarly", [case], 10, 2, {"vrooli-scholarly": url})
        self.assertEqual(records[0]["receipt"]["status"], "unavailable")
        self.assertFalse(records[0]["metrics"]["verified_empty"])
        self.assertEqual(evaluate.summarize(records, [1, 3, 5])["available_cases"], 0)

    def test_partial_result_survives_when_one_provider_times_out(self):
        case = corpus_case("dinov-versioned-source")

        def partial(path, body):
            return json_response({
                "coverage": [{"provider": "arxiv", "status": "ok"},
                             {"provider": "delphi", "status": "timeout"}],
                "papers": [{"provider": "arxiv", "arxivId": "2607.07851", "version": "1",
                            "canonicalUrl": "https://arxiv.org/abs/2607.07851v1"}],
            })

        with endpoint(partial) as url:
            records = evaluate.run_route("vrooli-scholarly", [case], 10, 2, {"vrooli-scholarly": url})
        result = records[0]
        self.assertEqual(result["receipt"]["status"], "ok")
        self.assertTrue(result["receipt"]["partial"])
        self.assertEqual(result["metrics"]["first_version_exact_rank"], 1)
        metrics = evaluate.summarize(records, [1, 3, 5])
        self.assertEqual(metrics["partial_cases"], 1)
        self.assertEqual(metrics["complete_cases"], 0)
        self.assertEqual(metrics["exact_recall_at_k"]["1"], 1)
        self.assertEqual(metrics["provider_coverage"], {"arxiv:ok": 1, "delphi:timeout": 1})

    def test_empty_and_degraded_empty_remain_distinct(self):
        case = corpus_case("missing-arxiv-identifier")
        for status, expected, confirmed in (("empty", "empty", True), ("quota", "partial_empty", False)):
            with self.subTest(status=status):
                def respond(path, body):
                    return json_response({"coverage": [{"provider": "arxiv", "status": "empty"},
                                                        {"provider": "delphi", "status": status}]})
                with endpoint(respond) as url:
                    records = evaluate.run_route("vrooli-scholarly", [case], 10, 2, {"vrooli-scholarly": url})
                self.assertEqual(records[0]["receipt"]["status"], expected)
                self.assertEqual(records[0]["metrics"]["verified_empty"], confirmed)

    def test_http_outage_and_invalid_payload_are_not_empty(self):
        cases = corpus_case("missing-arxiv-identifier")
        for status, payload, expected in ((503, b"", "unavailable"), (504, b"", "timeout"),
                                          (200, b"<html>", "invalid_response")):
            with self.subTest(status=status):
                with endpoint(lambda path, body: (status, {}, payload)) as url:
                    rows, receipt = providers.retrieve("searxng", cases, 10, 2, {"searxng": url})
                self.assertEqual(rows, [])
                self.assertEqual(receipt["status"], expected)
                self.assertEqual(receipt["http_status"], status)

    def test_atom_schema_failure_does_not_confirm_absence(self):
        case = corpus_case("missing-arxiv-identifier")
        content = b'<feed xmlns="http://www.w3.org/2005/Atom"/>'
        with endpoint(lambda path, body: (200, {}, content)) as url:
            with patch.object(providers, "ARXIV", url):
                row = evaluate.run_route("arxiv", [case], 10, 2, {})[0]
        self.assertEqual(row["receipt"]["status"], "invalid_response")
        self.assertFalse(row["metrics"]["verified_empty"])

    def test_unsupported_rpc_input_preserves_diagnostics(self):
        case = corpus_case("wowii-268-immutable-registry-record")
        error = {"code": "invalid_argument", "message": "enter an arXiv identifier or DOI"}
        with endpoint(lambda path, body: json_response(error, status=400)) as url:
            rows, receipt = providers.retrieve("vrooli-scholarly", case, 10, 2, {"vrooli-scholarly": url})
        self.assertEqual(rows, [])
        self.assertEqual(receipt["status"], "input_error")
        self.assertEqual(receipt["rpc_code"], "invalid_argument")

    def test_rate_limit_stops_direct_route_and_retains_retry_after(self):
        case = corpus_case("dinov-versioned-source")
        with endpoint(lambda path, body: (429, {"Retry-After": "60"}, b"")) as url:
            with patch.object(providers, "SEMANTIC_SCHOLAR", url):
                records = evaluate.run_route("semantic-scholar", [case, case], 10, 2, {})
        self.assertEqual(records[0]["receipt"]["status"], "quota")
        self.assertEqual(records[0]["receipt"]["retry_after"], "60")
        self.assertEqual(records[1]["receipt"]["status"], "not_run")
        result = evaluate.summarize(records, [1, 3, 5])
        self.assertEqual(result["attempted_requests"], 1)
        self.assertEqual(result["exact_recall_at_k"]["1"], 0)
        self.assertIsNone(result["available_exact_recall_at_k"]["1"])


if __name__ == "__main__":
    unittest.main()
