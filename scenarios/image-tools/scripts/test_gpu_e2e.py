"""The attended gate requires matching output, execution and admission receipts."""
import json
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
from unittest import TestCase
from unittest.mock import patch

from gpu_e2e import check_events, check_job, generate


class GenerationReceiptTest(TestCase):
    def setUp(self):
        model = "flux-2-klein-4b"
        self.plan = dict(operation="text_to_image", model_id=model, gpu_viable=True, tier="local-gpu")
        self.result = dict(job_id="one", model=model, state="succeeded", execution_tier="local-gpu",
                           gpu_claim_bytes="350", result_refs=["out/one.png"])
        self.meta = dict(execution_device="gpu", execution_tier="local-gpu",
                         gpu_capacity_claim_id="claim", gpu_claim_bytes="350",
                         gpu_observed_free_bytes="860", gpu_driver_reserved_bytes="44",
                         gpu_unobserved_grants_bytes="470", gpu_available_before_claim_bytes="390",
                         ram_capacity_claim_bytes="1100", cpu_capacity_milli="4000",
                         capacity_release="released", disk_job_completion_status="completed",
                         gpu_residency="streamed", inference_cuda_peak_reserved_bytes="255",
                         inference_cuda_allocator_limit_bytes="300")
        self.job = dict(id="one", operation="text_to_image", state="JOB_STATE_SUCCEEDED",
                        lane="JOB_LANE_GPU", result_ref="out/one.png",
                        request={"model_id": model}, result_meta=self.meta)

    def test_receipts_and_real_headroom_agree(self):
        check_job(self.plan, self.result, self.job)

    def test_wrong_or_missing_proof_fails(self):
        for field, value in (("execution_device", "cpu"), ("gpu_capacity_claim_id", ""),
                             ("gpu_claim_bytes", "300"), ("gpu_observed_free_bytes", "840"),
                             ("gpu_unobserved_grants_bytes", "0"), ("capacity_release", "pending"),
                             ("disk_job_completion_status", "reserved"),
                             ("inference_cuda_peak_reserved_bytes", "301"),
                             ("inference_cuda_allocator_limit_bytes", "350")):
            with self.subTest(field), self.assertRaises(ValueError):
                check_job(self.plan, self.result, dict(self.job, result_meta=dict(self.meta, **{field: value})))

    def test_consistent_but_overcommitted_budget_fails(self):
        meta = dict(self.meta, gpu_observed_free_bytes="800", gpu_available_before_claim_bytes="330")
        with self.assertRaisesRegex(ValueError, "cannot fund"):
            check_job(self.plan, self.result, dict(self.job, result_meta=meta))

    def test_preflight_and_delivered_result_must_match_actual_job(self):
        for altered in (dict(self.result, job_id="two"), dict(self.result, model="other"),
                        dict(self.result, result_refs=["out/two.png"])):
            with self.assertRaises(ValueError):
                check_job(self.plan, altered, self.job)
        with self.assertRaises(ValueError):
            check_job(dict(self.plan, gpu_viable=False), self.result, self.job)

    def test_watch_requires_one_corresponding_terminal_event(self):
        running = json.dumps(dict(job_id="one", state="JOB_STATE_RUNNING", progress=5))
        done = json.dumps(dict(job_id="one", state="JOB_STATE_SUCCEEDED", progress=100))
        check_events([running, running, done], "one")
        for events in ([], [running], [done, running], [done, done], [done.replace("one", "two")],
                       [done.replace("100", "99")], [done.replace("SUCCEEDED", "FAILED")], ["{"]):
            with self.subTest(events), self.assertRaises(ValueError):
                check_events(events, "one")

    def test_watch_interruption_only_cancels_its_own_unfinished_job(self):
        for target, state, cancel in (("one", "QUEUED", True), ("one", "SUCCEEDED", False),
                                      ("different", "RUNNING", False)):
            with self.subTest(state), TemporaryDirectory() as tmp, patch("gpu_e2e.run_cli") as cli, \
                    patch.dict(os.environ, {"GPU_E2E_TIMEOUT_SECONDS": "7"}), \
                    patch("gpu_e2e.subprocess.run", side_effect=subprocess.TimeoutExpired("watch", 7)) as watch:
                cli.side_effect = [dict(job_id="one"), dict(job=dict(id=target, state="JOB_STATE_" + state)),
                                   {}, dict(job=dict(id="one", state="JOB_STATE_CANCELED"))]
                with self.assertRaises(subprocess.TimeoutExpired):
                    generate(Path(tmp), Path(tmp) / "one.png")
                self.assertEqual(watch.call_args.kwargs["timeout"], 7)
                calls = [c.args[1:] for c in cli.call_args_list[2:]]
                self.assertEqual(calls, [("jobs", "cancel", "one"), ("jobs", "wait", "one")] if cancel else [])
