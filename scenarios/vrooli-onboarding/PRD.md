# Product Requirements Document (PRD)

People see this product as **Cepheus**. Its id stays `vrooli-onboarding`.

## 🎯 Overview
- **Purpose**: One download puts Vrooli on any computer, gets a first result, and then looks after the apps there.
- **Primary users/verticals**: Someone who has never seen Vrooli; the same person every day after; agents, Portal and other scenarios that need the list of apps or want to change it.
- **Deployment surfaces**: Web UI, desktop app, terminal, API. All of them use the same list and the same plans.
- **Value promise**: From download to a first finished job in ten minutes, without a terminal, and never a question whose answer Vrooli could have found itself.
- **The number to watch**: Minutes from download to the first finished job, and the share of people who get there, on each kind of computer.

## 🎯 Operational Targets

### 🔴 P0 – Must ship for viability
- [ ] OT-P0-001 | True answers | The system shall say "ready" only after a check that ran and passed, and one unreadable file shall cost one row and never the whole answer.
- [ ] OT-P0-002 | One list | The system shall answer with every app and engine on a computer, with its state, within one second at 138 apps, from what the apps already declare. No app shall have to add or change anything.
- [ ] OT-P0-003 | One setting for how an app runs | Every app shall have one mode: always on, when needed, or put away. The control plane shall enforce it also when this product is closed.
- [ ] OT-P0-004 | One writer | Every wish of a person shall be written through the operator-state service, as a patch of the fields it names, and no other field shall change.
- [ ] OT-P0-005 | Plan, then yes | Every change shall first be shown as an exact plan with what it brings, what is lost and what is in the way. A yes shall be good for that plan only. One failure shall stay one failure.
- [ ] OT-P0-006 | Sleep and wake | An app that sleeps shall open within ten seconds from any door, engines shall sleep when no app needs them, and a job shall wake its app at its hour.
- [ ] OT-P0-007 | The house | Every app shall have a room made from its name, tags and description. A room shall keep its place. Every action shall also work without the picture: in the list, by keyboard and by screen reader.
- [ ] OT-P0-008 | Any size | Every screen shall hold at 6, 100 and 500 apps, on a phone and on a computer.
- [ ] OT-P0-009 | Get more | The library shall join what is on this computer with the signed list from vrooli.com by app id, shall open without internet, and shall refuse a list or package that was altered.
- [ ] OT-P0-010 | Safe updates | An added app shall survive a Vrooli update. An update that breaks an app shall go back by itself. An app a person changed shall never be overwritten.
- [ ] OT-P0-011 | The paragraph | One description of a setup shall serve the first day, the house rules, the terminal and agents, and shall give the same setup from all of them.
- [ ] OT-P0-012 | The first job | A first job shall run on a copy, show its work, and offer keep and undo.
- [ ] OT-P0-013 | Keep keys private | A key shall go from the person to the credential authority and stay out of logs, addresses, settings, browser storage and ordinary responses. Showing one stored value requires a verified person with permission to make changes and explicit confirmation for that key.
- [ ] OT-P0-014 | The right computer | Every answer shall carry the computer it came from, and an answer from another computer shall be refused.

### 🟠 P1 – Should have post-launch
- [ ] OT-P1-001 | Other computers | After verified enrollment, each screen should work within the permissions both computers allow. Reconnecting should preserve the approved limits. Changes should wait while the computer sleeps, for up to seven days.
- [ ] OT-P1-002 | Recovery | The product should say a computer is safe only after a practice restore has worked.
- [ ] OT-P1-003 | A clean way out | Leaving should list what goes, what is put back and what stays, and should offer to undo only what can be undone.
- [ ] OT-P1-004 | Worlds | A person should be able to choose a house and a place, try any of them at once, and open all of them by supporting Vrooli once.
- [ ] OT-P1-005 | Room for more | When something needs AI, or a part is larger than the computer, the free ways should be listed first.
- [ ] OT-P1-006 | Moving an app | An app should move to another computer with its data, and the old copy should stay until the new one has answered.

### 🟢 P2 – Future / expansion
- [ ] OT-P2-001 | Copy a setup | A person may hand a setup to someone else. It holds apps and rules, never keys.
- [ ] OT-P2-002 | From one app to all of Vrooli | A single app may grow into a full Vrooli with its data.

## 🧱 Tech Direction Snapshot
- Preferred stacks: Go for the API and the terminal; React, TypeScript and Vite for the screens, with the shared component library; `@vrooli/house-world` for the picture.
- Data + storage expectations: No database. Wishes live in operator state. What is running and last opened live in the control plane's record. Rooms' places and the chosen world live in one small file here that can be lost without harm.
- Integration strategy: This product decides and explains. The control plane starts, stops, wakes, installs and removes. Portal shows the same library in its own style.
- Non-goals: Holding keys (Secrets Manager). Joining computers (Vrooli Bridge). Renting (Compute Manager). Repairs (Autoheal). Watching agents. Any field an app would have to fill in for this product.

## 🤝 Dependencies & Launch Plan
- Required resources: none.
- Scenario dependencies: secrets-manager for keys, vrooli-autoheal for repairs. Both are looked up and may be absent; the screen then says so. Vrooli Bridge, System Monitor, Data Backup Manager and Agent Manager add their part when they are there.
- Operational risks: signing certificates for Windows and Mac depend on other companies; a graphics chip that was never tried; a wrong mode after moving old settings over.
- Launch sequencing: true answers; one list and one setting; sleep and wake; the house; get more; the first ten minutes; other computers; support, and the old screens go.

## 🎨 UX & Branding
- Look & feel: A house at night with its front open. Lit rooms are on, dim rooms sleep. Warm, playful, exact.
- Accessibility: WCAG 2.1 AA. State is always also in words. Less motion gives still pictures. No graphics chip gives a flat drawing with the same rooms to press.
- Voice & messaging: Few, short, plain words, for a person who has never seen Vrooli. No technical nouns on a screen. "Support", never "donate". Nothing is asked while something needs the person.
- Branding hooks: The constellation Cepheus. The name is read from one place, because a trademark check is still owed.

## 📎 Appendix
- **How it is meant to look and read**: [`docs/SCREENS.md`](docs/SCREENS.md)
- **How it works**: [`DESIGN.md`](DESIGN.md), [`docs/concepts/ARCHITECTURE.md`](docs/concepts/ARCHITECTURE.md)
- **UX contract**: [`experience/`](experience/)
- **Settings**: [`/docs/configuration/`](../../docs/configuration/), [`/.vrooli/schemas/operator-state.schema.json`](../../.vrooli/schemas/operator-state.schema.json)
- Checkboxes are set by requirement sync from passing evidence, never by hand.
