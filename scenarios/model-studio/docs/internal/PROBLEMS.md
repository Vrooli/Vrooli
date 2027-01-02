# Known problems

- Job progress is streamed from the ledger, but the studio does not yet keep a
  historical progress archive beyond the bounded ledger record.
- Worker placement is shared-root only: it needs one coherent filesystem and
  clock domain. It is not a distributed scheduler with consensus.
- Image adapter import is delegated and visible, but readiness still requires an
  attended image-tools execution proof; the studio never flips it.
- The dashboard has no authentication because it is loopback-only; do not bind
  it to a public interface.
- The scenario's full test-genie documentation and evidence phases are still
  being closed; API, unit, quality, security, and business checks pass.
