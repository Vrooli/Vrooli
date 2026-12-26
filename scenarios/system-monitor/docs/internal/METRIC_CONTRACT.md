# System Monitor Metric Contract

This document defines the semantic contract for a metric observation. The
protobuf schema and the API models implement this contract.

## Collection cycles

The scheduler creates one `cycle_id` and one caller-owned `observed_at` time
for each collection pass. Every enabled collector selected for that pass has
one observation in that cycle. A collector error is persisted as a failed
observation. Repositories group observations by `cycle_id`, never by timestamp
coincidence.

`observed_at` is wall-clock time for persistence and display. Rate collectors
must use monotonic elapsed time internally. A cycle is immutable after the
repository commit. Duplicate cycle IDs are rejected by the owning scheduler
contract; repository implementations must preserve all observations for a
single accepted cycle.

## Measurement states

| State | Meaning | Numeric value | Consumer behavior |
|---|---|---|---|
| `measured` | The native collector returned a valid observation. | Valid, including `0`. | Show, chart, alert, and include in statistics. |
| `failed` | The collector ran but did not produce a valid observation. | Not meaningful. | Show the reason and omit from numeric consumers. |
| `unsupported` | No backend exists for this host or platform. | Not meaningful. | Show capability state and omit from numeric consumers. |
| `stale` | The last valid observation is older than the freshness budget. | Not current. | Show age and omit from current-value decisions. |
| `not_yet_sampled` | No observation exists for the requested metric. | Not available. | Show a gap or explicit pending state. |

Legacy scalar fields remain compatibility projections. They are not the source
of truth. New consumers must use `MetricValue.state`; a missing or non-measured
state must never be inferred as numeric zero.

Current live observations also carry `freshness_budget_seconds`, derived from
the owning collector's configured cadence. The UI evaluates both this budget
and elapsed wall-clock time from `observed_at`, so a stalled refresh cannot
leave an old measured reading looking current. A missing or nonpositive budget
is invalid for a current measured value and consumers must fail closed.
Historical timeline points preserve their observation state and time; the live
budget does not turn retained history into stale history.

Filesystem capacity uses `DiskInfo` and `DiskPartitionInfo` messages instead of
`MetricValue`, so each also carries `freshness_budget_seconds`. Current volume
readings use the disk collector cadence and the same fail-closed age check.

## Units and provenance

CPU, memory, disk, GPU utilization, and percentages use percent in the range
0–100. TCP connections are counts. Bytes and rates carry their unit in the
field name or collector metadata. Each state carries `provenance` and
`observed_at` so an operator can identify the native backend and freshness.

Filesystem `available` bytes mean space available to the current user for new
writes, as reported by the native filesystem API. They can be lower than
`total - used` because filesystems reserve space. The field is optional across
the API: absent, invalid, or failed observations remain unavailable and are
never projected as zero. Disk capacity summaries do not turn this current
filesystem snapshot into a time-series signal.

## Consumer rules

- Timeline rows are cycle-linked and may contain gaps for unavailable metrics.
- Historical charts accept only finite, in-domain `measured` observations with
  valid, non-future observation times. Missing, pending, failed, stale,
  unsupported, malformed, and out-of-domain samples break the series; charts
  must not bridge a collection gap or plot a placeholder as healthy data.
  Measured zero remains a real point. Percentages use a 0–100 domain, rates
  and byte quantities are nonnegative unless the signal explicitly defines a
  signed change, and count gauges are integers. Invalid cycle timestamps are
  excluded and counted separately from cycles with no timestamp.
- The metrics timeline includes the persisted disk-utilization observation for
  the system monitored path as a `MetricValue`; missing, failed and unsupported
  samples remain gaps instead of becoming zero. This is not a per-mount history.
  `/metrics/disk/details` analyzes the selected mount as a current scan, so the
  UI keeps that scan separate from the system disk timeline.
- The UI's `/metrics/disk/details` path maps to the typed `GetDiskDetail`
  request. The API accepts only a mount present in the current mount inventory,
  bounds depth and result count, scans large files only on request, and honors
  request cancellation during filesystem walks. Attribution skips nested mount
  roots so a parent scan does not count another mount's files.
- Physical-disk read/write throughput observations are persisted in the same
  cycle timeline. Their `MetricValue` state and `observed_at` preserve measured
  zero, counter reset/failure, and unsupported-platform gaps across reloads.
  These rates aggregate physical devices; they do not identify which mount or
  process caused the traffic.
- Disk I/O throughput and queue evidence comes from the typed physical-device
  storage provider. The legacy `DiskCollector.io_stats` placeholder object is
  removed; it duplicated that path and emitted unsupported Linux counters as
  numeric zero. CPU I/O-wait mode is a CPU counter signal, not disk throughput.
- The current storage snapshot measures in-flight requests across physical
  devices for queue depth. CPU I/O wait is not collected in this storage
  snapshot and returns an explicit `unsupported` state; legacy scalar
  placeholders must not be shown as measured values.
- Process read activity is an explicit on-demand, host-wide two-sample
  observation. The Disk detail surface keeps storage-layer bytes separate from
  bytes returned to readers, exposes coverage and platform state, and does not
  claim attribution to the selected mount. It is not part of steady collection.
  `MetricsService/GetDiskReadActivity` relays the same explicit observation for a
  selected remote node; macOS keeps the `unsupported` state with its reason.
- Charts include only `measured` values. A measured zero remains a plotted zero.
- API projection treats an explicit `failed`, `unsupported`, `stale`, or
  `not_yet_sampled` state as authoritative even when a legacy scalar is also
  present. Measured numeric values must be finite and within the signal's
  domain; invalid values become `failed`. A missing collector result has no
  observation timestamp, and projection never invents one from wall time.
