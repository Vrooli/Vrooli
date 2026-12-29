# Screens

What every screen must do, and what it may say. The list in code is `ui/src/screens.tsx`: a new screen is one line there. The contract that can be checked is [experience/](../experience/README.md). How it should look is in [DESIGN.md](../DESIGN.md).

## Everywhere
| Rule | How |
|---|---|
| Every screen has an address | Back, a reload and a shared link lead to the same place. `?target=<computer>` names another computer and stays while you move |
| The title gets the focus | After moving to a new screen, including a different field. Opening a shared part keeps the list in place. Choice menus support arrow keys, Home, End and Escape |
| Nothing is guessed | Memory nobody measured, an unknown time and a site that does not answer are left out, or said |
| State is also in words | Never only a colour or a light |
| Harmless changes go straight through | With undo for 12 seconds |
| Other changes show the plan first | Review warnings, blockers, missing copies, irreversible changes and downloads of 500 MiB or more. Always review changes to the computer, removing an app or going back a version, and installing, turning off or removing a shared part. |
| Without the picture | A flat illustration works without WebGL. If the package fails to load, the list and text choices still lead through setup and the first result |
| Where you may only look | Every control is off, also those for other computers, and the top of the screen says why, once. At this computer it also says how to go on: "To change something, open (the product's name) on the computer itself or through your own address." A refusal is shown in the words of who refused |

## Home
| Address | Must do | May say |
|---|---|---|
| `/` | Group alerts by cause. On the local desktop, show the whole library when it fits. For larger libraries show recent apps first and link to all apps. [Home](../ui/src/components/home/Home.tsx) defines both limits. | "All quiet." "One thing for you." |
| `/needs/:id` | What stopped, who waits, what mends it with the best first, and later. When the only thing to do is on another page, Home leads straight there | "Records stopped." "All good again." |

## First day
| Address | Must do | May say |
|---|---|---|
| `/welcome` | One button, and what it looks at. `/` leads here while nothing was ever set up | "Put this computer to work." |
| `/welcome/look` | Report what was measured and identify checks that could not finish. Show the machine beside the house only when a graphics card was found | "Plenty of room." only with at least 16 GB free |
| `/welcome/want` | Offer the tasks returned by [ListWants](../ui/src/components/first/Wants.tsx). On desktop, separate unavailable tasks from selectable ones and let the person inspect or defer them. Distinguish a known empty list from an unconfirmed list. Keep the choices, explanations and next step together on narrow screens. | "A cabin. Apps sleep when you’re done with them." |
| `/welcome/plan` | Name the apps, which stay on and the `first_day` rules. Marked choices are editable. Show known download sizes and flag tools or shared parts whose size is unknown. Omit “Nothing to pay” when an available helper can add to a bill (`costs_extra`). Choose the helper on the job page. A retry checks what actually started. Nothing runs until the person approves this plan. | "Aquila and Pan move in." |
| `/welcome/ways` | Three clear ways without making the small default harder to find: apps on demand (recommended small setup, continues the first day), Windows connection, and full local or developer Vrooli, plus a quiet link to Advanced setup. Quietly reachable from the welcome screen; no house navigation appears yet. | "Choose how Vrooli runs." "Recommended" |
| `/welcome/ways/windows` | The same measured Windows connection screen as House rules, with its way back here and no house navigation yet. | "Windows connection." |
| `/welcome/ways/full` | The same full local or developer setup screen as House rules, with its way back here and no house navigation yet. | "Full local Vrooli." |
| `/welcome/ways/advanced` | The same optional Advanced setup catalog as House rules, reached from Ways to run Vrooli, with no house navigation yet. The small setup stays the default; nothing changes without review and confirmation. See [Advanced setup](concepts/ADVANCED_SETUP.md). | "Advanced setup." |
| `/` later | Count unfinished setup with the other items that need attention. Offer to resume it. A lone app that sleeps gets a cabin and a way to grow. | "Something was not finished" "Pan, on its own." |

When required installation files are missing, name the affected list and tell the person how to restore the files. Offer **Check again**. Leave out Skip and the next step until that read succeeds. At the front door this retries both the app list and the setup check.

The steps before the yes have no places to go to, because there is no house yet.

