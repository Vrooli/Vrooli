# Tarazed integration record

## Progress Log

### Production polish beginning 26 December 2026

The same edit now survives a trip to model setup, an interrupted request and a second writer. Studio distinguishes access refusals, missing safety review, unavailable models, storage and spending. It can keep both edits after a conflict. A copied draft needs fresh approval for a new external operation. A failed render cannot silently export the original.

| Journey | Observed behavior |
|---|---|
| Library | A single sparse batch review updates selected fields and preserves unrelated notes. Phone transfer, interruption, retry and restore into a separate library ran in isolated homes. |
| Work | A queued report remained readable after completion. Active jobs lead the list. Held work stops asking for progress. Browser checks followed the receipt to the output and exercised loss of contact and cancellation. |
| Setup | The model sheet separates files, first-use dependencies, temporary space and disk reserve. Selection, availability, defaults, failed setup and recovery ran with the real client. Japanese and Arabic checks included large type and 320-pixel layouts. |
| Spending | The service includes pending work in admission and reports recorded cost separately. Saving a stale limit returned HTTP 412. The browser retained the proposed value, read the newer limit and exercised both choices. Zero blocked paid work. |
| Commerce | A disposable shop issued a signed household file. Two installations exercised checkout cancellation, return, rejection, offline restoration and refund during a batch. The refund stopped further edits and preserved undo. The payment redirect and buyer were simulated. The ordinary installation remains free. |
| Operations | Twelve isolated groups ran 63 checks with 60 inspected outputs across 52 operations. All 39 compute tools, five reports and eight AI operations produced checked results. The other checks covered two withheld outputs and reconnection followed by cancellation. Ten local model folders were exercised on CPU. |
| Cost | At 1800 × 1200, median allocations for lighting fell from 34.61 to 8.66 MB. An unscaled color print fell from 26.86 to 0.92 MB and a one-bit print from 26.90 to 9.62 MB. Host load varied too much to infer a general latency gain. |

All 13 registered browser journeys passed in sequence against one set of client, API and test binaries. The indexed 200,000-photo run used memory-backed storage. It decoded its first full thumbnail in 266 ms, received 400 previews for 400 requested items and kept 52 images mounted. No frame was blank or undecoded over 160 frames and 9,920 pixels of scrolling. Earlier runs took 731 ms and 1,907 ms. The latter missed the first-thumbnail budget. The 40-picture batch produced 38 edits and two expected bounds errors. Undo restored all 40. In a separate masked edit, 29,330 pixels changed inside and zero outside.

The UI passed 552 tests in 56 files. Statement and line coverage reached 91.79%, branches 88.32% and functions 84.88%. Type checking, lint and all 80 API and 28 CLI packages with tests passed. The six recordings cover desktop and touch exports, conflict recovery, purchase review, cancellation, offline restoration, refund and undo. Local playback and file links were checked at widths of 1440, 390 and 320 pixels.

The 27 December restart and readiness check passed. Both services reported the same build and all 40 client files matched the recording build. A forced startup download failure caused one automatic retry. A later failure left the draft intact until the person editing chose to reload. Test Genie `20261227-050351-4eec3165` passed 25 of 27 phases. The startup retry and a more precise Toolkit assertion cleared both failures. Run `20261227-052855-05510398` passed quality, unit and experience.

