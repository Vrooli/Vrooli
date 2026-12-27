# DC12 candidate suite quality review

**Disposition: candidate only; not frozen or qualified.** Manifest v0.1.3 has exactly 30 rows: 10 browser-only, 10 device-only, and 10 proposed cross-surface compositions. Every row includes a stable-reference proposal, explicit start/reset description, typed independent terminal assertion, route/observation requirements, privacy posture, and evidence requirements. Unproven values remain `needs-capture` or `UNRESOLVED`.

## Source alignment

- Program Runtime's `cross-surface-task` v1 runs the browser task first, gates the device leg on caller-defined browser assertions, resolves an exact durable Device Control ID, retains independent owner outcomes, and does not pass browser observations, credentials, consent receipts, or grants as ordinary device inputs. Candidate cross-surface rows require that contract and both owner receipts.
- Browser tasks reference the Device Control journey site's concrete routes. These are fixture routes, not pre-existing independently qualified agent tasks. Per-task independent oracle receipts and reproducible starts still need capture.
- Device candidates reuse safe app/navigation tasks from DC7 v0.4, including its documented substitutions. Controller-specific tuning and route-comparison cases are excluded. A read-only `device-control device list --all --full --json` capture on 2026-12-06 resolved durable IDs for the SmartTV and Moto G7 and showed generic app-lifecycle, input, screenshot and semantic-tree capabilities available. The API 36 emulator alias is absent from the inventory, and the Android SDK owner reports `/dev/kvm` absent and cannot list AVDs; D09–D10 are therefore candidate-only substitutions to the available Moto G7. Device build identities, task-specific installed packages, start fingerprints and reset receipts remain unresolved; no device action was taken.
- Cross-surface rows remain proposals. Their browser postconditions are now route-specific, and redirect/SPA tasks can require an exact browser final-path match before Device Control preparation. DC7 evidence does not establish exact device identity/reset or meaningful goal coupling. Before freeze, capture must establish coherent user tasks with separate owner assertions and no raw browser data transfer.

## Quality findings and remaining work

1. **Fixture binding:** Device Control journey origins are ephemeral loopback endpoints; rows now pin the Device Control journey-site source tree fingerprint `7069fc3b8322eaaac93c7568478d2af1a58280cd714abffb85ec59a2b99f5c1d`, but exact runtime revision and route-specific oracle evidence are not captured. Capture those before freezing.
2. **Device identity and state:** D01–D10 and X01–X10 now reference the exact SmartTV or Moto G7 durable IDs from the inventory capture, with generic capability availability attached at the suite level. D09–D10 replace the unavailable API 36 emulator route with candidate Moto G7 targets; Gmail package presence is unverified. Verify each task's app/control, capture target/build identity and typed starting state, then capture a repeatable reset receipt before freeze. No target was actuated for this task.
3. **Independent assertions:** Browser expectations are typed and owner-independent in intent, but some require fixture-oracle details (especially navigation/effect records). Cross-surface browser postconditions now have source-backed typed selector/mode/expected fields; real browser receipts and fixture-owned oracle responses still need capture.
4. **Cross-surface validity:** Sequential use of both surfaces alone is not sufficient. Each X row needs evidence that the paired goal is meaningful and a frozen task-specific browser assertion; otherwise replace the row before freezing.
5. **Privacy and measurement:** Local-only is the candidate default. Remote routes and paid sources are not authorized here. The required evidence fields preserve null/unknown cost semantics and avoid raw surface content in exported reports.
6. **Freeze discipline:** The manifest has no frozen timestamp, execution score, or qualification claim. It must remain a candidate until all row-level capture gates are met and the exact manifest is versioned and hashed.

## Fixture verification

Run `python3 -m unittest discover -s scenarios/program-runtime/.vrooli/program-runtime/tests -p test_dc12_manifest.py` from the repository root. The check recomputes the source fingerprint, verifies all 20 browser references and checks the initial title against an ephemeral loopback site. The other row-level evidence and device resets are still pending.

## Review conclusion

The manifest is structurally complete as a **candidate** and useful as a capture plan. It is not yet a defensible held-out benchmark: the device bindings and resets are unobserved, browser task oracles are not captured per row, and cross-surface goal coupling remains unproven. No inference, device, paid route, or credit operation was performed.
