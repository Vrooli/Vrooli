// Package schedule is the host's queue for heavy work, submitted once and
// started when the machine has room: in a quiet spell, at a time, or now.
//
// Whether a job may start now is not decided here. capacity.Broker.Start
// answers it with the capacity model's start rule: due, no planned downtime, a
// quiet forecast for the hours the run touches (learned from the host's usage
// record, with the quiet_hours lever where history is missing) or a near
// deadline, and an admission grant. This package owns what surrounds that
// answer: durable jobs, selection, batching, budgets, leases, execution and the
// record of what ran.
//
// # Layering
//
//	schedule.Job ──> Store (SQLite: jobs, runs, model dwell)
//	                    │
//	                    ▼
//	              Scheduler.Tick ── selection: tier, model dwell, value, age, share
//	                    │
//	                    ▼
//	              Admission.Start ──> capacity.Broker.Start (the start rule)
//	                    │
//	                    ▼
//	              Executor (CommandExecutor for commands; in-process for others)
//
// # A tick
//
//  1. Expired leases are requeued with their attempt counted; waiting jobs past
//     their deadline fail.
//  2. Ready jobs of the scheduler's kinds are taken; passive mode keeps only
//     interactive-tier jobs. Each job's run time is its measured one when
//     completed runs of its kind and owner exist (Store.MeasuredSeconds),
//     otherwise its submitted estimate.
//  3. Jobs are grouped by kind, owner, model affinity, batch key, device and
//     flags, ranked by tier, resident model, value density, age and fair share,
//     and trimmed to the hourly budgets. A command is always a batch of one,
//     and a parallel scheduler runs batches side by side.
//  4. Each batch asks Admission.Start. A hold records its kind and reason on
//     the jobs and they are asked again next tick; a hold uses no attempt.
//     Planned downtime ends the tick. Work that admits itself (SelfAdmits) is
//     asked without admission and the queue holds no claims for it.
//  5. A started batch is leased, executed and recorded. Its claims and its job
//     lease are renewed while it runs; losing either stops it.
//
// # Durability
//
// Jobs, attempts, model dwell and every run's estimated and actual seconds live
// in their own SQLite database, never the capacity ledger. A running job whose
// lease expires (a crashed runner, a reboot) is requeued by the next tick with
// its attempt counted and its checkpoint kept.
//
// A job's ID and outcome are kept for good, so a sender that never heard the
// answer can send again at any time without running the work twice.
package schedule