- If a shared host-inventory refresh fails after its cache expires, collectors
  may retain the cached snapshot for diagnosis but must mark dependent signals
  `stale`, omit their numeric current values, and preserve the source observation
  time. A stale cache must not be relabeled with the new cycle timestamp.
- Detailed memory responses carry a typed usage state beside the compatibility
  scalar, so API, CLI, and other consumers can distinguish measured zero from
  missing, stale, failed, or unsupported memory telemetry.
- Reports and alerts include only measured observations for the metric being
  evaluated. An unavailable CPU value cannot lower an average or suppress an
  alert.
- Network report coverage includes established, TIME_WAIT, and CLOSE_WAIT
  population rates. These are signed changes in connection counts per second;
  negative measured values are valid draining evidence, while pending and
  failed samples remain unavailable coverage rather than zero activity.
- Report summaries include per-signal sample coverage, unavailable/invalid
  state counts, source identities, units, and the observed time span. A report
  with incomplete core-signal or alert coverage is marked partial or unknown;
  absent values never become healthy zeroes. Performance summaries carry their
  own measured/partial/unavailable status and sample denominator.
- Reports retain both active and resolved alerts whose event timestamps fall
  inside the report's half-open time window. Each alert carries its lifecycle
  timestamps and, when available, the source, unit, cycle, and observation time
  that supported the condition.
- Alert rules validate each measured value's finite numeric range, declared
  unit, observation timestamp, and freshness (two configured collection
  intervals). Missing, future-dated, stale, or malformed measurements leave
  the rule failed/unknown; they cannot clear an existing condition. A saved
  alert retains the observation status, source, unit, cycle ID, and observation
  time used to open or update it.
- The derived memory-pressure level is an observation too: alert evaluation
  requires its source, deciding reason, and a fresh observation time before a
  `normal` result can clear an alert. Invalid measured level inputs (non-finite,
  negative, out-of-range, or invalid native levels) derive `unknown`, never
  `normal`.
- A Linux `normal` pressure result requires measured, fresh `psi_some_avg60`,
  `psi_full_avg60`, and `swap_in_bytes_per_second`, all below their configured
  boundaries. Low swap-in by itself cannot clear pressure when PSI is absent.
  Positive readings may still raise pressure with partial inputs, with the
  reason warning when unavailable evidence could hide greater severity.
  On macOS, a measured native normal level remains authoritative; if that level
  is unavailable, low swap-in alone cannot establish normal. The service marks
  any pressure reading older than two pressure-collector intervals unknown and
  marks its measured signals stale.
- The UI shows the reason, source, and age when a value is unavailable. On
  current overview cards, a focusable tooltip exposes the source on demand;
  detail views can show the full provenance inline.

## Stocks and flows

A stock is a level at an instant, such as bytes used or swap percent. A flow
is a rate over an interval, such as pages swapped or major faults per second.
Cache-like and reclaim-like resources must expose a flow beside their stock;
the stock alone cannot distinguish cold pages parked harmlessly from active
thrashing.

## Cumulative counters

Kernel counters are monotonic totals, not gauges. Collectors convert every
cumulative counter to a per-second rate using the true monotonic interval at
collection time. The first sample after startup, a counter reset, or an invalid
interval is `not_yet_sampled`; it is never stored as a climbing level or a
numeric zero.

## Platform tiers

### Default disk volume inventory

The default disk inventory represents mounted, useful filesystems. Linux reads
`/proc/self/mountinfo` so each candidate retains its major:minor device
identity and mount root. It omits pseudo and overlay filesystems, snapshot
mount paths, duplicate mountpoints, and additional bind aliases for the same
device/root; when aliases remain, the shortest/root-most mount is preferred.
Capacity is read only after classification and deduplication. Native platform
collectors provide their volume/device identity where available. This inventory
policy does not prevent an explicit detail request from inspecting an eligible
mount, and it does not claim physical-device attribution for filesystem
capacity. Linux fixture tests cover mountinfo escaping, excluded filesystem
types and snapshots, and alias selection. Cross-compilation checks compilation
only; native host behavior still requires the named profile evidence in the
delivery record.

## Primary memory observation

The primary memory usage value is measured only when the platform backend can
read both total and available physical memory. Linux requires both `MemTotal` and `MemAvailable` from `/proc/meminfo` and rejects missing, inconsistent, or overflowing capacity values; a measured zero `MemAvailable` remains valid. Windows uses `GlobalMemoryStatusEx`. macOS uses `hw.memsize` and `host_statistics64(HOST_VM_INFO64)`; available bytes are `(free_count + inactive_count) * page_size`, matching the shared hostinventory estimate. Mach's free count already includes speculative pages, so they are not added again. This backend does not expose cached or buffered fields; those remain absent rather than measured zero.
Windows `GlobalMemoryStatusEx` does not provide cached or buffered memory, so
those detail fields are omitted rather than emitted as measured zero. A detail
field is present only when its source measured it; consumers must treat an
absent field as unavailable.

