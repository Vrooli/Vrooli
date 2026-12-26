import unittest

from batch import catalog, plan, select


class BatchTests(unittest.TestCase):
    def setUp(self):
        self.resource = next(r for r in catalog() if r["id"] == "punch")
        self.cut = dict(id="v1", sha256="a" * 64, created_at="2026-01-01", reviews=[])
        self.work = dict(id="study1", title="Example", purpose="showcase", scope="project",
                         tags=[self.resource["tag"]], versions=[self.cut])

    def rows(self, findings=()):
        return list(plan([self.resource], [self.work], findings))

    def test_live_review_and_exact_version(self):
        self.assertEqual(self.rows()[0]["action"], "review")
        verdict = dict(reviewer="operator", rating=7, feedback="Reduce lag", decision="revise")
        self.cut["reviews"].append(verdict)
        self.assertEqual(self.rows()[0]["action"], "revise")
        self.assertEqual(self.rows()[0]["examples"][0]["review"]["feedback"], "Reduce lag")
        verdict.update(rating=9.5, decision="approved")
        self.assertEqual(self.rows()[0]["action"], "reference")
        self.work["versions"].append(dict(id="v2", created_at="2026-01-02"))
        self.assertEqual(self.rows()[0]["action"], "review")
        self.assertEqual(select(self.rows(), "study", "v1", None, 1)["batch"][0]["action"], "reference")

    def test_scope_and_attribution(self):
        self.cut["reviews"].append(dict(reviewer="critic", decision="approved", rating=10))
        self.assertEqual(self.rows()[0]["action"], "review")
        self.assertEqual(len(select(self.rows(), None, None, None, 6)["batch"]), 1)
        self.assertEqual(self.rows([dict(version_id="v1", status="open")])[0]["action"], "resolve")
        self.work["purpose"] = "concept"
        self.assertEqual([r["action"] for r in self.rows()], ["create"])

    def test_catalog(self):
        rows = list(catalog())
        self.assertEqual(len(rows), len({r["tag"] for r in rows}))
        self.assertEqual({r["kind"] for r in rows}, {"caption", "skill", "style", "kit", "format"})