Architecture Cartographer derived 12 domains. All 125 code references from 50 requirements resolve to one owner each. The other requirements include attended trials and release evidence. The package inventory covers 112 Go packages across API handlers, internal packages and CLI groups. The notification type belongs to the component that displays it, breaking its import cycle with the queue. Test Genie `20261227-054233-ce39a6ea` passed architecture and documentation with the findings recorded in the [open problems](PROBLEMS.md#architecture-drift).

Use the [testing guide](TESTING.md) for repeatable checks and the [evidence limits](PROBLEMS.md) for remaining release work. The research topic `image-tools-foundation` retains the receipts under `work/tarazed/polish`, including `capabilities/qualification.json` and the commerce exercise.

### First v4.1 release on 26 December 2026

The home UI now opens Photos and the first import page. Studio and Make use the shared picture history. A saved tool, a batch and a one-photo edit read the same step definitions. The public scenario name and command remain `image-tools`.

| Observed | Evidence and limit |
|---|---|
| 97 tools and two intentional retirements | Temporary addition checked through typed execution and CLI. [Manifest](CAPABILITY-MANIFEST.md) |
| One authority for decisions | Checked 11,640 previous answers, of which 3,987 became stricter and zero became weaker. [Permissions](../reference/permissions.md) |
| Durable pictures | Five steps recovered after interruption. A 40-picture run reported two expected misses and undid all changes. [Steps](../reference/steps.md) |
| Responsive library | 200,000 entries. Each of two pages returned 200 indexed miniatures. In the two release runs the first full thumbnail decoded in 345 ms and 327 ms. Both runs had a decoded image in all 160 frames over 9,920 pixels of scrolling. The grid retained 52 and 53 images respectively. |
| Recovery | Killed a worker after 15,011 of 30,000 synthetic photos. Resumed without resubmission and verified all hashes, an album, a name, both revisions and the chosen edit on restore. The fixture used memory-backed temporary storage. A second test killed a restore during publication and retried it. |
| Screen evidence | Ten reference views at two widths. Seven routes and four populated states checked at both widths. The phone used touch emulation. |
| Model choice | Six local CPU operations on three synthetic repairs. The next choice followed three controlled votes. The recorded effect establishes preference handling, independent of visual quality. |
| Payment boundary | Two isolated installations accepted a signed test receipt. A signed refund blocked replay. No money moved. |

At the first release the running home installation matched the UI used for recording. `make verify-running` also checks the service identity and actual browser rendering. The previous build was rejected when compared with the same running server. The eight [browser scripts](TESTING.md#browser-evidence) registered then passed twice after capacity became available. The home restart and wait succeeded at the new 45% host memory pressure limit. The API and UI reported the same build and startup operation. The empty home library and all six installed models survived the restart.

The wider Test Genie release run `20261226-172622-85a309f4` passed 26 phases. Security flagged three lease field descriptions, the media format pattern and two uses of a general-purpose random generator for inference seeds. The library now uses one name for the shared lease field and a descriptive media pattern name. The generated endpoint contract stayed byte-identical. Direct requests and Studio use one system randomness source in the same 31-bit range. Replaying an edit keeps explicit zero and the generated seed. The four affected Go packages passed, including three consecutive runs of the focused replay and seed tests.

Test Genie run `20261226-173757-a8142a8d` passed all 27 phases together after the fixes. Security reported zero errors. Architecture reported 331 errors without blocking the run. [Open problems](PROBLEMS.md#architecture-drift) records remaining findings and both coverage measurements.

An earlier run `20261226-095708-c1d03f1d` passed all 14 phases. The run included storage, contracts, the served experience and tidiness. An earlier check found 637 functions above complexity ten. The follow-up found 326 against the unchanged baseline of 372. The command tests now use CLI Core for manifest discovery and execution. Test Genie also retained warnings, including file-level coverage and code duplication.

A later suite, `20261226-100424-0741bdfb`, passed 13 phases. Two unit fixtures tried to change an existing catalog ID. After correcting creation order, `20261226-101303-64cfbab7` passed the unit phase. The two runs together covered all 14 phases.

In a separate browser pass, six scroll frames had no decoded image. A retry passed the scroll check but revealed that all 400 page entries lacked indexed previews. The fixture had written JPEG bytes without cache metadata. It now uses the service cache writer, and [the browser check](TESTING.md#browser-evidence) requires a miniature for every indexed entry. Uncached scrolling remains sensitive to load.

When host pressure held a frame request, Studio reported **Working…** indefinitely. Studio now links the waiting revision to Jobs, where the browser paused, reopened and canceled the request. With capacity, a new home produced a still and a loop while withholding the unreviewed trim. A separate, offline CPU run with verified classifiers, YuNet and FairFace reviewed 24 input and 24 result frames. It released the one-second trim in 32.47 seconds, a still from 500 ms in 4.01 seconds and a 12-frame loop in 10.4 seconds. The trim exceeded the 15-second observation window. The job finished without resubmission. See [Studio](../guides/studio.md).

An expanded import test found duplicate install submissions and a catalog overwrite. A custom ID now has one definition. Repeating an import can recover an installed receipt. A different source or rights declaration needs a new ID. Model lifecycle fixtures configure their runtime before registration. The seven package-specific coverage checks also enforce the test process exit status.

The folder CLI exited successfully even when the library recorded failed uploads. The real command now exits nonzero after saving the counts and run ID. After a simulated HTTP 503 it refused a same-size replacement with the old timestamp. Restoring the correct bytes and resuming uploaded just that file. Folder and package imports now use one HTTP receipt reader. Both check the destination library, digest and size. An older preview without a package fingerprint requires a fresh preview. CLI statement coverage reached 85.05%. Test Genie run `20261226-103105-a3bf2fbc` passed unit, docs and tidiness. Its complexity count fell to 323.

The protocol change moved 19 message names into the shared package. A comparison covered 281 message layouts, 18 enums, 14 services and 72 RPCs. Field numbers and service paths stayed the same. Source consumers needed new imports. Seventeen external caller groups exercised the service, including expected refusals. The Go race detector checked the job queue, which waits for accepted receipt writes before shutting down.

A 320-pixel screen with larger text exposed an English version count running out of space. The menu keeps a full localized description even when only the number fits visually. English, Japanese and Arabic touch checks opened the versions dialog. History dates now follow the app language. The visual checks wait for the print effect before capturing the comparison or recording a tour.

The UI passed 411 tests in 47 files. Lines and statements reached 92.81%, functions 87.96% and branches 91.01%. The [size and coverage goals](PROBLEMS.md#architecture-drift) remain open.

The earlier Linux launch smoke test accepted a healthy supervisor while Electron showed only a JSON response. The desktop runtime now handles health at `/health` and opens the app at `/`. The package test checks the renderer document and the entry module. Four pass 12 unsigned packages passed extraction and content checks against 1,298 stable source inputs. Two independent Linux AppImage runs confirmed that the exported 840 × 600 PNG matched the stored result before and after relaunch. The original remained unchanged. Native Windows and Mac installation, physical phone checks and external sales remain open.

The live home upgrade followed a detached catalog rehearsal. The existing catalog contained no photo libraries. Twenty legacy recipes acquired picture history. The old periodic cleanup had offloaded six installed models during the work. Reinstallation restored all six. Four passed a full composition check. ISNet and Real-ESRGAN lacked catalog checksums. The topic retains the observed file hashes separately. An early isolated trial also fetched a public classifier despite a refusal. The fix preserved that choice across admission and review. The successful repair trial used existing weights offline. Cleanup can still reclaim eligible generated outputs and abandoned staging material. Weight removal requires an explicit request.

See [testing](TESTING.md), [open problems](PROBLEMS.md) and [qualification](MATURATION-PLAN.md). The integration evidence resides in `~/.vrooli/research/topics/image-tools-foundation/work/tarazed`. The checked-in [work ledger](../../../../.vrooli/work/image-tools-redesign/PROGRESS.md) records the implementation sequence and remaining gates.

## History

The preceding engineering records were preserved at the same topic home in `evidence/history/engineering-20261226.tgz`, SHA-256 `bd710f92bb262a99ec73879ac07dd1ac02370730a31c281735197c20cfffc7ad`. Earlier documentation history remains at `<runtime-home>/plan-artifacts/docs-history-20260907/scenarios/image-tools/docs/internal/PROGRESS.md`.
