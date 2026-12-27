# Known problems

Only what is still true. A solved problem is deleted here; its test stays.

## Not proven yet

- **The new version has not run on a real computer.** It was tried with temporary
  homes and read-only copies of the real records. The first real run comes with
  the next shared install.
- **macOS and Windows.** Nothing of this app was tried there. The
  [presentation matrix](../reference/presentation-capability-matrix.md) says
  which kinds of session were measured.
- **A real server far away.** Moving and joining were tried between two private
  homes on one computer, with a stand-in for Bridge.
- **A restart in the middle of a change.** A test ends the API while the engine
  works and the engine finishes. A restart by the real lifecycle was not tried.

## Limits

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