## Jobs
| Address | Must do | May say |
|---|---|---|
| `/app/:id/job` | Show the project and job as a sentence. Reports need no agent. For a fix show the helper’s cost before Start and require an explicit choice of a metered helper. A blocker explains what to do next. Links to a key or sign-in are available when the service offers them | "It works in a copy of the project." |
| `/jobs/:id` | The work, line by line, and stop. Then what came of it: each file with its changes, keep, throw away, undo | "3 broke. 3 fixed." counted by the project's own tests |
| `/jobs/:id/again` | After keeping the work or finding nothing, show the same choices, time and cost per run. Recheck availability before saving the schedule | "It only runs while this computer is on and awake." |

An app without a ready-made job never mentions one.

## Apps
| Address | Must do | May say |
|---|---|---|
| `/apps` | Show search when the total number of entries exceeds `DOZEN`. Include helper apps, the attic, remaining copies, unreadable entries and protected apps. When the personal apps exceed `MANY`, group by kind and offer state filters and tidying. See [list thresholds](../ui/src/lib/apps.ts) and [filtering](../ui/src/components/apps/YourApps.tsx). | "Always on", "When needed", "Put away" |
| `/apps/more` | Search by what an app does, kinds, a switch for unfinished ones and the date of an old list. Show existing matches three at a time and keep earlier pages visible if the next one fails | "You have this." "vrooli.com does not answer." |
| `/app/:id`, here | Open, how it runs, what it uses, who needs it, restart. Under More: origin, version, logs (only where there are some), another room, go back, reset saved data, remove. Reset keeps a copy by default; deleting everything needs a separate checkbox and then the reviewed plan. Older copies of what was made with it, each with its date, its size, why it was kept, a way to put back that copy after review, and one button that deletes that copy after a question that names its day and size. Where it lies, with a button that copies the folder, only for a person who may change that computer | "Asleep, opened yesterday" |
| `/app/:id`, not here | Where it came from, what comes along, size, what it asks for, then add. One that was removed and left copies says "Bring back", with those copies below. If it is too big: the part that is, and the free ways first. If this version failed here before: "Try it again", a quiet button beside what that means | "Checked by Vrooli: No" |
| `/app/:id/update` | Keep yours, or take the new one. Your copy is kept either way | "You changed Day Plan." |
| `/apps/parts`, `/apps/parts/:part` | Shared parts by job, with their real names. Turn one off after seeing who loses it | "Pan cannot work without it, so it goes to the attic too." |

## Changes
| Address | Must do | May say |
|---|---|---|
| `/plan` | What is lost, what happens, one yes for this plan only. No yes when something is in the way. A plan that only got older is made again unseen. One that says something else now shows that first, and a press that began on the old one does nothing. A change goes straight through, with undo, only when nothing is in the way, there is no warning, nothing is for good, and what was made is copied first | "Is this right?" "This changed while you were reading." |
| `/plan?wishes=<list>` | The same for an app or an agent that asks but may not say yes. `PlanChange` answers with this path in `page`. The plan is made anew, never read from the link. Nothing happens before the press, and a link that is broken or too long asks for nothing and leads home. A limit of the plan is never lifted by the link. For another computer its name stands in the heading. When a yes is refused and the answer names a page, that is a button only if the page is ours | "Somebody proposed this. Nothing has happened yet." |
| `/plan`, another release | What was made with the app is copied first. Without room the plan is blocked. Making room comes first; "Update without a copy", "Keep mine beside it" and "Try it again" (this version was used here and then failed) are quiet buttons beside their sentence, for a person here, and never come in by a link. Going back lets a person choose the release, and which copy of their work it goes on with | "Update without a copy" |
| `/changes/:id` | One row for each app. If one is stuck: try again, put everything back, go on without it | "Moved in." "Chimesail is stuck." |
| `/updates` | Take all that are safe. An app you changed, or one that needs an answer of its own, is left out and named | "Everything is up to date." |

## Keys
| Address | Must do | May say |
|---|---|---|
| `/keys` | The keys a person has to bring, and who wants them. Missing and refused first. Above a dozen: folded, with a search | "Works" only after a try. "Saved" before that |
| `/keys/new` | Works out whose key it is before anything is sent. An unknown one asks what it is for | "Save for OpenRouter" |
| `/keys/<name>/<field>` | One key. The field is the last part, the rest is its name, with slashes when it has them. Not stored yet: the field to paste it. Stored: how the last try went, put in a new one, show it once after a second yes. Another app may link here, see below | "Worked yesterday at 18:53" |
| `/keys/store` | Whether keys can be read and saved, what mends it, and the recovery sheet | "The key store does not answer." |
| `/keys/who` | What waits for an answer, agents that may act, keys on other computers, commands, code from other people. Each from its owner's list | "Mac mini has it" |