| Signal key | Meaning | Kind | Unit | Freshness | Required capability | Linux | macOS | Windows | Unsupported |
|---|---|---|---|---|---|---|---|---|---|
| usage_percent | Physical memory in use, calculated as total physical bytes minus currently available physical bytes. | gauge | percent | source observation time; stale after 2 memory collection intervals (20 seconds) | `memory.physical_total_and_available` | `/proc/meminfo MemTotal and MemAvailable` | `hw.memsize` plus host_statistics64 free/inactive pages | `GlobalMemoryStatusEx TotalPhys and AvailPhys` | no native physical-memory capacity backend |
| swap_used_percent | Bytes used as a percentage of native swap capacity; this stock does not establish current paging pressure without a flow signal. | gauge | percent | source observation time; stale after 2 memory collection intervals (20 seconds) | `memory.swap_capacity` | `/proc/meminfo SwapTotal and SwapFree` | `vm.swapusage total and available` | unsupported: GlobalMemoryStatusEx pagefile values are commit limits, not isolated swap capacity | no native swap-capacity source |

The executable memory signal catalog and tests must stay aligned with this
table. Linux observations retain the hostinventory source timestamp; Windows
observations use the direct `GlobalMemoryStatusEx` sample time. Missing source
time, inconsistent capacity, or unsupported backends cannot produce a
measured usage value.

## Network telemetry

DNS health belongs to Network Manager and is not measured by this collector.
Legacy DNS fields in `NetworkStatistics` are compatibility placeholders, not
observations; the UI must display the owning service instead of their zero
defaults.

Network detail uses two collection tiers. The steady cycle reads native TCP
state gauges and interface counters without subprocesses. TCP state rates are
signed changes in the state population, so a negative value means that state
is draining; they are `not_yet_sampled` only until the first valid consecutive
interval. Monotonic counter-derived rates remain `not_yet_sampled` on the first
sample or after a reset. All network rates require consecutive valid samples
no more than 20 seconds apart. A longer gap establishes a fresh baseline and
leaves the recovery interval pending instead of presenting an outage-spanning
average as a current rate. Interface rows are bounded by the current native
interface inventory.

Ownership and endpoint data are diagnostic snapshots, not steady metrics.
They enforce a top-N and duration limit, preserve aggregate connection totals
when permissions prevent attribution, and report coverage, truncation,
duration, and reasons. Endpoint summaries are classified and redacted; raw
addresses are not retained in history. Unsupported transport evidence carries
`MetricValue` provenance and a reason rather than a synthetic zero.

| Signal | Meaning | Unit | Freshness | Capability and source |
|---|---|---|---|---|
The executable catalog below defines the detailed observations and platform
refusals. Rates use signed changes for TCP state populations and non-negative
monotonic deltas for interface counters.

| Signal key | Meaning | Kind | Unit | Freshness | Required capability | Linux | macOS | Windows | Unsupported |
|---|---|---|---|---|---|---|---|---|---|
| `tcp_connections` | Current number of established TCP connections across IPv4 and IPv6 tables. | gauge | connections | source observation time; stale after 2 network collection intervals (20 seconds) | `network.tcp_state_tables` | `/proc/net/tcp + /proc/net/tcp6` | netstat -anv -p tcp state table | unsupported: TCP table enumeration is not enabled in this build | no readable native TCP state tables |
| `tcp_state_inventory` | Current TCP connections grouped by kernel state, including established, time-wait, close-wait, and listen. | gauge map | connections by state | source observation time; stale after 2 network collection intervals (20 seconds) | `network.tcp_state_tables` | `/proc/net/tcp + /proc/net/tcp6` | netstat -anv -p tcp state table | unsupported: TCP table enumeration is not enabled in this build | no readable native TCP state tables |
| `tcp_established_rate` | Signed change in established connection count per interval; negative values mean the count is draining. | gauge rate | connections/second | 2 valid TCP inventories no more than 20 seconds apart; longer gaps re-baseline as not_yet_sampled | `network.tcp_state_tables` | `/proc/net/tcp + /proc/net/tcp6 state delta` | netstat -anv -p tcp state table | unsupported: TCP table enumeration is not enabled in this build | no readable native TCP state tables |
| `tcp_time_wait_rate` | Signed change in time-wait connection count per interval; negative values mean the count is draining. | gauge rate | connections/second | 2 valid TCP inventories no more than 20 seconds apart; longer gaps re-baseline as not_yet_sampled | `network.tcp_state_tables` | `/proc/net/tcp + /proc/net/tcp6 state delta` | netstat -anv -p tcp state table | unsupported: TCP table enumeration is not enabled in this build | no readable native TCP state tables |
| `tcp_close_wait_rate` | Signed change in close-wait connection count per interval; negative values mean the count is draining. | gauge rate | connections/second | 2 valid TCP inventories no more than 20 seconds apart; longer gaps re-baseline as not_yet_sampled | `network.tcp_state_tables` | `/proc/net/tcp + /proc/net/tcp6 state delta` | netstat -anv -p tcp state table | unsupported: TCP table enumeration is not enabled in this build | no readable native TCP state tables |
| `bandwidth_in_mbps` | Aggregate inbound bytes across every native interface counter exposed by the host, converted to megabits per second. | rate | Mbps | 2 valid counter samples no more than 20 seconds apart; resets or longer gaps return not_yet_sampled | `network.interface_counters` | `/proc/net/dev all enumerated interfaces` | `netstat -ibn all enumerated interfaces` | `GetIfTable2Ex all enumerated interfaces` | no readable native interface counters |
| `bandwidth_out_mbps` | Aggregate outbound bytes across every native interface counter exposed by the host, converted to megabits per second. | rate | Mbps | 2 valid counter samples no more than 20 seconds apart; resets or longer gaps return not_yet_sampled | `network.interface_counters` | `/proc/net/dev all enumerated interfaces` | `netstat -ibn all enumerated interfaces` | `GetIfTable2Ex all enumerated interfaces` | no readable native interface counters |
| `per_interface_counters` | Native byte, packet, error, and drop counters scoped to each exposed interface; virtual and loopback interfaces may be included. | counter map | bytes, packets, errors, drops per interface | source observation time; stale after 2 network collection intervals (20 seconds) | `network.interface_counters.per_interface` | `/proc/net/dev` | `netstat -ibn link rows (drops unavailable, zero; transmit drops unavailable)` | `GetIfTable2Ex` | no per-interface counter inventory |
| `per_interface_rates` | Inbound and outbound byte and packet counter deltas for each interface; first samples and counter resets remain pending. Raw rows persist in each network collector cycle; bucketed timeline hydration keeps interface identity, per-rate state, source, units, cycle and observation time. The UI shows the selected interface packet trend and report coverage retains per-interface signal sources and observed span. Per-interface alert thresholds are not currently defined. | rate map | bytes/second, packets/second per interface | 2 valid per-interface counter samples no more than 20 seconds apart; resets or longer gaps return not_yet_sampled | `network.interface_counter_rates.per_interface` | `/proc/net/dev counter deltas` | `netstat -ibn counter deltas` | `GetIfTable2Ex counter deltas` | no per-interface counter inventory |
| `ephemeral_tcp_port_use` | TCP socket entries whose local port is in the configured ephemeral range; this count does not by itself establish unique port capacity. | gauge | socket entries and configured port numbers | unavailable until unique allocation-valid occupancy can be measured | `network.ephemeral_port_occupancy` | unsupported: prior estimate used a hard-coded range and counted socket entries, not unique occupied ports | unsupported: no allocation-valid occupancy backend | unsupported: no allocation-valid occupancy backend | no allocation-valid unique occupancy backend |

