# Goals in the current conversation

The operator selected [Activity in Web Studio](http://localhost:20420/preview-view.html?path=/preview/managed-goals--presentation/activity.html). The live drawer separates decisions, the editable objective and linked sessions. The earlier composer study below covers starting a goal.

## What the user sees

The [More drawer](http://localhost:20420/preview-view.html?path=/preview/goals-in-the-current-conversation--goal-v4/goals.html%23more) keeps one entry beside History. It reads **New goal**, **Use draft as goal** or **Goal details**. Keep the entry visible during pursuit. Full Compose includes Goal in its existing tools row. When the session supports a single method, both entry points go straight to goal composition. Tap Goal again to return to a normal message. Only sessions supporting both methods show a choice. The [method picker](http://localhost:20420/preview-view.html?path=/preview/goals-in-the-current-conversation--goal-v4/goals.html%23create) shows Built-in and Managed vertically in a bottom sheet on phones and a dialog on larger screens. Highlight Goal after selection and preserve the text if the user switches back to a message.

An active goal adds one button immediately before the title. A play circle means running, a pause circle means paused and a warning triangle means stalled. Include the state in the accessible name. Hide the button when pursuit ends. The button opens [Goal details](http://localhost:20420/preview-view.html?path=/preview/goals-in-the-current-conversation--goal-v4/goals.html%23details) in a full-page drawer. Keep the [full objective](http://localhost:20420/preview-view.html?path=/preview/goals-in-the-current-conversation--goal-v4/goals.html%23long), verified outcomes, pending checks, manager decisions and actions here. Leave the ordinary transcript and composer at their original size.

## Managing a goal

Activity uses the Messages timeline. Delivery receipts and token counts expand in place. A stalled goal has one continuation action. Open **More actions** to stop pursuit.

On **Objective**, edit the message, add or remove checklist items and record progress. Save the changes to include them in the next permitted follow-up. Checking items records the operator’s progress separately from final review. **Goal settings** controls the maximum automatic follow-ups (1–1,000), compaction threshold (1–100%), standing guidance and a reference URL. Web Console passes a link as text and never downloads its contents. Saving edits during a turn does not type into the terminal. An edit during compaction replaces the queued message before it goes out.

On **Sessions**, linked work and future rules appear separately. Choose **Add rule**, choose one condition, an action, a local harness and optional model and task brief. Save each rule. Up to 16 rules can be stored, with one enabled per condition. Each rule can fire once. Remove a used rule and add another to rearm it. Up to 32 decisions to branch are retained per goal.

The next follow-up teaches the agent to report a technical issue on a separate line just before its final status. For example:

```text
GOAL-BLOCKER: conflict - Coordinate playback changes with the current UI owner.
GOAL-STATUS: continue - Finish the independent research.
```

The other categories are `tool`, `service` and `verification`. Ordinary mentions, tool output and partial responses do not trigger rules. A fully blocked goal requires a human decision. Automatic launches require an eligible continuation. Permission and payment decisions still belong to the owner. A local human owner must configure the rule on their own live persistent UI terminal. The launch path rechecks ownership, local model eligibility and the parent policy.

- **Suggest** waits for the owner to start or dismiss a bounded task.
- **Start a separate session** assigns the blocker to a new conversation. Review its result there. The main goal can continue independently.
- **Hand off remaining work** pauses the original controller and starts a managed goal in the new session. The follow-up count carries over. Automatic branching rules stay in the original session. The worker confirms the initial prompt through native history before continuing.

Both sessions share the existing group or a newly created one. A failed or interrupted launch requires review. No retry automatically creates a second session.

The session API accepts revision-checked `edit` (objective and checklist), `configure` (settings including the rules list), `branch` and `dismiss` (linkId). Settings apply to managed goals only.

## Controller ownership

1. Web Console resolves the live owner, conversation, thread, active turn and capabilities. Web Console persists the current controller, conversation binding, delivery intent and revision together in its session database. Scope mutation to the verified owner. A session selected in another tab cannot become the target.
2. Derive available controllers from the adapter's abilities. Native requires install, status readback and lifecycle controls. Managed requires reliable turn settlement, output, and sending one follow-up into that same thread. Offer managed even with native capability. When neither is available, explain the missing capability and leave the chat alone.
3. Use the existing SetNativeGoal expected-owner and thread checks for native delivery. Reconcile ambiguous writes before retry. For managed delivery, Agent Manager evaluates settled replies through the same verdict and continuation policy as its programmatic goal loop. Web Console owns the wake timer and sends the resulting prompt into the active conversation. Do not create a second terminal or inject a new prompt while a user turn is in flight.
4. Persist each verdict before acting. Key continuation to goal revision and settled turn ID. Recheck the binding and lifecycle on every wake. A changed thread, detached owner or missing receipt pauses pursuit. Pause and stop invalidate stale timers. A native failure needs readback before any controller switch.
5. Keep research deadlines and evidence checks as policies supplied by the commissioning owner. A general chat should not require a research packet. A completion claim with unmet checks stays open.

## Session API

Read `GET /api/v1/sessions/{id}/goal` for capabilities, the current revision and the latest goal. Post JSON to the same URL with that revision. A stale revision returns HTTP 409. Refresh before submitting another action.

```json
{"action":"start","revision":0,"mode":"managed","objective":"Reproduce the reconnect issue and verify the fix."}
```

- `start` accepts `builtin` or `managed` on an idle, supported conversation. Native Codex goals use the app server or verified terminal commands. Managed delivery supports Codex, Claude and OpenCode when an attached thread and idle composer can be confirmed.
- `pause` and `stop` prevent future managed submissions. The current turn can finish. Native stop pauses Codex and retires local tracking, preserving the provider's history.
- `resume` continues observation after a managed pause. Resuming a stalled managed goal can submit the objective again. Check the transcript first.
- When `canTrack` is true, OpenCode has a newer user message after either a legacy delivery stall or two replies without a clear verdict. Choose **Resume from reply** (`track`) to adopt the latest turn. This action never types into the terminal. The worker can send subsequent follow-ups after the turn finishes.
- `guide` includes a `message` and submits the guidance with the objective. A success claim waits for human review. `complete` records that review on a stalled managed goal. Expanding the reported result shows the agent's reply.
- The background worker waits for startup recovery, then checks active records every four seconds. The latest 100 decisions are retained for the current goal. Starting a subsequent goal replaces that record. The original messages remain in the conversation.

The local Agent Manager decision endpoint accepts observations only and launches no run. Its default continuation limit is 40. For a live rollout, update Agent Manager before Web Console. No model call is required to test the decision route.

## Starting on a phone

When a goal is submitted, the editor releases keyboard focus so the terminal
can show its prompt. A new OpenCode session has no native turn history yet.
Web Console allows up to four seconds for the welcome screen to settle and
checks the original session, input revision and empty composer again. If
the keyboard still hides the prompt, expand the terminal and retry. A
rejected submission preserves the editor draft.

## OpenCode display refreshes

When a connected terminal keeps repainting, Web Console checks native idle
status and the empty composer twice. A stable completed reply or confirmed
credit refusal can settle even during redraws. If only the display check
remains uncertain, a manual send offers a one-time confirmation. Cancel
leaves the message unsent. Approval applies to the same goal revision,
pane, thread, input revision and reply. New activity, a draft, pending
tools or missing required usage still prevent delivery. Automatic follow-ups
never grant themselves this override.

## Managed follow-ups

Read the current defaults with `agent-manager settings orchestration get --json`.
At 35% of the context window by default, the worker requests a summary before
a follow-up. The decision uses the latest parent request including cache reads.
A turn can still grow during execution. The threshold applies between turns.

OpenCode needs the matching reply and summary. Persistent Codex and Claude
terminals need a bound transcript, usage and capacity, a quiet composer and
fresh compaction evidence. Codex app-server and built-in goals retain native
compaction. Unknown capacity disables percentage triggers. The decision
history shows the measured fraction when available. The post-summary message
restores the objective, explicit steering and the latest result.

For follow-ups in an existing OpenCode thread, the worker counts a turn only
after it sees a newer native user message matching the prompt digest in the
same conversation. If the message remains unconfirmed after 20 seconds, the
goal stalls. The worker checks for a late submission for two minutes from
the attempt. Opening the goal later also checks for the matching message.
A paused or stopped goal stays that way.

If a paste remains in the composer, inspect the draft and the last submitted
message before pressing Enter. The worker never retries an ambiguous paste.

## Recovery after a provider interruption

A completed OpenCode summary can outlive an interrupted delivery. Before
requesting another summary, Web Console reads the newest native messages in
the bound conversation. It reuses a completed, nonempty summary only when
the latest assistant reply still matches. A later failed compaction can
coexist with that valid summary. New input still cancels delivery.

An OpenCode V2 assistant error with provider quota status 402 can have an
empty body in Messages. The watcher retains the provider identifier from the
structured error until a new turn clears it. It never infers a credit balance
from ordinary transcript text. New failures use the **Agent interrupted**
notification preference. Reattaching to an old error does not send a new alert.

Open **View options** in the affected session as its verified owner. For a
direct OpenRouter account the sheet links to OpenRouter billing. Other
eligible sources and Vrooli credit offers use the existing continuation
catalog. A provider may reserve credits for active requests, so waiting and
retrying manually can also work. Detection alone never purchases credits,
enables automatic backup or changes the provider.

## Regression checks

With Agent Manager running at the default threshold and OpenCode installed,
run the following from `scenarios/web-console/api`. The fixture uses a local
model stub and isolated tmux sessions. It checks the first submission on a
44-column welcome screen, then the separate 51-column reattachment and
restored follow-up after a verified summary.

```sh
WC_TEST_GOAL_DECISION_URL=http://localhost:18800 go test -tags integration . -run '^TestGoalOpenCodeMobile(FirstTurn|Reattach)$' -count=3
```

Exercise native and managed choices on the same capable harness, a managed-only harness, and an unsupported session. Repeat on interactive and programmatic transports where available. Verify one conversation ID, one active controller, one follow-up per settled turn, no duplicate on reconnect, and no further messages after pause or stop. Race two tabs, user steering, a stale timer and a controller restart. Verify evidence links and keyboard focus at desktop and phone widths.

## Failed OpenCode summaries

A native automatic compaction can interrupt a tool loop before any assistant
verdict is written. OpenCode may append both failed and successful idle rows.
For an idle session with an empty composer, Web Console checks the native
tail for the failed automatic summary and its exact tool step. It checks the
goal submission and continuation policy before requesting a replacement
and restoring the objective. A newer user or assistant row breaks the match.

For a managed summary, only a confirmed failure permits one automatic
replacement. Timeouts and ambiguous requests require review. A completed
nonempty summary for the same step is reusable. OpenCode runs summaries
in the background, so a quiet terminal can accompany a pending request.

When OpenCode explicitly reports that a summary exhausted its output
allowance, an elective summary can be deferred. The session must be idle
with matched usage and at least half the window free after counting each
follow-up byte as one token. Continue can reuse that failure receipt for the
same reply and sequence. Delivery still requires the usual input checks
and native receipt. Interrupted automatic compactions never qualify.
Otherwise a failed replacement stalls for review. Check the summary
model's output allowance, including reasoning, and provider availability.