**Asking for one key from another app.** Link to `/keys/<name>/<field>?from=<app id>&back=/path`, for example `/keys/post-office/imap/token?from=post-office&back=%2Fsettings`. The sender names an app and a path, never a whole address. At the press the app's address is asked for the way it is opened anywhere else, so it is the published one when the page was reached through a tunnel; an app that cannot be opened from this device is named in a message. Without `from`, `back` is a path on this very address. Then the page offers "Back to" the first app that wants the key, with one word added to the query: `key=works` after a try that worked, `key=saved` when the key cannot be tried, `key=none` for "Not now". After a refused key a person stays and can put in another. Every app reads this form with `@vrooli/api-base/client/way-back`.

A pasted or shown key lives in one field of one screen. It is never in the query cache, the history, an address, a notice or a log.

## House rules
| Address | Must do | May say |
|---|---|---|
| `/rules` | The one paragraph. A marked part changes here, or leads to the app that keeps it. One search over every setting and page | "Vrooli stays on, also when I close it." |
| `/rules/computer`, `/rules/computer/:id` | What Vrooli changed on the computer itself. What is not right first. Settings come from each change's own description. A big one asks once more | "Vrooli cannot take this back by itself." |
| `/rules/ways` | The same three ways in House rules: apps on demand (recommended small setup), Windows connection leading to `/rules/platform`, and full local Vrooli leading to `/rules/full`, plus a link to Advanced setup at `/rules/advanced`. The primary small setup stays the default and is not replaced. | "Choose how Vrooli runs." |
| `/rules/advanced` | The optional catalog of tools, resources and safeguards, searchable, filterable and sortable, with measured costs and honest status. Only supported owner operations are offered; safeguard settings reuse the existing Changes to this computer controls and separate yes. The FFmpeg and FFprobe pair is reviewed with an explicit confirmation and recheck, exact digest and honest recovery; local archive paths never appear in plans or messages. When verified ready, a separate removal review removes only the exact verified files and receipt after its own digest and consent, states disk/PATH/OS effects, never offers removal for drifted/unsupported/missing/protected copies, and requires a fresh review after refusal or cancellation. | "Advanced setup." |
| `/rules/platform` | The optional install of Vrooli's minimal Windows runtime for this account, distinct from linking another computer. Show whether it is not installed, checked, needs repair, kept separate from another installation, or not for this computer. Offer the exact release recorded by the installer's trusted receipt when one is available; otherwise explain that no recommended release is available and keep a custom exact tag behind a secondary advanced action. Never fabricate a version or offer a floating name; the server rechecks the exact tag. Measure version, identity, publisher/source detail, included CLI/Bridge CLI/agent and space before review. Confirming uses the exact reviewed release and digest; changing release, location or existing state needs a fresh review. When the runtime is verified and not in use, offer removing only the verified managed runtime generations and receipt through the releaseinstall owner after separate explicit irreversible approval, keeping app data, showing the observed effect and allowing retry of the same review after a partial stop. Refuse external/legacy installations, a running program, recorded services and the Bridge task until their owner stops them. Show the optional **Desktop availability** choice on this computer only, with the separate Device Control explanation and local/remote, unsupported, missing signed release and optional companion states stated honestly. Review changes nothing and confirmation uses the exact review digest; turning off never claims to revoke existing permissions or end open sessions. Opening screens, list refresh and joining never review or change it. See the [customer guide](guides/desktop-availability.md). | "Windows connection." |
| `/rules/full` | The optional full local or developer installation for this account, distinct from the small setup and the Windows connection. Load the verified readiness first. Show not installed, part of an earlier install, needs repair, installed with missing tools, ready, kept separate, or not for this computer in words. Offer only the server's configured sources and exact fixed release: use the known release when present, otherwise require an exact tag such as v1.2.3 and keep a different tag behind a secondary action. Let the person choose development or everyday use before review. Measure download, reuse, source, installed, free-space and volume needs, label reserved space and show unknown sizes and what is not known yet. List known tools as found, missing or optional. Show who must give a separate yes for services, elevation and other outside changes; never include them. Review is read-only and names its decision code. Confirming uses only the reviewed source, release, profile, setup options and digest; changing any choice drops the plan and needs a fresh review, and a refused or changed confirm drops the plan and allows a new review after checking again. Never confirm with blockers or on an unsupported computer. After confirm, report installed files separately from readiness: missing tools mean not ready yet, with the missing list and checked items, never claimed ready. Show the removal owner and its limits without inventing a removal action here. | "Full local Vrooli." "Installed, needs tools." "Not for this computer." |
| `/changes` | What was changed lately, newest first, with undo where there is a way back | "One thing did not work." |
| `/rules/recovery` | Show the backup location, the last successful test recovery and whether the keys have changed since the recovery sheet was made. Current backup trouble takes precedence over a past success. **Save your app data** previews the destination and manual plan, starts Data Backup Manager's existing run and shows partial results. **Check the saved copy** shows the last save's freshness and what Data Backup Manager's own verify restore checked, keeps earlier good tests as history after a failed or interrupted check, and starts only the existing scratch-only practice restore after the reviewed digest; it never restores over live data and says the check does not prove every app's own import. It keeps the restore path for lost data in Data Backup Manager and the independent mounted-drive recovery on `/computers/bring`. **Keys and sign-in** keeps the recovery sheet separate from personal app data recovery | "Check your backups." or "A test recovery worked." |
| `/rules/recovery/sheet` | Makes the sheet at a press: words made in this window, and a file with every saved key that only they open. A sheet has its own record, so it changes nothing about the last export. Both are shown once, to save and print. On paper there is only the sheet | "Keep both away from this computer." |
| `/rules/terminal` | The same product without a window. The lines come from the command list itself | "No windows needed." |
| `/rules/copy` | This setup as a file, for another computer. Never a key | "The plan of this house." |
| `/rules/leaving` | Read what goes, what stays and what cannot be undone, choose scope and keep-data (defaulting to keep work, keys and backups), review one frozen plan, then type the computer name to recheck it read-only. Confirmation never removes anything. A separate explicit irreversible approval runs managed removal through the cliinstall owner on this computer only, then shows removed, remaining, cannot-check and retained items with reinstall guidance and an independent check. A partial or interrupted plan can be continued and retried with the same frozen plan. On packaged desktop Cepheus, the desktop app itself stays protected for its own removal while a verified separately owned managed runtime can be reviewed and removed through the releaseinstall owner with no shell commands; unrelated or legacy installations remain protected. Terminal lines are fallback only when unsupported. | "Take Vrooli off Studio PC." |

