# Vega route and operation disposition

The scenario owns the following routes. The browser carries the machine in the query string. A remote read workspace mounts only after the selected machine has a verified reading binding; remote writes stay disabled and local-only actions carry an explicit return path.

| Entry | Destination | Operations and callers retained |
|---|---|---|
| / and /metrics/* | Overview | Live readings, device graph, metric details, alert evidence, infrastructure and investigation hashes |
| /fleet | Fleet | Compare ten-minute CPU and memory snapshots, open one machine, link one or rent one. |
| /capacity | /plan | Preserve search and fragment on replacement. Consumer and admission fragments go to their new pages. |
| /plan | Plan | Every computer's tasks on one timeline and as a list. `?computer=<id>` picks one computer, and `?machine=<node>` turns the whole app to a linked one. The page has the only computer picker there: the header's is hidden. Picking a computer sets the one the other pages show, and **All computers** leaves them on the last one. Tasks come from this app's TaskService; computers, prices and rentals from Compute Manager's services, passed on at the same address. |
| /workloads | Workloads | Consumer sample and broker ordering. No claim or policy changes. |
| /history | History | Recorded hourly summaries and admission decisions. Compare one tab-local RAM forecast by issue time with completed hourly readings. Missing or partial hours do not count. |
| /incidents | Incidents | Active alerts and event timeline. Investigation requests open the existing workspace for review. |
| /logs and /forensics | Incident evidence | Retain direct links, time filters, incident timeline links and inspection tools. |
| /scripts | Incident diagnostics | Retain editor, execution review, results and direct links. Opening the page runs no script. |
| /reports | Incident reports | Retain direct links, previously generated reports and explicit daily and weekly generation. |

No API, CLI or saved policy is retired by the navigation change. The system-monitor owner should retain the capacity redirect until shared links have migrated and a usage observation window supports removal.

## Hand a check to a coding agent

On local **Overview**, choose **Ask a coding agent**. For a text-only review, select **Slowdown** and **Use a snapshot without the CLI**. The prompt captures fresh, unit-checked readings at selection time. It excludes provenance strings, host identifiers and raw diagnostics. A snapshot cannot identify a cause or establish current status later.

For a live check, pick **Slowdown** to investigate a symptom, or **Job fit** to size a workload. Copy the prompt into an agent with access to the local machine and both CLIs. Add when you saw the problem or what you plan to run. Expect the agent to identify the observation time, limiting resources and gaps in the evidence.

For repeat use, choose **Skill** and download or copy the file to `vega-machine-check/SKILL.md` under the agent’s skills directory. Ask the agent to use `vega-machine-check` before the next build.

## Move waiting work

In **Plan**, pick this computer and open **Rules, queue and run history** to read the waiting reason, start time and deadline. Inspect the
same job with `vrooli capacity job-show <id>`. An operator can move its
earliest start with `vrooli capacity job-reschedule <id> --after 2h` or
withdraw it with `vrooli capacity job-cancel <id>`. Neither operation orders a rental.
See the [host queue guide](../../../../docs/configuration/host/capacity.md).

## Plan

`ui/src/features/plan` owns the page. The panels it opens (plan or move a task, a task, a computer, Activity, ending a rental, linking a computer), the list of what needs the person and the timeline's bars come from `@vrooli/compute-ui`, which Compute Manager uses too. `ComputeRoot` connects them to this app: one place for the services, the look, signing in and opening Compute Manager's own pages.

- **All computers.** One lane for each computer over the same 24 hours, starting at the hour before now. **Later** goes up to six days on, at the same time of day in the viewer's time zone, also across a clock change. With more than ten computers, those with nothing planned fold away. On a phone the lanes are thin and only to look at. The list below opens the tasks.
- **One computer.** Free room, the next 24 hours, when it's usually busy and what is kept for apps come from the System Monitor on that computer, through the capacity reads. The forecast adds planned tasks to the hours the record expects. An hour nobody can foresee is hatched and never drawn as free. A computer whose System Monitor can't be read shows its tasks and says why there is nothing more.
- **Money.** Every price, end and consequence is a review from Compute Manager. A person sees it, and the change is applied with that review's digest. The page never works out money.
- **What is missing.** When Compute Manager, a provider or another computer doesn't answer, the page keeps what it knows and names what may be old or missing.
- **Signing in.** Nothing asks for it on the person's own computer, apart from changes that cost money. How it works on every page is under [Signing in from another device](#signing-in-from-another-device). The shared panels ask by themselves for a change to a rental, and the person presses again afterwards.

During development, `/?scene=sm` opens the page over an invented world with no server. `ui/src/features/plan/scene.ts` lists the scenes. It isn't part of a production build.

## Check whether work fits

The CLI asks the broker without reserving anything. For example, check two CPU cores, eight GiB of memory and two hours of work with

```sh
system-monitor capacity check --cpu-millis 2000 --memory-mib 8192 --duration-minutes 120 --json
```

Add both `--gpu-index 0` and `--gpu-memory-mib 4096` for four GiB on device zero. Omit duration for a live check alone.

- `fits` reports whether every requested pool received an unqualified grant at the observation time. Read the decisions and warnings even on denial.
- `windows` contains hourly starts after the current recording hour. Each run must finish within the next 24 complete recording hours. A 120-minute job has 23 candidates. An exact end boundary excludes the following hour.
- `room` requires evidence for every touched hour and pool. The broker compares demand with capacity after expected firm use. Its weekly profile uses the highest hourly firm mean for CPU and highest firm peak for memory. `tight` names the limiting pools. `unknown` marks incomplete evidence. A failed history read carries a separate warning.
- Forecasts use elapsed UTC hours, and the CLI reports UTC.
- A forecast cannot promise future admission. Recheck the live ledger, pressure and downtime before scheduling. Checking creates no claim, queued job or charge.

## Fleet

Open **View fleet** from the machine picker or visit `/fleet`. The page groups four machines at a time. Each eligible machine gets one ten-minute timeline with 30-second buckets, with at most two in flight. Switching pages cancels pending reads. Refresh reloads the registry and snapshots. Background inventory checks leave unchanged snapshots alone. Times are the actual observation times in the viewer's time zone. An older snapshot or a gap is not a current health verdict.

Bridge lineage is reconciled before the fleet is shown. One current, active node represents each durable machine: superseded enrollment generations and archived machines stay in Bridge history instead of appearing as extra rows. The local Bridge control-plane node is projected onto **This machine** as its bridge enrollment, so the same computer is not listed twice as both local and remote. If Bridge lineage cannot be read, a revoked duplicate with the same name and platform is still collapsed while an unrelated revoked machine keeps its identity.

The fleet exposes the next connection action on each card: **Investigate** or **Open** for readable machines, **Grant access** when an online node is missing Vega read scope, and **Retry** when a node is offline or unavailable. Cards also summarize the recorded memory trend when the ten-minute series is complete. **Switch or link** and **Rent a machine** open the same panels as on Plan, and the Fleet navigation item marks how many computers are waiting to join. **Grant access** only adds the right to read, and keeps what the machine already allows.

The typed timeline request accepts `fleet_summary`. The HTTP projection uses `view=fleet`. Both keep cycle IDs, timestamps and typed CPU and memory observations. Upgraded remote peers compact before sending. Older peers may still return the full timeline to the controller, which projects it before responding to Vega.

Fleet shows no prices or end times of rentals. Those are in Compute Manager and on Plan.

## Remote readings

Vega rechecks inventory on machine selection, when a remote view or Plan becomes visible, and once per minute while either is visible. This is one registry lookup for the fleet. A fresh heartbeat, dispatchability and a current enrollment binding are required for remote monitoring. Legacy nodes enrolled before Bridge recorded lineage generations use their node ID and owner revision as the binding (`<node>/0/<revision>`); re-enrollment creates a new node ID. If discovery fails or the binding disappears, Vega hides remote readings. Retry checks discovery first for an unavailable machine. Changed enrollment or ownership clears history and cancels pending reads even if the machine ID stays the same. Vega sends the discovered binding alongside the node ID for every machine-scoped read.

The Overview keeps the same reading structure for local and remote subjects: assessment, resource focus, top processes, active alerts, recent changes, diagnosis tools and device inventory all read the selected node's own data. Alerts, investigations, scripts, reports, capacity reads, logs, crash forensics and explicit disk read-activity sampling relay through Bridge's governed Connect procedure proxy with the binding checked before and after each call. The server-side relay permits read-only procedures only; mutations such as acknowledging alerts, generating reports, saving or running scripts, and changing capacity policy stay disabled for remote subjects. Plan, Workloads, History, Incidents, Scripts, Reports, Logs and Crash Forensics open for remote machines with read-only controls. Genuine platform limits stay explicit in the same UI: macOS reports journald logs unavailable, crash-forensics evidence unavailable with its reason, and disk read-activity unsupported. Workloads consumer accounting works on macOS by grouping processes with the same executable into synthetic host units (macOS has no cgroup scopes); other platforms without a host-scope backend report the explicit unsupported state. The controller checks that one registry record before dispatch and again before releasing the response. It rejects an empty, ambiguous or outdated binding. ID-only callers retain direct Bridge dispatch. Bridge authorizes each read independently of these selection checks.

## Linked computers

The browser reaches everything at this app's own address, and never builds a host, a port or an `/apps/<scenario>/proxy` path. For Compute Manager's own pages, the server gives their address through `/api/v1/scenario-links?scenario=...`. They open in a new tab, and the page says so when Compute Manager isn't running. Pairing stays in Bridge: a person confirms the same three words on both computers before one joins. Its name, what it may do and removing it are on that computer's page in Compute Manager.

`CapacityService.CheckRemoteJobFit` asks one linked computer whether the same CPU, memory, graphics and duration fit there. It copies no work and reserves nothing. Machine discovery supplies the binding for a fresh, dispatchable enrollment with read access. The controller checks the registry before and after a bounded Bridge call, and rejects a replaced enrollment, a changed owner revision, lost read access, an unavailable target or a mismatched answer. Only the target's `CapacityService.CheckJobFit` is in the governed CLI catalog for this. No page calls it.

## Signing in from another device

A device in the home network needs a sign-in only for the Plan page: tasks, renting and the queue. Through a tunnel, or where the installation demands a sign-in, the API refuses everything that only the owner may see or change. It marks that refusal, as [the configuration reference](../reference/configuration.md#without-signing-in) describes. `ui/src/shared/signIn/gate.ts` handles it for every call the app makes through `apiFetch` and `protoFetch`.

- A sign-in that only ran out is renewed first, without asking.
- **Reads wait.** They go on by themselves after the sign-in. The time a person takes doesn't count as a slow server. Leaving the page ends the wait.
- **Changes stop.** The call ends with `SignInFirst`, which means nothing was done. The person presses again after signing in, so a page must not show such a change as unconfirmed.
- **One panel, once.** The page opens the shared sign-in panel by itself one time. After it is closed, a notice at the top of the page stays until the sign-in, and nothing on the page looks as if it were loading.
- **Overview and the metric pages stay readable.** Their plain figures need no sign-in. The panel stays closed there until the person opens settings or a workspace, or presses the notice. Alerts that need a sign-in are shown as unknown, never as clear.
- **What the app asks for by itself** on every page, such as the list of computers, carries `background: true`. It waits too, but opens nothing.

## Opened over plain http

A device at home opens the app at an address like `http://192.168.1.20:…`. Browsers leave out `crypto.randomUUID`, `crypto.subtle`, `navigator.clipboard`, service workers and notifications there, but not on localhost. So keys come from `newKey` in `@vrooli/compute-ui/press`, copy buttons use the library's `writeClipboardText`, and when even that is refused the text stands selected, with how to copy it (`ui/src/shared/components/CopyByHand.tsx`). Decoration stays away without a word.

`ui/src/plainHttp.test.ts` runs with the other tests. It builds the app, opens every page in the installed Chrome at such an address, at computer and phone width, and presses every kind of button once. `ui/src/test-utils/inventedServer.ts` answers from the typed contracts; a call it can't answer fails the test, so a new untyped call needs an entry in `PLAIN`. A button without a name fails it too. When a check fails, its message, everything that was found and a picture of each problem and each page stay in `system-monitor-plain-http-failed` in the temporary folder; the last line of the output names the exact place.
