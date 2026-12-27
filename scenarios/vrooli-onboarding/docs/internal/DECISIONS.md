# Decisions

Settled positions with their tradeoffs and revisit triggers. Rationale is prose
on purpose — a decision recorded without its cost gets relitigated.

## Manifests and operator state are the only configuration authority

Onboarding internals, browser navigation, and any generated file are disposable.

**Tradeoff**: two files must be read and reconciled for every effective value,
instead of one. **Why it wins**: a single merged file would need onboarding to
author manifest content, which makes this app a code generator and makes
upgrades destructive.

## The write API is a field-scoped merge patch, not a document

`internal/operatorstate` loads, merges the patch, validates, and writes
atomically under a lock.

**Tradeoff**: more ceremony for callers than "PUT the document". **Why it
wins**: a partial writer performing a total write silently deletes every field it
does not model — including `trust_posture` and `core`, which govern the install's
security stance. Adding a missing struct field fixes one instance; patches remove
the class. **Revisit if**: the document becomes small and stable enough that every
writer can model all of it, which the roadmap makes unlikely.

## One writer, enforced structurally

A structural test asserts exactly one write site for the state file.

**Tradeoff**: a new legitimate writer costs a code review conversation. **Why it
wins**: that conversation is the point. Two authorities for one decision is how
resource enablement ended up split between operator state and the repository
service manifest.

## One setting says how an app runs

`apps.<name>.mode` is `always_on`, `when_needed` or `put_away`. What is kept
on is worked out from it and never stored. It replaced three settings: `enabled`,
`auto_restart` and the core set.

**Tradeoff**: "restart it, but do not count it as supervised" can no longer be
said. **Why it wins**: nobody could tell which of the three decided, and an app
could be supervised while it was told not to restart.

## One engine carries out every plan

A prepared selection and the library have their own planners and share admission,
journal, runner and the table of actions.

**Tradeoff**: a run record serves two kinds of plan, so it carries a source.
**Why it wins**: a yes to one exact plan, a retry that does nothing twice, and a
run that survives a restart are hard to get right. They are now right once.

## A yes does it

**Tradeoff**: onboarding becomes a mutating surface with real failure modes,
rather than a safe read-and-record tool. **Why it wins**: a choice that is only
written down leaves a person with nothing that works, and nobody remembers a second
command.

## Apply orders and reports; the control plane performs

Every action delegates to its owning control-plane handler.

**Tradeoff**: onboarding cannot fix a host problem it can clearly see. **Why it
wins**: the repository contract reserves host detection and remediation for the
control plane, and a private implementation in a scenario is exactly the drift
that contract exists to prevent.

## `Applied` and `Verified` are different states

An item can install cleanly and still fail its probe.

**Tradeoff**: two states to explain instead of one. **Why it wins**: collapsing
them makes validation an echo of apply rather than an independent gate, which is
where a tool on disk but not on `PATH` hides.

## Setup brings what is needed, and nothing else

What a chosen app can do without is not set up with it, and neither are the needs of
such a thing. The library, `handoff apply` and readiness follow the same rule.

**Tradeoff**: a person finds out later that an app could do more. The library says
so. **Why it wins**: one small app counted as a wish for 26 parts and 13 keys of
apps that nobody chose, and no new computer could ever be ready.

The digest of a handoff still covers everything that is shipped, because
scenario-to-cloud and Bridge compare that.

## Something optional never stops setup

A missing key that an app can live without is told, once, and nobody has to
acknowledge it.

**Tradeoff**: a person can finish without noticing it. **Why it wins**: a question
about everything that could be better teaches people to say yes without reading.
Until 25 December 2026 the exact list had to be acknowledged.

## Setup does not judge Vrooli's own source code

Readiness looked in the source code of every chosen app for the place that uses each
key, and stopped when it found none.

**Tradeoff**: a key that is declared and never used is asked for all the same. **Why
it wins**: a person cannot repair source code, a packaged Vrooli has none, and
looking took two minutes. It is a question for a test of the app.

## Whether a computer is set up is worked out, not clicked

It is looked at after every change and every key.

**Tradeoff**: one more look at everything after each change. **Why it wins**: the
screens, the terminal, Web Console and Bridge all end the same way, and nobody has to
remember a last step.

## Native secure storage is the local credential authority; unsupported targets fail closed

An unreachable native store never falls back to the encrypted file store.

**Tradeoff**: a host with a transiently wedged keyring cannot provision at all.
**Why it wins**: credentials split across two backends by session health are
worse than the degraded state `doctor` reports, because the split is invisible
until a value cannot be found.

## Onboarding integration binding remains deferred, and it creates nothing

**Tradeoff**: a deferred step remains until Onboarding supports an explicit
manifest-to-connection workflow. **Why it wins**: Integration Hub has a current
OpenRouter metadata pilot, but fabricating a binding for an unsupported or
unverified declaration would create state its consumer cannot honor. The Hub
and the onboarding step have separate owners; see
[concepts/INTEGRATIONS.md](../concepts/INTEGRATIONS.md).

## The desktop bundle is a separate install

A bundled app resolves state under its own app-data root, not the repository
document.

**Tradeoff**: configuring the desktop app does not configure a local tier-1
install on the same machine. **Why it wins**: a standalone app that writes into a
repository it may not own is worse. **Revisit if**: shared sign-in and entitlement
work needs one identity across tiers on a machine — that is an identity concern,
and it should not be solved by merging state documents.
