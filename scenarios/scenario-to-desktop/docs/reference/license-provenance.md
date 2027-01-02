# License Provenance

Desktop release qualification separates an explicit publisher license
declaration from the scenario's own `LICENSE` bytes. Neither this owner nor
the analyzer selects a license, reconstructs terms from an identifier, or
borrows the repository root `LICENSE` for a scenario.

## Evidence

- Explicit declarations come from `.vrooli/service.json#service.license` and
  `ui/package.json#license`. Differing explicit declarations are reported as
  `ambiguous`; no declaration is never defaulted to `MIT`.
- The scenario-local `LICENSE` is resolved through a confined root with
  regular-file and 1 MiB checks. Its digest is `sha256` over the exact bytes,
  including line endings and BOM, and its origin is
  `scenarios/<scenario>/LICENSE`.
- Release materialization requires the explicit service declaration,
  matching UI/desktop declarations when present, the pinned source `LICENSE`,
  and byte-identical generated installer notice. The derived installer inputs
  remain `desktop.license` and `desktop.notice_sha256`; changes before/after
  the isolated build are refused.
- Release staging and preflight/generation gates recheck that these inputs
  are present and matched. Public, signing, publish, delivery or approval
  flows fail on `missing`, `invalid`, `ambiguous` or changed provenance.
- Release staging re-derives the explicit declaration and exact scenario
  `LICENSE` digest from the immutable source release named by the retained
  candidate (`SourceReleaseDigest` / `SourceCommit` / bundle digest) using
  the existing Scenario-to-Cloud source reader. A changed valid-shape value
  in the retained build inputs, source archive, or release metadata is
  refused with a named error before upload. This is an identity check against
  the pinned source bytes, not a second local digest or a legal judgment.
  Release staging therefore requires the existing S2C read identity; if the
  source verifier is unavailable, staging fails closed rather than trusting
  an unverified copy of the evidence.

## Private previews and generator readiness

Read-only presentation previews and private unsigned pipelines remain
available when provenance is not matched. They report the provenance status,
declarations, notice origin/digest and reason instead of claiming a qualified
release or presenting placeholder terms. A matched release/replay path with
legitimate staging authority is unchanged.

`GET /api/v1/desktop/preview?scenario=<name>` includes the same
`license_provenance` object. The Scenario-to-Desktop generator preview shows a
matched declaration and notice origin, or a visible blocker before signing or
public release. The safe action is to record one explicit publisher license
declaration in `.vrooli/service.json` (`service.license`) and commit the
scenario's own `LICENSE`; the UI does not offer or substitute license choices.
When signing is enabled for the build, the form states that generation remains
blocked until provenance matches.
