# Integration contracts

## What callers can rely on

Keep the scenario ID, CLI and `image-tools://` reference scheme stable. The UI uses port 20005. Resolve the API through Vrooli. The caller's installation, identity, declared use and request all participate in a decision.

## Dependency Inventory

| Need | Contract |
|---|---|
| Discover inputs | `image-tools tools list --json` and [tool list](../reference/tools.md) |
| Send file bytes | [CLI](../reference/cli-commands.md) or [HTTP](../reference/api-endpoints.md) with a multipart body |
| Reopen an edit | [Steps](../reference/steps.md) with a base revision |
| Find a result | Persist a job ID and link to `/activity` |
| Find text and boxes | Read OCR data with the dimensions of the analyzed image |
| Compare images | Use the diff endpoint and inspect the returned metrics |
| Decide on sale | Declare the intended use. Check obligations again for [Send out](../reference/permissions.md) |
| Prepare a 3D scene | Use [layered photography](../reference/layered-photography.md). Device Studio owns consumption |

## Vrooli Resources

The local image path needs the SQLite catalog, managed files and a reachable API. An optional OpenRouter resource supports paid roles. A selected role describes the task. It grants no permission to transmit a photo or charge a key.

## Scenario Dependencies

[Service configuration](../../.vrooli/service.json) declares Device Studio for importing reviewed scenes and AI Gateway for optional cloud access. Local Photos and ordinary edits remain available when either is down.

Callers include Brand Manager and Graphics Studio for new work, Device Studio for prepared images, Personal Planner for Activity links, and Storage Manager for inventory. Preserve their references across a migration. Use the caller suite below to see the actual request each one makes.

## Third-Party Services

A linked Immich library needs the owner's configured source. A Google Photos download is read locally. A model installation may require an external artifact host. Show the transfer and expected space before acquisition. Verify the stored artifact against available catalog checksums.

## Failure Modes

| Observation | Caller action |
|---|---|
| A submission timed out | Read the stored job first. For a retryable submission reuse its operation ID and identical inputs. |
| A tool requires a missing model | Show the prerequisite. Offer an installed alternative when compatible. |
| Intended use is refused | Show the decision and any permitted change. Changing the audience requires a new decision. |
| A revision changed elsewhere | Reopen its latest state before reapplying edits. Preserve the other person's work. |
| The scene service is down | Retain the reviewed preparation. Retry the handoff when Device Studio is available. |

## Cross-References

[The caller suite](../../api/outside_callers_test.go) starts a disposable service. [The client driver](../../scripts/check_caller_commands.py) exercises real integration points. A valid refusal demonstrates the route and explanation. It gives no evidence that a disabled provider can render.

Run `make -C scenarios/image-tools access-check`. Change a caller and its assertion together.