The shared scope is the sum of native interface counters exposed by the host,
not a selected physical adapter or physical-wire throughput. Stacked virtual
interfaces can count the same traffic at multiple layers, and operating
systems can expose different interface inventories. The source accompanies
each observation; cross-machine traffic comparisons require checking those
inventories and should not be treated as capacity utilization.

TCP state-rate provenance identifies the TCP table delta independently from
the aggregate interface-counter source. Both sources and their observation
times remain attached to current and SQLite-hydrated history metric states;
report coverage uses those hydrated states rather than inferring a source from
the collector family.

The current established-connection gauge uses the TCP state inventory source
as well. Current snapshots, timeline hydration, alerts, and report coverage
must not attribute this gauge to the interface-counter mechanism.

Ingress and egress bandwidth are `MetricValue` observations in
`NetworkMetrics`. The compatibility Mbps scalars are not authoritative: the
first counter sample, a reset, or a failed native read remains pending or
failed. A measured zero is valid only after two ordered counter samples, and
the state retains its source, Mbps unit, observation time, and freshness.
The same states are persisted in current metrics and timeline samples, so
history charts and report coverage can distinguish zero traffic from a gap.

Current and detailed TCP state inventories, interface counters, and rates are
current only when their source observation time is present, not in the future,
and no older than two network collection intervals (20 seconds). The monitor's
clock-aware freshness pass marks missing or future times failed and older
observations stale, with no numeric value exposed. Historical timeline points
retain their original observation state and time; age alone does not relabel a
valid historical sample as stale.

The network detail keeps an ephemeral-port row, but current host backends
report it as `unsupported` with provenance and observation time. The retired
Linux estimate used a hard-coded port range, counted socket entries rather than
uniquely occupied local ports, and hid procfs read failures as zero. Those
values cannot establish available port capacity. No numeric values are
published until a platform-specific, allocation-valid measurement is
implemented.

## Process snapshot signals

The process panel is a point-in-time native process-table scan. Its typed
summary counts are persisted with their collection cycle and projected into
the metrics timeline and report coverage; no process-count alert thresholds
are currently defined. Its source timestamp is the collector observation
time, persisted separately from the enclosing scheduler cycle time; current
and historical projections use that same snapshot timestamp. The UI withholds
live counts and rows when that timestamp is invalid or older than two
60-second detail refresh intervals. Count fields use typed
`MetricValue` states, so a missing count cannot project as zero. Process detail
lists are bounded and inherit the same scan source and time.

| Signal key | Meaning | Kind | Unit | Freshness | Required capability | Linux | macOS | Windows | Unsupported |
|---|---|---|---|---|---|---|---|---|---|
| `total_process_count` | Number of process entries in one native process-table snapshot. | gauge | processes | snapshot time; UI hides after 2 detailed refresh intervals (120 seconds) | `process.snapshot` | `/proc` process table | `KERN_PROC` process table | Toolhelp process snapshot | native process sampler unavailable |
| `zombie_count` | Number of process-table entries in zombie state; detail rows are bounded to 10. | gauge | processes | same process snapshot as total_process_count | `process.snapshot.state` | `/proc/<pid>/stat` | `KERN_PROC P_stat zombie state` | unsupported: Toolhelp has no zombie process state | native process state unavailable |
| `high_thread_process_count` | Number of process rows with more than 20 threads. | derived_gauge | processes | same process snapshot as total_process_count | `process.snapshot.threads` | `/proc/<pid>/status Threads` | `proc_pidinfo PROC_PIDTASKINFO` thread count | native process thread count | native process thread counts unavailable |
| `high_thread_processes` | Process rows with more than 20 threads; the list is bounded to 5. | derived_snapshot | processes and threads | same process snapshot as total_process_count | `process.snapshot.threads` | `/proc/<pid>/status Threads` | `proc_pidinfo PROC_PIDTASKINFO` thread count | native process thread count | native process thread counts unavailable |
| `leak_candidate_count` | Count from a supported resource-leak candidate detector; no detector is implemented in this build. | gauge | processes | unsupported until a detector is implemented | `process.leak_detector` | unsupported: no leak detector | unsupported: no leak detector | unsupported: no leak detector | resource leak candidate detection is not implemented |

