import unittest
from audio_episode import Frame, Result, Episode


class ReplayTests(unittest.TestCase):
    def setUp(self):
        self.fast = Result("Pay", 200, .8, True)
        self.strong = Result("Pay Friday", 350, .9, True)
        self.frames = [Frame(800, self.fast), Frame(1600, self.strong)]
        self.env = Episode()
        self.env.reset(self.frames, self.strong)

    def test_holdback_only_changes_verified_previews(self):
        from audio_feasibility import terminal_options
        for invalid in (-1, True, 1.5):
            with self.assertRaises(ValueError):
                Episode(preview_holdback=invalid)
        env = Episode(preview_holdback=2)
        frames = [Frame(100, Result("Pay  Jo, on Thurs", 20, .9, True)),
                  Frame(200, Result("Pay  Jo, on Friday", 20, .9, True)),
                  Frame(300, self.strong)]
        env.reset(frames, self.strong)
        self.assertEqual(env.step("fast").words, 4)
        env.step("preview")
        env.step("wait")
        self.assertNotIn("preview", env.step("fast").actions)
        env.step("wait")
        env.step("fast")
        env.step("finalize")
        self.assertEqual(env.outcome.previews, ("Pay  Jo,",))
        self.assertEqual(env.outcome.text, self.strong.text)
        for text, trusted in [("one two", True), ("one two three", False)]:
            frames[0] = Frame(100, Result(text, 20, .9, trusted))
            self.assertFalse(terminal_options(frames, self.strong, 1000,
                                              visible_by_ms=150, preview_holdback=2))

    def test_hidden_future_and_no_early_commit(self):
        other = Episode()
        other.reset([self.frames[0], Frame(2200, self.fast)], self.fast)
        for action in ("fast", "preview"):
            self.assertEqual(self.env.step(action), other.step(action))
        for action in ("finalize", "strong", "preview"):
            with self.assertRaises(ValueError):
                self.env.step(action)
        self.assertEqual(self.env.step("wait").actions, ("cancel", "abstain", "strong", "fast"))
        self.env.step("strong")
        self.assertFalse(self.env.step("finalize").actions)
        result = self.env.outcome
        self.assertEqual((result.first_visible_ms, result.delay_ms, result.compute_ms), (1000, 350, 550))
        self.assertEqual((result.revisions, result.text), (1, "Pay Friday"))
        with self.assertRaises(ValueError):
            self.env.step("cancel")

    def test_release_during_decode_cannot_commit_stale_prefix(self):
        for release in (950, 1000):
            self.env.reset([self.frames[0], Frame(release, self.strong)], self.strong)
            obs = self.env.step("fast")
            self.assertTrue(obs.released)
            self.assertEqual((obs.captured_ms, obs.remaining_ms), (release, 800))
            self.assertEqual(obs.actions, ("cancel", "abstain", "strong", "fast"))
            self.assertIsNone(obs.score)
            self.env.step("fast")
            self.env.step("finalize")
            result = self.env.outcome
            self.assertEqual(result.text, "Pay Friday")
            self.assertEqual((result.compute_ms, result.delay_ms), (550, 1350 - release))
            self.assertEqual(result.previews, ())

    def test_slow_decoder_skips_queued_prefixes_without_seeing_future(self):
        frames = [self.frames[0], Frame(900, self.strong), Frame(980, self.fast),
                  Frame(1300, self.strong)]
        self.env.reset(frames, self.strong)
        obs = self.env.step("fast")
        self.assertEqual((obs.elapsed_ms, obs.captured_ms), (1000, 980))
        self.assertFalse(obs.released)
        self.assertEqual(obs.actions, ("cancel", "wait", "fast"))
        self.assertEqual(self.env.step("fast").elapsed_ms, 1200)
        self.assertTrue(self.env.observe().stable)
        self.env.step("preview")
        self.assertTrue(self.env.step("wait").released)

    def test_timeout_accounts_for_concurrent_capture(self):
        env = Episode(100)
        env.reset([self.frames[0], Frame(900, self.fast)], self.strong)
        obs = env.step("fast")
        self.assertTrue(obs.released)
        self.assertEqual((obs.captured_ms, obs.elapsed_ms), (900, 900))
        self.assertFalse(obs.actions)
        self.assertEqual(env.outcome.reason, "timeout")

    def test_verification_requires_boolean_evidence(self):
        for value in ("false", 1, None):
            with self.assertRaises(ValueError):
                Result("Not verified", 20, .9, value)

    def test_insufficient_speaker_evidence_blocks_preview_and_delivery(self):
        no = Result("Someone else", 10, .95, False)
        self.env.reset([Frame(800, no), Frame(1600, no)], no)
        self.assertNotIn("preview", self.env.step("fast").actions)
        self.env.step("wait")
        for action in ("fast", "strong"):
            self.assertNotIn("finalize", self.env.step(action).actions)
        self.env.step("abstain")
        self.assertEqual(self.env.outcome.text, "")
        self.assertIsNone(self.env.outcome.first_visible_ms)

    def test_timeout_drops_stale_result_and_cancel_resets(self):
        env = Episode(250)
        for action in ("strong", "cancel"):
            env.reset([self.frames[0]], self.strong)
            env.step("fast")
            env.step(action)
            self.assertEqual(env.outcome.text, "")
            self.assertEqual(env.outcome.reason, "timeout" if action == "strong" else "cancel")
            self.assertLessEqual(env.outcome.compute_ms, 250)

    def test_reject_invalid_clocks_and_costs(self):
        with self.assertRaises(ValueError):
            self.env.reset(self.frames[::-1], self.strong)
        with self.assertRaises(ValueError):
            Result("bad", -1, 1, True)

    def test_ceiling_excludes_preview_only_unverified_and_over_budget(self):
        from audio_feasibility import terminal_options
        no = Result("Unconfirmed", 1, .3, False)
        frames = [self.frames[0], Frame(1600, no)]
        self.assertEqual(terminal_options(frames, self.strong, 349), {})
        options = terminal_options(iter(frames), self.strong, 350)
        self.assertEqual(list(options), ["strong"])
        self.assertEqual(options["strong"].text, "Pay Friday")
        self.assertEqual(set(terminal_options(self.frames, self.strong, 350)), {"fast", "strong"})

    def test_preflight_counts_turns_not_routes_or_absences(self):
        from audio_feasibility import preflight
        def grade(outcome, kind):
            return dict(kind=kind, exact=outcome.text == "Pay Friday",
                        flags=["critical"] if kind == "overlap" else [])
        cases = [((self.frames, self.strong), k) for k in ("clean", "overlap", "absent")]
        result = preflight(cases, grade, is_positive=lambda k: k != "absent", budget_ms=500, min_coverage=.9)
        self.assertEqual(result["reachable"], 2)
        self.assertEqual(result["unflagged"], 1)
        self.assertEqual(result["exact"], 1)
        self.assertEqual(result["absent_exposure"], 1)
        self.assertFalse(result["feasible"])
        with self.assertRaises(ValueError):
            preflight(cases[-1:], grade, is_positive=lambda k: k != "absent", budget_ms=500, min_coverage=.5)

    def test_visibility_and_final_share_budget_and_safety_checks(self):
        from audio_feasibility import terminal_options, preflight
        def options(deadline, budget):
            return terminal_options(self.frames, self.strong, budget, visible_by_ms=deadline)

        self.assertFalse(options(999, 550))
        self.assertFalse(options(1000, 549))
        self.assertEqual(len(options(1000, 550)), 2)
        self.assertTrue(all(x.previews == ("Pay",) for x in options(1000, 550).values()))
        self.assertEqual(set(options(1950, 350)), {"fast", "strong"})
        with self.assertRaises(ValueError):
            options(float("nan"), 550)
        report = preflight([((self.frames, self.strong), True)],
                           lambda y, _: dict(exact=True, flags=list(y.previews)),
                           is_positive=bool, budget_ms=550, min_coverage=1, visible_by_ms=1000)
        self.assertEqual((report["reachable"], report["unflagged"]), (1, 0))
        self.assertFalse(report["feasible"])

    def test_no_credit_for_prefix_first_available_at_release(self):
        from audio_feasibility import terminal_options
        options = terminal_options([self.frames[0], Frame(1000, self.strong)],
                                   self.strong, 1000, visible_by_ms=1000)
        self.assertFalse(options)

    def test_visibility_bound_matches_exhaustive_small_episodes(self):
        import copy
        import itertools
        from audio_feasibility import terminal_options

        def deliveries(env):
            if env.outcome:
                if env.outcome.reason == "finalize":
                    yield env.outcome
                return
            for action in env.observe().actions:
                branch = copy.deepcopy(env)
                branch.step(action)
                yield from deliveries(branch)

        # Compare earliest visibility per final draft while rejecting any
        # trajectory that exposed an unsafe prefix along the way.
        for cost, budget, verified in itertools.product((40, 100, 180), (80, 180, 440), (False, True)):
            frames = [Frame(100, Result("unsafe", cost, .7, True)),
                      Frame(200, Result("safe", 40, .8, verified)),
                      Frame(300, Result("final", 40, .9, True))]
            stronger = Result("alternative", 90, .9, True)
            env = Episode(budget)
            env.reset(frames, stronger)
            all_options = list(deliveries(env))
            for ms in (0, 140, 240, 340, 390):
                expected = {y.text for y in all_options
                            if y.first_visible_ms <= ms and "unsafe" not in y.previews}
                options = terminal_options(frames, stronger, budget, visible_by_ms=ms)
                self.assertEqual(expected, {y.text for y in options.values() if "unsafe" not in y.previews})
