# Secrets Manager product requirements

## 🎯 Overview

**Purpose**

A person keeps logins and keys here, decides who can use them and reviews what happened. An agent can ask for a whole job before receiving a grant. The owner can end access even with the vault locked.

The scenario ID is `secrets-manager`. [The product name](name.txt) is shared by the web app and extension. Security Health owns scanning. Deployment Manager owns deployment planning and the tier manifest consumed by Scenario to Cloud.

## 🎯 Operational Targets

### 🔴 P0 – Must ship for viability

These are acceptance criteria. A checked box requires current verification. [The registry](requirements/index.json) maps each outcome to tests. A test file alone does not establish field readiness.

- [x] OT-P0-001 | Encrypted custody | Persist encrypted item fields, keep values out of ordinary reads and bind each strict reveal to a single action.
- [x] OT-P0-002 | Delegated use | Keep child grants within the parent scope, distinguish use from raw read and consume single-use grants once.
- [x] OT-P0-003 | Brokered requests | Reject wrong targets and cross-origin redirects, enforce the caller and redact credentials from results.
- [x] OT-P0-004 | First use | Open Home by default, show lock state, and provide direct routes to vault and request decisions.
- [x] OT-P0-005 | Sign in at the intended address | Check the active browser origin, document, revision and grant before filling. Reject use after revocation.
- [x] OT-P0-006 | Transfer and recovery | Use single-use export handles, preview imports and invalidate pre-restore capabilities after recovery activation.
- [x] OT-P0-007 | History | Detect altered audit records, deduplicate events and export metadata only.
- [x] OT-P0-008 | SSH signing | Sign through a scoped session without returning the private key.
- [x] OT-P0-009 | Owner proof | Require a configured passphrase in Strict, record denials and start private storage locked. The private owner can enroll and remove a verified platform passkey and use it for unlock or one exact job approval.
- [x] OT-P0-010 | One configurable authorization dial | Decide every permission through one policy whose mode is configurable, including a deliberate open mode that verifies no identity and grants everything for testing and until the product matures.
- [x] OT-P0-011 | Asking comes before any grant | Let an agent list every place needed for a job before it has access. Keep the agent’s words with the request. Require fresh proof in strict mode and issue one grant per approved place. Changing the list invalidates approval.
- [x] OT-P0-012 | Project credentials | Resolve the vault key from the shared authority or configured environment. Report project key status without copying values.
- [x] OT-P0-013 | Everyone out, and a lock that tells the truth | One action ends every grant and live session and works while the vault is locked; a locked vault still says how many asks wait and how many are inside, with no names.
- [x] OT-P0-014 | Always ends after 30 quiet days | Offer "Always" as the only open-ended duration, with no grant that lasts a hundred years. An Always grant lapses after 30 quiet days, and each protected use rolls the window forward so only a quiet grant reaches its end.
- [x] OT-P0-015 | Who can use it: one dial on every login | New logins are agent-permissive by default: an agent may use a login unless the owner protects it by choosing Only you. A protected login is told no such login exists. The dial also offers Some agents; a login that can act for you is never given to every agent, and turning a login back to Only you ends every agent grant on it.
- [x] OT-P0-016 | An ask is impossible to miss, and a locked vault tells the truth | Show "N at your door" with an answer action on every page, refreshed without a reload. While the vault is locked, show only how many are waiting and how many are inside, request no names, and still offer Send everyone out.
- [x] OT-P0-017 | Last night, played | Play the night as a story, not a clock: one step per thing that happened, two beats each, joinable on a long night, ending on "That was the night" with the counts, and waiting for you when less movement is set.
- [x] OT-P0-018 | Agents: who may open what | One view per agent, drawn only from real grants and asks: the logins it may open with their operations, what it is waiting for, a table of agents by login, and the rules in plain words.
- [x] OT-P0-019 | An agent is a planet | Runs come and go; an agent stays. Give an agent a stable principal derived from the signed facts its identity token carries (the tool and the project, its conversation), so later runs of the same tool on the same project are the same agent and what you allow outlives a single run. The owner lists the agents they have met, confirms the one name each keeps, and stops one to end every grant it holds.
- [x] OT-P0-020 | Checkup: what to put right | Find reused passwords and passwords unchanged for more than 365 days. When the operator supplies a local breach list, identify matches offline and distinguish unavailable checks from a completed check with no matches. Editing notes or other metadata must preserve password age. Use a keyed comparison for reuse and keep hashes out of responses. Require the vault unlocked and the reveal capability. Reach it from the app and the command line, name the logins it concerns, and open one.
- [x] OT-P0-021 | A card is only ever yours | Store a card (name on card, number, expiry, security code) as an encrypted item that acts for you. A card can never be given to an agent: creating one for agents is refused, its dial is fixed at Only you, it needs a number, and a login already shared with agents cannot become a card. Reveal a card's fields on demand and copy them.
- [x] OT-P0-022 | Find, from anywhere | Open Find from anywhere with "/" or Ctrl/Cmd-K. Typing narrows the results — a name that starts with the words first, then a name match, then a username or origin match — the arrow keys move, Enter acts (open a login or go to a page), and Escape closes. An empty query shows pages and recent logins, so Find is never blank.
- [x] OT-P0-023 | Home answers "does anyone need me" | The app opens on Home at the root address; the vault keeps its own address (/vault). A landing page that names how many agents are waiting, shows the waiting asks as the cards they are answered from, gives the counts, and, while the vault is locked, shows no names and does not read the asks.
- [x] OT-P0-024 | The extension's button tells the truth | The extension's toolbar button shows exactly one of the design's seven looks, settled by one order in which the first true fact wins: not the real site, can't reach Pherkad, locked, an agent in this tab, waiting, login here, nothing. The decision is a pure module, decided without a browser, and the background worker draws the result.
- [x] OT-P0-025 | Refuse a look-alike address | The extension flags an address that only resembles one you know — a known name buried in someone else's address, the same name with a different ending, swapped look-alike letters, or one changed letter on the same ending — while leaving the real site, its subdomains, unrelated sites and real sites that merely contain a known word alone. The rule is a pure module, decided without a browser.
- [x] OT-P0-026 | The extension's window: find, four tabs, and one ask | The window shows the site name, keep-open and lock, then Find, then This site, then the four tabs This site, Everything, Make and Agents. A login is one row that signs you in on a press, and a row copies the username, the password and the code, one press each, asking the local program for the password and the code one at a time for this one page. An ask hides Find and the tabs, so there is only one thing to answer. The decision is a pure module, decided without a browser, and the popup draws it.
- [x] OT-P0-027 | The picture shows the same facts as cards | Draw the design's picture from real data only: the star holds your own logins and keys as doors (rounded for a login, square for a key, wide for a card, folded for a note); the train holds the keys every agent may use; each agent is one planet whose doors are the logins it may open; and an agent that is asking raises a saucer naming the doors it wants. Invent no agent, door or ask. Decide it in a pure module, drawn without a renderer; show the planets on Home above the headline, and the star on Passwords, where doors that don't match the search fold away.
- [x] OT-P0-028 | The picture in 3D | Place the picture in space: every planet on a ring around the star, a planet's place fixed by who it is so the sky never shuffles, each door placed against its planet, one colour per agent, and a camera that turns to the planet you press. With less movement set on the device, nothing moves and cameras cut. The placement is a pure module drawn without a renderer, so the same scene can be drawn by any renderer.
- [x] OT-P0-029 | Checkup shows the workbench | Draw Checkup's picture, the workbench, from the vault's own findings only: a door for each login that shares a password (marked shares a password) and for each login whose password is old (marked old password), a login that is both shown once as the worse flaw, and no door and no leak claimed that Checkup did not find. Pressing a door opens that login.
- [x] OT-P0-030 | The Timeline shows the sky at that hour | Draw the Timeline replay's picture, the sky at that hour, from the night's own steps only: a planet for every agent that moved with each place fixed by who the agent is, the agent in the current step lit, its ship flying on the first beat and at the door on the second, a refusal turning it away, and how many visits were joined. Hold nothing the steps did not.
- [x] OT-P0-031 | Passers-by, with limits | Let ten passers-by drift past now and then, one at a time and about once a minute, on Home and behind every page. A passer-by never looks like an agent, a door or a saucer, never wears yellow, orange-red or the teal of the moving-on button, covers no label, makes no sound, and does not appear with less movement set. Pressing one shows plainly what it is and remembers it; the ones not yet met come first. A setting turns them off.
- [x] OT-P0-032 | The picture says what things mean | Draw the design's shapes from real data only: an agent not let in yet is a rocket, a stopped agent a grey planet, and a door on a planet is a mat (walks in) when it comes from a grant and a doorbell (asks first) when the agent is asking for that place right now — one mat when a place is both. These shapes appear in the plain picture and the 3D scene alike.
- [x] OT-P0-033 | Health | Report service health through the lifecycle endpoint.
- [x] OT-P0-034 | Operational logs | Redact credential material and bearer tokens from logs.
- [x] OT-P0-035 | Resource declarations | Resolve credential descriptors against the selected repository.
- [x] OT-P0-036 | Validation | Report validation outcomes for declared resource keys.
- [x] OT-P0-037 | Provisioning | Validate resource provisioning requests against declared authority fields.
- [x] OT-P0-038 | Command defaults | Preserve the credentials status default for automation.
- [x] OT-P0-039 | Request visibility | Allow an agent to read and wait on its own job. Conceal another principal’s request.
- [x] OT-P0-040 | Daily key limits | Enforce a configured maximum per outbound broker call against a shared UTC daily limit. Concurrent requests and recovery must preserve the cap.
- [x] OT-P0-041 | Job completion | Only the requester may report completion. Close job access, retain approved standing access and distinguish a report from independent verification.
- [x] OT-P0-042 | Activity on the picture | Count distinct active workers, light occupied doors and grow landmarks only from completed jobs.
- [x] OT-P0-043 | Interrupted save | Preserve committed items and history when a save is interrupted in an inventory of 1,000 logins.
- [x] OT-P0-044 | Account changes | Stage password rotation, verify sign-in independently, and check separate permissions before two-step setup or account closure.
- [x] OT-P0-045 | Environment import | Preview environment keys, reject ambiguous input and make commit retries safe.
- [x] OT-P0-046 | Private job reminders | Keep account details out of reminders, verify the delivery service receipt and open the selected job after authentication without approving it.
- [x] OT-P0-047 | New accounts and human decisions | Save an approved login before authorizing its use. Human steps must never mint a grant.
- [x] OT-P0-048 | Field release | Bind a fill to the reviewed item and return only the requested field or current sign-in code.