`process_catalog.go` is the executable counterpart for these meanings,
units, freshness and native capabilities. An empty leak-candidate array is not
evidence of zero candidates; the typed count remains unsupported. Process
termination is not an enabled action in this build.

## CPU signal catalog

Signal keys are stable API vocabulary. A refusal is an observation with a
mechanism-specific reason and no numeric value; it is never represented by
zero. `planned` is not permitted in the shipped catalog.

| Signal key | Meaning | Kind | Unit | Freshness | Required capability | Tier | Linux | macOS | Windows | Unsupported |
|---|---|---|---|---|---|---:|---|---|---|---|
| usage_percent | Share of elapsed CPU time spent non-idle. | gauge | percent | cycle; at most 2 collection intervals | `cpu.counters` | 1 | `/proc/stat` | `Mach host_processor_info` (CGO required) | `GetSystemTimes` | no native CPU backend |
| mode_breakdown | CPU elapsed time split by kernel-reported execution mode. | gauge | percent by mode | cycle; at most 2 intervals | `cpu.mode_counters` | 1 | `/proc/stat` user/nice/system/idle/iowait/irq/softirq/steal | Mach; user/system/idle/nice only | `GetSystemTimes`; user/system/idle only | no native CPU backend |
| load_average | Runnable plus uninterruptible work averaged over the native interval. | gauge | load | cycle; at most 2 intervals | `cpu.load_average` | 1 | `/proc/loadavg` | `vm.loadavg` | refuse: no Unix load average | no load backend |
| normalized_load_1 | One-minute load divided by online logical processor count. | derived_gauge | load/core | cycle; at most 2 intervals | `cpu.load_average+cpu.processor_count` | 1 | derived from `/proc/loadavg` and core count | derived from `vm.loadavg` and core count | refuse: no load source | no load backend |
| normalized_load_5 | Five-minute load divided by online logical processor count. | derived_gauge | load/core | cycle; at most 2 intervals | `cpu.load_average+cpu.processor_count` | 1 | derived from `/proc/loadavg` and core count | derived from `vm.loadavg` and core count | refuse: no load source | no load backend |
| run_queue_depth | Runnable processes reported by the native scheduler snapshot. | gauge | processes | cycle; at most 2 intervals | `cpu.run_queue` | 1 | `/proc/loadavg` running field | refuse: no runnable-process field | refuse: no native runnable-process counter | no run-queue backend |
| context_switches_per_second | Kernel context switches during the collection interval. | rate | per second | 2 samples; reset is `not_yet_sampled` | `cpu.context_switch_counter` | 1 | `/proc/stat ctxt` | refuse: no public counter | refuse: PDH not enabled | no counter backend |
| interrupts_per_second | Kernel interrupts during the collection interval. | rate | per second | 2 samples; reset is `not_yet_sampled` | `cpu.interrupt_counter` | 1 | `/proc/stat intr` | refuse: no public counter | refuse: PDH not enabled | no counter backend |
| cpu_psi_some_avg10 | Time in the last 10 seconds when at least one task stalled for CPU. | gauge | percent | native window; at most 2 intervals | `linux.cpu_pressure_stall` | 1 | `/proc/pressure/cpu` | refuse: PSI is Linux-specific | refuse: PSI is Linux-specific | no PSI backend |
| cpu_psi_full_avg10 | Time in the last 10 seconds when all non-idle tasks stalled for CPU. | gauge | percent | native window; at most 2 intervals | `linux.cpu_pressure_stall` | 1 | `/proc/pressure/cpu` | refuse: PSI is Linux-specific | refuse: PSI is Linux-specific | no PSI backend |
| per_core_utilization | Non-idle CPU time for each logical processor. | gauge | percent/core | cycle; at most 2 intervals | `cpu.per_core_counters` | 2 | `/proc/stat cpuN` | `host_processor_info` (CGO required) | PDH processor instances | no per-core backend |
| core_imbalance_index | Busiest minus least-busy logical processor utilization. | derived_gauge | percentage points | per-core cycle; at most 2 intervals | `cpu.per_core_counters` | 2 | derived from cpuN | derived from processor info | derived from PDH instances | no per-core backend |
| quota_throttling | Quota throttled time and periods for the constrained workload. | interval | count and percent | quota interval; reset is `not_yet_sampled` | `cpu.quota_counters` | 2 | cgroup v2 `cpu.stat`/`cpu.max` | refuse: no cgroup backend | refuse: job-object backend not enabled | no quota backend |
| frequency_derate_ratio | Current CPU frequency divided by the reported maximum frequency. | derived_gauge | ratio | cycle; at most 2 intervals | `cpu.frequency_telemetry` | 2 | sysfs scaling frequency | refuse: no public frequency backend | refuse: performance counter not enabled | no frequency backend |
| thermal_temperature_celsius | Hottest readable host thermal sensor temperature; this is not proof of CPU throttling. | gauge | celsius | source graph time; stale after 2 CPU collection intervals | `host.thermal_sensors` | 2 | hwmon and thermal zones | refuse: thermal join not enabled | refuse: thermal backend not enabled | no thermal backend |
| thermal_trip_point_celsius | Nearest declared thermal trip point at or above the hottest readable host thermal sensor; it is not a throttle verdict. | gauge | celsius | source graph time; stale after 2 CPU collection intervals | `host.thermal_sensors` | 2 | hwmon and thermal zones | refuse: thermal join not enabled | refuse: thermal backend not enabled | no thermal backend |
| thermal_throttle_evidence | Native count of CPU thermal-throttle events currently asserted; temperature alone is not this signal. | gauge | count | source counter time; backend not implemented | `cpu.thermal_throttle_counter` | 2 | refuse: no CPU throttle counter backend | refuse: no CPU throttle counter backend | refuse: no CPU throttle counter backend | no native CPU thermal throttle counter backend |
| fork_rate | New process forks during the collection interval. | rate | per second | 2 samples; reset is `not_yet_sampled` | `process.fork_counter` | 3 | existing fork-rate collector | refuse: counter unavailable | refuse: counter unavailable | no fork counter backend |
| process_cpu_seconds | CPU time accumulated by a process identity. | counter | seconds | current sample; identity includes start time | `process.cpu_sampler` | 3 | process CPU ticks | refuse: sampler unavailable | refuse: sampler unavailable | no process sampler backend |
| historical_process_cpu | CPU utilization reconstructed from retained process rollups. | historical_gauge | percent | sample time and configured retention | `process.cpu_rollups` | 3 | persisted process rollups | persisted process rollups | persisted process rollups | no historical store |

