# Known problems

Only what is still true. A solved problem is deleted here; its test stays.

## Not proven yet

- **Native desktop setup.** Cepheus ran on an existing Linux installation.
  The Windows x64 runtime and API reached the first screens under Wine.
  The installer reported a running copy in a clean Wine session. Check the
  installer and desktop shell on Windows itself. macOS needs its own run.
  See the [presentation matrix](../reference/presentation-capability-matrix.md).
- **A real server far away.** Moving and joining were tried between two private
  homes on one computer, with a stand-in for Bridge.
- **A restart in the middle of a change.** A test ends the API while the engine
  works and the engine finishes. A restart by the real lifecycle was not tried.

## Limits

- **The standalone desktop download can inspect a computer.** The current
  [bundle](../operations/DEPLOYMENT.md#first-visit-without-a-checkout) includes
  only Onboarding in its app catalog. A new computer still needs a verified
  platform installation for local work or an approved Bridge enrollment to
  receive jobs. Zero available suggestions is a valid partial result.

- **An agent that Vrooli did not start counts as the person.** An agent is known
  by the identity that Vrooli gave it. A program that runs as the same user of
  this computer, without one, cannot be told from a person in a terminal. That
  goes for joined computers too.
- **What a shared part keeps cannot be deleted here.** Taking a part away leaves
  its data where it is, and a wish to delete it too is refused.
- **An app that keeps things in a shared part cannot move** to another computer.
- **Connections to other services are not made here.** Their declarations are read
  and shown; see [Integrations](../concepts/INTEGRATIONS.md).

## Leftovers

- `operator-state.json` still knows fields that nobody writes any more: drafts,
  the old setup session, the active profile and the acknowledged gaps. They
  belong to `internal/operatorstate`, which reads old files with them.
