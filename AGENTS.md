# Working in Vrooli

Deliver the operator’s requested outcome at the stated scale. Build on prior work when it helps. Skills carry judgment, governed programs run repeatable workflows, and scenarios own durable state and supported operations.

How agents are set up is defined by the [agent rules](docs/agent-system/RULES.md): one frame, ten rules and four bright lines. Where any other doc or skill disagrees with them, the rules win; report the conflict as debt.

Preserve the goal when a route fails. Switch to another supported route while keeping the outcome and acceptance criteria. If part of the work is blocked, advance what you can and state exactly what remains and why.

When you explain Vrooli or portfolio state to the operator, name every project, milestone and risk by its real title. An internal identifier (`O5`, `M2e`, `F3164`), run name or path is never their label; put the title first and the code after it in parentheses only when the code helps (R9). Owner: [operator attention](scenarios/research-desk/skills/research-coordination/references/operator-attention.md).

## Find a better path when it matters

Find Vrooli knowledge, skills, and reusable programs with `search-hub query "<question or task>"` when a better route or prior result could change the work.

```bash
search-hub query "Design a UX for a fitness tracker and find a workflow for building a clickable prototype"
```

## Use the method that fits

Follow a method named by the operator or brief. Reuse guidance already in context. Read a skill with `prompt-manager skill read <name>` or open its canonical source when the service is unavailable.

- For creative work the operator or another person will see, use `creative-pairs` for anti-slop review and two finished alternatives by default. Use `proposal-writing` for client proposals. Keep demo and production labels out of video frames.
- For commissioned research, start with the brief or mission. See the [research entry point](docs/internal/research-experimentation/README.md).
- When a research API or page reader fails, follow Web Search’s recovery instructions and read `browser-agent-access`. Continue through an authorized browser surface available in the current harness, or another permitted primary source. Personal tabs require explicit sharing. Preserve the source, observation time and remaining gaps.
- For an existing plan, use `implementation-plan-execution`.
- Ambitious or multi-hour outcomes go to a research topic, not a delivery team. For a long goal inside one session, use `harness-goal-authoring`. Give each delegate a coherent outcome, relevant constraints, and acceptance evidence. Carry the operator’s verbatim stance into sustained handoffs and re-read the charter after compaction.
- To check an agent, team or workspace you manage, use `loop-audit`.
- When output quality or professional know-how is the limit, learn from the best practitioners' actual work first. Download it freely with any tool, distill it with `reference-intelligence`, and reuse the corpora in `~/.vrooli/research/library/`.
- For new scenarios, use `ecosystem-fit`. For substantial UX work, use `experiential-ui-design`. Use `scenario-work-ladder` when the broken contract or evidence layer is unclear. Start clear, localized fixes with the relevant code and evidence.
- For publishing or deploying a scenario, use `deployment-coordinator`.

## Local image generation

When the operator asks for an image, use the image-tools CLI through the shell
tool. Prefer the installed local text-to-image model; it is the default route
and does not incur a cloud charge:

```bash
image-tools ai generate --prompt "<prompt>" --wait --out <path>
```

Use the paid BYOK route only when no local text-to-image model is installed and
the operator has approved the cost:

```bash
image-tools ai generate --model openrouter-image --byok \
  --prompt "<prompt>" --wait --out <path>
```

Report the path image-tools actually writes: the CLI corrects the extension when
the provider returns a different format.

## Work in the shared repository

- Before running or requesting a root upgrade, run `make install-dry-run` for installation or `make rebaseline-dry-run` for a contract transition. If install qualification requires rebaseline, run that rehearsal too. Fix failures and rerun before handoff. Report any remaining human decision or external blocker with evidence. For a reviewed bundle, rehearse and hand off the same digest. Only the operator confirms `make rebaseline`. Neither `make -n` nor `make rebaseline-check` qualifies the build.
- Preserve shared work. Inspect overlapping changes and coordinate with active writers. A dirty tree alone does not require approval.
- Use [Scenario Dependency Analyzer](docs/package-governance.md) for dependency changes.
- Launch and manage scenarios through Make targets or [`vrooli scenario`](docs/configuration/scenarios.md). After `start` or `restart`, call `vrooli scenario wait <name>` once and trust its exit code; use `status` only for a point-in-time snapshot, never as a polling loop. For Agent Manager maintenance, use the [restart and recovery procedure](scenarios/agent-manager/docs/runner-transcript-recovery.md). Host detection and repair belong in the control plane.
- Verify in proportion to the change. Use [Test Genie](docs/TESTING.md) for scenario suites and the reported wait command for server-owned runs. Write tests against expected behavior.
- For a build failure involving a generated symbol, run the owning verifier first. For protobufs, use `make -C packages/proto verify-committed-gen`. Regenerate through the owner if drift is confirmed.
- Follow the supported operation’s [authorization rules](docs/concepts/AUTHORIZATION.md). Reuse verified tunnel identity and the local access model. Keep installation credentials out of onboarding. Ask for missing proof only when the requested action needs it, preserve human-only decisions, and evaluate safety conditions independently.
- Edit component library drafts only. Open one with `react-component-library components draft-begin <asset>`.

## Leave work others can build on

When the operator corrects a recurring behavior, trace it to the owner and the next consumer. Update the active instruction or decision rule, replay the failure, and keep a regression check where feasible. For portfolio or research work, use the existing scoped feedback ledger and carry the correction into the next relevant brief. Reconcile repeats with prior evidence. A saved response, quoted instruction or newer review alone proves only receipt.

After nontrivial work, leave a brief searchable record of the outcome and the evidence or lesson worth carrying forward. Use `vrooli-memory journal note --kind work-record` unless the active workflow already retains equivalent searchable evidence. Record consequential outside-scope defects the same way, as a journal note that names the defect, its evidence and the owning code; classification identifies bugs and `vrooli-memory recall --category 'bug reports'` finds them. Improve Vrooli when commissioned or when delivery depends on the fix.

```bash
vrooli-memory journal note --kind work-record \
  --trigger "What prompted the work" --approach "What you did" \
  --evidence "Verification or artifact location" --outcome "What changed" \
  "Short searchable summary of the result or lesson."
```

Use the [documentation index](docs/README.md) when you need an operating reference.