The collector's executable catalog and tests must stay aligned with this table.

## Memory-pressure signal catalog

Pressure levels are derived from these typed observations. A host may have
different capabilities; each absent source remains explicitly unsupported or
failed. Counter-derived flows require two valid samples, while stocks and
rolling-window gauges use the collection freshness budget.

| Signal key | Meaning | Kind | Unit | Freshness | Required capability | Linux | macOS | Windows | Unsupported |
|---|---|---|---|---|---|---|---|---|---|
| psi_some_avg10 | Time in the last 10 seconds when at least one task stalled for memory. | gauge | percent | native avg10 window; at most 2 collection intervals | `linux.memory_pressure_stall` | `/proc/pressure/memory some avg10` | unsupported: PSI is Linux-specific | unsupported: PSI is Linux-specific | no PSI backend |
| psi_some_avg60 | Time in the last 60 seconds when at least one task stalled for memory. | gauge | percent | native avg60 window; at most 2 collection intervals | `linux.memory_pressure_stall` | `/proc/pressure/memory some avg60` | unsupported: PSI is Linux-specific | unsupported: PSI is Linux-specific | no PSI backend |
| psi_some_avg300 | Time in the last 300 seconds when at least one task stalled for memory. | gauge | percent | native avg300 window; at most 2 collection intervals | `linux.memory_pressure_stall` | `/proc/pressure/memory some avg300` | unsupported: PSI is Linux-specific | unsupported: PSI is Linux-specific | no PSI backend |
| psi_some_total_us | Cumulative microseconds with at least one task stalled for memory. | counter | microseconds | monotonic total; reset starts a new baseline | `linux.memory_pressure_stall` | `/proc/pressure/memory some total` | unsupported: PSI is Linux-specific | unsupported: PSI is Linux-specific | no PSI backend |
| psi_full_avg10 | Time in the last 10 seconds when all non-idle tasks stalled for memory. | gauge | percent | native avg10 window; at most 2 collection intervals | `linux.memory_pressure_stall` | `/proc/pressure/memory full avg10` | unsupported: PSI is Linux-specific | unsupported: PSI is Linux-specific | no PSI backend |
| psi_full_avg60 | Time in the last 60 seconds when all non-idle tasks stalled for memory. | gauge | percent | native avg60 window; at most 2 collection intervals | `linux.memory_pressure_stall` | `/proc/pressure/memory full avg60` | unsupported: PSI is Linux-specific | unsupported: PSI is Linux-specific | no PSI backend |
| psi_full_avg300 | Time in the last 300 seconds when all non-idle tasks stalled for memory. | gauge | percent | native avg300 window; at most 2 collection intervals | `linux.memory_pressure_stall` | `/proc/pressure/memory full avg300` | unsupported: PSI is Linux-specific | unsupported: PSI is Linux-specific | no PSI backend |
| psi_full_total_us | Cumulative microseconds with all non-idle tasks stalled for memory. | counter | microseconds | monotonic total; reset starts a new baseline | `linux.memory_pressure_stall` | `/proc/pressure/memory full total` | unsupported: PSI is Linux-specific | unsupported: PSI is Linux-specific | no PSI backend |
| swap_in_bytes_per_second | Bytes moved from swap files during the collection interval. | rate | bytes per second | requires 2 valid counter samples; reset returns not_yet_sampled | `memory.swap_in_counter` | `/proc/vmstat pswpin × page size` | `host_statistics64 swapins` delta × page size | unsupported: page-input counters include mapped-file reads | no native swap-in counter |
| swap_out_bytes_per_second | Bytes moved to swap files during the collection interval. | rate | bytes per second | requires 2 valid counter samples; reset returns not_yet_sampled | `memory.swap_out_counter` | `/proc/vmstat pswpout × page size` | `host_statistics64 swapouts` delta × page size | unsupported: no isolated pagefile-write counter | no native swap-out counter |
| major_faults_per_second | Major page faults during the collection interval. | rate | per second | requires 2 valid counter samples; reset returns not_yet_sampled | `memory.major_fault_counter` | `/proc/vmstat pgmajfault` | unsupported: native binding unavailable | unsupported: no system-wide major-fault counter | no major-fault counter |
| page_ins_per_second | Native pages read into memory during the collection interval; this can include mapped-file reads. | rate | pages per second | requires 2 valid counter samples; reset returns not_yet_sampled | `memory.page_in_counter` | unsupported: no equivalent isolated counter | `host_statistics64 pageins` | `PDH Memory Pages Input/sec` | no page-in counter |
| page_reads_per_second | Native pages read from storage during the collection interval; this can include mapped-file reads. | rate | pages per second | requires 2 valid counter samples; reset returns not_yet_sampled | `memory.page_read_counter` | unsupported: no equivalent isolated counter | unsupported: no public counter in this build | `PDH Memory Pages Reads/sec` | no page-read counter |
| compressions_per_second | Memory pages compressed during the collection interval. | rate | per second | requires 2 valid counter samples; reset returns not_yet_sampled | `memory.compression_counter` | unsupported: no native counter | `host_statistics64 pages_compressed` | unsupported: no native compression counter | no compression counter |
| decompressions_per_second | Memory pages decompressed during the collection interval. | rate | per second | requires 2 valid counter samples; reset returns not_yet_sampled | `memory.decompression_counter` | unsupported: no native counter | `host_statistics64 pages_decompressed` | unsupported: no native decompression counter | no decompression counter |
| paging_file_usage_percent | Current paging-file space in use. | gauge | percent | current sample; at most 2 collection intervals | `windows.paging_file_usage` | unsupported: no paging-file usage gauge | unsupported: vm.swapusage is surfaced by the separate memory collector | `PDH paging-file usage` | no paging-file usage backend |
| commit_charge_percent | Committed virtual memory divided by the system commit limit. | derived_gauge | percent | current sample; at most 2 collection intervals | `windows.commit_limit` | unsupported: no portable commit-limit gauge | unsupported: no portable commit-limit gauge | `GlobalMemoryStatusEx` commit/limit | no commit-limit backend |
| native_pressure_level | Platform-native categorical low-memory pressure indication. | enum | native level | current sample; at most 2 collection intervals | `memory.native_pressure_level` | unsupported: derived level uses PSI and swap-in | `kern.memorystatus_vm_pressure_level` | `LowMemoryResourceNotification` | no native pressure-level backend |