### 🟠 P1 – Should have post-launch

- [ ] Review the operator’s daily-use findings before committing post-launch changes.

### 🟢 P2 – Future / expansion

- [ ] No expansion target is committed. The current scope covers the web app, extension, CLI and private vault service.

## 🧱 Tech Direction Snapshot

**Preferred stack**

Use Go for the API, native host and CLI, React and TypeScript for the web app, PostgreSQL for the shared service and SQLite for a private vault.

The API owns decisions. A routed SQL store holds encrypted item fields, metadata, version history, requests, grants and audit events. The CLI, browser bridge and web app use the same authority. The project credential store owns host keys. A status check must never hydrate the web app with those values.

Strict mode requires a verified principal and enforces role and action checks. The operator may enable Open in Settings to exercise workflows with invented data. Anyone who can reach that service can then act as owner. The mode applies to the whole service. Encrypted storage still needs its key. A destination check must never silently send a credential to a different site.

## 🤝 Dependencies & Launch Plan

Run the scenario through the Vrooli lifecycle. Test with isolated credentials and a disposable database. Check the agent request, owner decision, protected use and revocation together. Verify the extension against a browser with native messaging installed. Record proof for each platform before claiming host isolation. Preserve stored findings through the owner transition.

## 🎨 UX & Branding

Use the v7 design for desktop, phone and the extension.

**Accessibility**

Keep a keyboard-accessible list alongside the picture. Draw agents, pending asks, active grants and findings from current records. When locked, show counts without account names. Reduced motion must leave every decision reachable.

## 📎 Appendix

**Acceptance and evidence**

[The handoff](../../.vrooli/work/secrets-manager-redesign/HANDOFF.md) defines field checks beyond the automated suite. A local test account cannot prove cross-account isolation. A simulated viewport cannot prove receipt on a phone. Real-login trials and the two-week daily-use check require the operator. Public distribution requires a name review.