## The rest
| Address | Must do | May say |
|---|---|---|
| `/world` | House, place, light. Any of them can be looked at, or stay for one night | "Yours until morning" |
| `/account` | The one sign-in to vrooli.com for this computer. On the computer itself its page opens; anywhere else a code to type on any device. The password never passes through here. Lives in House rules. Another app may link here with `?from=` and `back=`, as for a key. The address is short, with a button that copies all of it | "Only for what you paid for. Vrooli works without it." |
| `/support` | One payment, on the website. Only when there is something to pay for, and never for somebody who paid. Afterwards it asks the website again, by itself when a person comes back. Nothing found: it shows which email is signed in, and the way to sign in with another | "Once, not monthly. Each opens the same." |
| `/support/thanks` | Lanterns, a postcard, and the look a person came with is kept. Then nobody asks again | "Thank you." |
| `/`, the morning after | A look that stayed for a night went home. Said on one visit, never while something needs a person | "Yours is just as you left it." |
| `/`, while a balloon goes by | At most twice a year, and never while something needs a person. One night somewhere else, or never again | "A balloon is passing" |
| any other | Says that there is nothing here, and leads home | |

## Computers
Every other screen works on another computer with `?target=`. The top of the screen then always says which one, and an answer from any other is refused.

The first connection starts with a minimal installation and a look-only limit on the new computer. The owner checks the request on both screens and chooses the access to grant. Existing grants remain in place on a rejoin. See [how access works](concepts/INTEGRATIONS.md#connecting-another-computer).

| Address | Must do | May say |
|---|---|---|
| `/computers` | This computer and the others: awake, asleep, only to look at, or rented and what that costs. Many of one kind are folded. Somebody who knocks comes first. Phones stand below, with nothing to press, because nothing runs there. An existing Vrooli computer can be used without joining by opening Vrooli at its own address. On this computer, a small link leads to the optional Desktop availability choice under the managed screen; it performs no review or change by itself | "Garage PC wants to join" "Gets your alerts" |
| `/`, on one that sleeps | What it said last, and from when. A change is kept until it wakes, and can be taken away. Waking respects current rights: reduced scope holds queued work untried, and revocation drops it with a message | "Changes wait until it wakes." |
| `/`, on one with a limit | What the limit forbids is off. A limit set from here is lifted at the top of the screen, at once. For one that a person set at that computer itself there is a way to ask them | "You may only look." "Lift the limit" "Ask for more" |
| `/computers/new` | Choose the system and explain installation and startup. Show the exact release, both addresses, controller identity, target, limited inventory scopes and necessary components before copying. Offer typed invitation details for the receiving Cepheus app. Withhold an unconfirmed setup. Keep commands out of addresses and logs | "Review setup" |
| `/computers/knock/:id` | Compare the request ID and all three words. Show the fingerprint, the expiry and the effects of the chosen level. Start with Look only, disable approval once expired, and allow refusal even if words are missing | "Yes, same words" |
| `/computers/join`, `/computers/join/:id` | Explain any unavailable discovery before asking for nearby computers, and mention opening an existing computer at its own address without joining. Accept pasted typed invitation details, never run command text, review controller identity/release/role/components/target, and show words, expiry, refusal, unavailable setup, cancellation, approval and restart recovery (durable approval or lost-progress next step) distinctly. When the local release or Bridge agent prerequisite is missing and the invitation is still valid and for this controller, offer **Connect this computer** as a guided choice through the existing managed connection API: review the exact invitation release, publisher/source, included Vrooli CLI, matching Bridge CLI and agent, storage and decision code, then confirm installation separately. Installing never pairs, grants access, publishes or starts a join; it rechecks the same invitation and leaves **Ask to join** as a separate choice. Show unsupported platforms, damaged/wrong versions and missing matching signed media truthfully without inventing an install. | "Say yes on Studio PC." |
| `/computer` | The page below, for the computer whose house we are in. For links from the server, which knows a joined computer only as itself | |
| `/computers/:id` | First what setup on it could not decide by itself: the sentence says what is lost, then one yes or one field for a passphrase, which is empty as soon as it is sent. Then what it is, what you may do there, the confirmed allowance, and a quiet way to limit or lift that (nothing about it on a rented one), what waits for it, restart, take it off the list, or give a rented one back. Removing revokes the connection, drops queued work and needs a new approval. Each asks a second time with its name | "That didn't open it." "Switching it off does not end the cost." |
| `/computers/bring` | A new computer takes over an old one that is joined and answers. While a house comes: each app waiting, on its way or here, and one button to stop or go on | "Attic PC is coming." |
| `/computers/bring`, from a backup | The owner inspects a mounted backup, chooses the latest complete copy of each item and confirms attachment when needed. Verified files go to fresh folders. Show incomplete items and failures after reload. Existing keys, settings and running apps stay in place. See [mounted recovery](../../data-backup-manager/docs/mounted-recovery.md) | "Recover files into a new folder." |
| `/computers/bring/:id` | What comes, what stays there and why, which keys come along, which are here already and stay as they are, and which are to be given. Nothing happens before the yes. No size and no time is shown, because nothing measures them yet | "Each app pauses for a moment on the old computer." |
| `/computers/:id/gone` | Whether a rented one is gone. The bill has ended only when the provider says so | "It is being deleted." "It is gone." |
| `/app/:id/move`, `/moves/:id` | What goes along, the keys that go along encrypted, what is missing there, and each step. The yes here is the only one. The old one stays until the new one answers | "Pan lives on Mac mini now." "Pan stayed here." |

## Recovery boundaries
| What | Waits for |
|---|---|
| Use files from a mounted backup | Import database exports and other app-specific files through their owning apps. Recover a missing backup key before retrying |
| Making a sheet, and keys coming along with a house | A control plane that supports `credentials recovery export --record` and `restore --only-missing`. An older installation reports the unavailable feature |
| Size of a house on a joined computer | A measurement from the control plane before copying starts |

## Proof
| What | Where |
|---|---|
| Each screen passes accessibility checks at library sizes of 0, 6, 100 and 500 | [Screen tests](../ui/src/screens.test.tsx) |
| Each path a person takes | `ui/src/flows/`, and in a real browser `bas/flow.py` |
| Pictures at both sizes beside the design | `bas/pictures.py` |
| No app is named in the code, and every word is in the copy | `ui/src/source.test.ts` |