`memory_pressure_catalog.go` is the executable source for this table's ordered
signal names, units, meaning, temporal behavior, capabilities and host source
disposition. Tests keep the table aligned with the collector catalog.

| Tier | Signal | Linux | macOS | Windows |
|---|---|---|---|---|
| 1 | paging and major-fault rates | `/proc/vmstat` | explicit unsupported in this build (native binding unavailable) | PDH or explicit unsupported |
| 1 | per-process swap and major faults | `/proc/<pid>` | explicit unsupported in this build (native binding unavailable) | native process API or explicit unsupported |
| 2 | memory pressure | PSI | memorystatus | explicit unsupported |
| 3 | fragmentation and compaction | `/proc/buddyinfo` and vmstat | unsupported | unsupported |

Unsupported capabilities carry a reason and no numeric key. A zero is valid
only when the platform actually measured zero.

The Linux buddyinfo detail map is keyed by both NUMA node and zone (for
example, `Node 0 · Normal`). Repeated zone names on different nodes must remain
distinct through collection and projection; the detail view presents each
zone's allocation-order counts without exposing the serialized kernel array.

## Disk signal catalog

| Signal key | Meaning | Kind | Unit | Freshness | Capability | Linux | macOS | Windows | Unsupported |
|---|---|---|---|---|---|---|---|---|---|
| `root_filesystem_capacity` | Capacity of the filesystem containing the system root path, using bytes available to an unprivileged writer for utilization. | gauge | bytes and percent | current collection cycle; at most 2 disk collection intervals | `filesystem.capacity` | `statfs(/)` | `statfs(/)` | `GetDiskFreeSpaceExW(C:\)` | no native statfs or volume-capacity backend |
| `file_descriptors` | Allocated system-wide file handles minus unused preallocated handles, divided by the system file-handle limit. | gauge | handles and percent | current collection cycle; at most 2 disk collection intervals | `file_handle_capacity` | `/proc/sys/fs/file-nr + /proc/sys/fs/file-max` | `sysctl kern.num_files + kern.maxfiles` | unsupported: no system-wide kernel handle counter | unsupported: no native counter |
| `inotify_watchers` | Per-user inotify watch and instance utilization relative to kernel limits. | gauge | watches, instances, and percent | unavailable until unique kernel instances and owner UIDs can be identified | `linux.inotify_inventory` | unsupported: proc fdinfo cannot reliably attribute owner UID or deduplicate shared descriptors | unsupported: inotify is Linux-specific | unsupported: inotify is Linux-specific | unsupported: no inotify backend |

Malformed file-handle counters and filesystem reads produce `failed`
observations with a reason and no numeric values; the UI must render them as
unavailable. Inotify is deliberately withheld because a visible-process
sum divided by a per-user limit can be materially wrong, even when every
fdinfo file is readable. These diagnostic capacity fields are supplementary
evidence; they do not establish disk health by themselves.

`disk_catalog.go` is the executable counterpart for the table's meaning, kind,
unit, freshness, capability, and per-platform mechanism/refusal.

On-demand `GetDiskDetail` also returns the mounted-filesystem inventory, including
external volumes exposed by the host: Linux `/proc/mounts`, macOS `getfsstat`,
and Windows volume enumeration with each volume's drive-letter or directory
mount paths (the volume GUID is retained when there is no path). The root mount
is listed first. Each row carries `status`, reason, source, and observation
time. Rows also carry the native filesystem type when available, so system
filesystems, local formats, and network formats are easier to distinguish
during investigation. A capacity read failure remains a visible failed row
with no capacity numbers; a Windows mount-path enumeration failure remains a
failed row for that volume without hiding sibling volumes. Failures are not
silently omitted or rendered as 0% used. This inventory is requested on demand
and is not added to the steady collection cycle.

