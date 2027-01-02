// Package capacity is the host's capacity ledger: who holds GPU memory, RAM,
// CPU and disk, who may start, and what was really used.
//
// The rules are not defined here. They are stated and proved in
// tools/capacity-model/Capacity.lean and mirrored in packages/capacity/kernel,
// which replays every vector the model prints. This package senses the host,
// stores the ledger, and reads both as that model:
//
//   - projection.go reads a host snapshot and the ledger as model pools and
//     leases. It is the only place that does.
//   - decide.go answers one request for one pool and words the answer;
//     source.go (DecideUnderPressure) applies the memory-pressure reading first.
//   - admit.go admits an operation's whole demand or none of it (AdmitWork);
//     planWork and decideParts are shared with ProbeWork, which records nothing.
//   - admission.go admits a resource from its manifest's claim block.
//   - sizing.go derives each rung's amount from measured footprints;
//     converge.go moves live residents to that amount; operation_memory.go
//     measures operation RAM through the claim's holder (holder.go).
//   - sweep.go, reconcile.go and sampling.go keep the ledger true: they renew
//     residents that are present, expire claims whose owner is gone, attribute
//     GPU processes to claims and record what each claim used.
//   - escalation.go and actuator.go step idle claims down when capacity is
//     reclaimed; upshift.go and idleunload.go move residents on their own.
//   - usage.go keeps the hourly usage record and the forecast read from it;
//     deferred.go decides when deferred work may start.
//   - disk_job.go admits disk writes against the disk floor.
//
// A claim has three independent facts: whether its lease is alive (a
// heartbeat deadline, or observed presence for a resident), which process
// holds it (holder.go), and whether its owner reports it is working. Activity
// is reported by the owner of the work and is never inferred from age or
// utilisation.
//
// Scenario and resource modules use packages/capacity; they do not import this
// package. DESIGN.md beside this file maps the code to the model and states
// this implementation's correctness boundaries. docs/configuration/host/
// capacity.md is the operator's and adopter's reference for `vrooli capacity`.
package capacity
