# Open problems and evidence limits

## Entries

| Owner | Observation | Resolution test |
|---|---|---|
| Library | Removing or forgetting data cannot recall an exported archive or an independently retained old catalog. External sources can move. | Restore to an empty destination. Check that linked originals can still be reached and that deletion and archive ownership are clear. |
| Library | Without cached miniatures, one high-load run had six frames with no visible decoded image. The corrected indexed check passed. | Repeat `IMAGE_TOOLS_COLD=1 make browser-scale` and `make browser-scale` under the same conditions. Measure misses separately. |
| Studio | The host now admits the frame request. A fully reviewed CPU trim took 32.47 seconds on a cold start, past the browser check’s 15-second deadline. | Keep the original deadline visible. Measure source and output review separately on the target host. A completed still or loop cannot establish trim speed. |
| Studio | A change appeared on the next preview callback in local testing. Elapsed times ranged from 7.9 to 70 ms. | Re-run the 48 MP comparison and latency trace on the intended devices. Keep the full-resolution server render authoritative. |
| Safety | Two proposed consent changes have no operator decision. The implementation preserves stricter behavior. | Review the frozen differences and exercise all output paths before changing policy. |
| Inference | The local capacity broker denied the 20-edit Klein trial. The rented training comparison is also unqualified. | Obtain adequate available capacity and explicit permission for rental or real photos. Retain timings and raw output observations for the exact model. |
| Model provenance | The active catalog lacks checksums for the ISNet and Real-ESRGAN files. The upstream release metadata for [ISNet](https://api.github.com/repos/danielgatis/rembg/releases/tags/v0.0.0) and [Real-ESRGAN](https://api.github.com/repos/xinntao/Real-ESRGAN/releases/tags/v0.2.5.0) returned empty digests for the three files on 26 December. Locally computed hashes alone cannot establish their origin. | Obtain independent release digests, pin them in the model catalog and rerun composition verification. |
| Desktop | The bundled root previously returned health JSON. An actual Linux AppImage now opens Photos, edits, exports and reopens the saved version. Windows and Mac still require native verification. | Install each build on a clean target, check the window contents, edit, export, quit, relaunch and restore. |
| Commerce | Offline machines learn of refunds only on receipt import. Credits have no verified paid delivery path. | Exercise payment, refund, a one-image debit and reconciliation after retries with the authorized shop. |

## Architecture Drift

The application has 14,237 screen lines including CSS. The API, CLI and Python sidecar contain 119,890 implementation lines, above the design target of 75,000–83,000. The physical count excludes generated files, tests, test fixtures and environment directories. The retained measurement script in the research topic lists every counted path.

The complexity check passed at 323 functions above ten against the 372 baseline in Test Genie run `20261226-173757-a8142a8d`. The earlier run recorded 637. The next substantial opportunities are startup wiring, manifest validation, step dependency planning and 3D asset validation. Preserve the existing thresholds and check inputs and failure behavior before consolidating these paths.

Statement coverage measured 77.79% for the Go API and 85.05% for the CLI. Both cleared the configured 75% minimum. A separate API run with `-coverpkg=./...` counted calls from other packages’ tests and reached 80.72% on the same 39,707 statements. Both API measurements remain below the redesign goal of 85%. Exercise process startup, admission, failures before publication and model recovery through their real boundaries. The per-package gate must fail if the tests fail at any coverage.

The 27-phase release check passed with outstanding findings. Architecture reported 331 errors, including boundary findings. Security reported 263 warnings, including integer conversions, and zero errors. Use the run ID above to retrieve the findings through Test Genie. Check the affected inputs and boundaries before treating a finding as resolved.

The catalog is authoritative for callable tools. A consumer may still require a stable wire type, preset identifier or historical blob key. Remove such a bridge only after exercising the callers listed in the migration inventory.

## Keeping this register useful

Enter the observed defect, its owner and the smallest check that demonstrates resolution. Keep old measurements and superseded hypotheses in the [history](PROGRESS.md#history). Report outside-scope defects through the shared work journal.