### Physical-device storage I/O

These observations are collected independently from filesystem capacity.
Physical-device totals cannot attribute activity to a mount or process. Linux
uses the whole physical-device inventory from `/sys/block` and `/proc/diskstats`,
excludes partitions and virtual/stacked devices, interprets sectors as 512-byte
units, and refuses partial or malformed inventories. Rates use decimal MB/s
and the actual elapsed time between two valid samples. Counter resets or an
inventory change require a new baseline. Other platforms report these signals
unsupported until a native backend exists.

| Signal key | Meaning | Kind | Unit | Freshness | Required capability | Linux | macOS | Windows | Unsupported |
|---|---|---|---|---|---|---|---|---|---|
| `disk_read_rate` | Aggregate bytes read from enumerated physical devices over the measured counter interval; it is not mount or process attribution. | rate | MB/s (decimal) | requires two valid `/proc/diskstats` samples at least 1 second apart; reset or inventory change returns `not_yet_sampled`; consumers mark older than 2 collection intervals stale | `linux.physical_disk_io_counters` | `/sys/block` inventory + `/proc/diskstats` 512-byte sectors | IOKit IOBlockStorageDriver byte counters for physical media | unsupported: no physical disk counter backend | no supported physical disk counter backend |
| `disk_write_rate` | Aggregate bytes written to enumerated physical devices over the measured counter interval; it is not mount or process attribution. | rate | MB/s (decimal) | requires two valid `/proc/diskstats` samples at least 1 second apart; reset or inventory change returns `not_yet_sampled`; consumers mark older than 2 collection intervals stale | `linux.physical_disk_io_counters` | `/sys/block` inventory + `/proc/diskstats` 512-byte sectors | IOKit IOBlockStorageDriver byte counters for physical media | unsupported: no physical disk counter backend | no supported physical disk counter backend |
| `disk_queue_depth` | Current in-flight requests across enumerated physical devices; it is not a per-mount queue. | gauge | requests | source observation time; consumers mark older than 2 collection intervals stale | `linux.physical_disk_io_counters` | `/sys/block` inventory + `/proc/diskstats` in-flight requests | unsupported: no physical disk counter backend | unsupported: no physical disk counter backend | no supported physical disk counter backend |

`infrastructure.StorageIOSignals` is the executable source for these signal
meanings, units, freshness, and platform dispositions. CPU I/O-wait remains a
CPU mode observation and is not duplicated as a storage-provider signal.

## GPU signal catalog

| Signal key | Meaning | Kind | Unit | Freshness | Required capability | Linux | macOS | Windows | Unsupported |
|---|---|---|---|---|---|---|---|---|---|
| `total_usage_percent` | Arithmetic mean GPU utilization across telemetry-capable devices; it is not summed capacity or whole-machine utilization. | gauge | percent | nvidia-smi inventory observation time; API marks older than 2 configured GPU collection intervals (30 seconds by default) stale; inventory refresh failure marks stale immediately | `gpu.vendor_utilization` | `nvidia-smi utilization.gpu` | IOAccelerator PerformanceStatistics Device Utilization % | `nvidia-smi utilization.gpu` | no supported GPU telemetry backend or no telemetry-capable device |
| `average_temperature_c` | Arithmetic mean temperature across devices that report a GPU temperature; zero is a valid measured temperature. | gauge | celsius | same nvidia-smi inventory observation time as GPU utilization | `gpu.device_temperature` | `nvidia-smi temperature.gpu` | unsupported: IOAccelerator exposes no GPU temperature | `nvidia-smi temperature.gpu` | no device temperature field is exposed |
| `total_memory_mb` | Sum of dedicated VRAM capacity across enumerated telemetry devices; unavailable unless every device reports capacity. | gauge | megabytes | same nvidia-smi inventory observation time as GPU utilization | `gpu.dedicated_memory_capacity` | `nvidia-smi memory.total` | IOAccelerator VRAM,totalMB and in-use memory when exposed | `nvidia-smi memory.total` | a device lacks dedicated memory telemetry |
| `used_memory_mb` | Sum of dedicated VRAM in use across enumerated telemetry devices; unavailable unless every device reports usage. | gauge | megabytes | same nvidia-smi inventory observation time as GPU utilization | `gpu.dedicated_memory_usage` | `nvidia-smi memory.used` | IOAccelerator VRAM,totalMB and in-use memory when exposed | `nvidia-smi memory.used` | a device lacks dedicated memory telemetry |

`gpu_catalog.go` is the executable counterpart for these typed summary states.
Per-device summary rows are emitted only when utilization and dedicated-memory
fields are all measured; invalid or unsupported values cannot fall back to zero.
The per-device rows remain a bounded snapshot from the same vendor inventory;
optional fan, power, clock, and process-occupancy fields are absent when their
native query does not expose them. GPU process occupancy uses the separate
`hostinventory/nvidia_gpu_processes` query and its own observation time. A
stale GPU inventory omits current numeric/device readings while retaining its
original observation time and explicit stale state. Identity-only GPU records
are not utilization measurements.

The UI independently withholds measured GPU summaries older than 30 seconds,
rejects an observation age that differs from the timestamp by more than one
collector interval, and checks utilization in the 0–100 percent domain. This
consumer guard mirrors the native 15-second cadence; the API state remains
authoritative for supported, failed, and unsupported capabilities.
