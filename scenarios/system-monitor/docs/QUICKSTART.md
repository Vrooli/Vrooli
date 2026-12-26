# Getting started with Vega

## Check this machine

Open **Overview**. If monitoring is off, choose **Start monitoring** when
you are ready to collect local readings. Leave the app open for the first
samples. Choose **Memory** to see its history. A gap means Vega lacks
evidence for that time. Open **Workloads** to see current consumers.

## Ask a coding agent

On this machine, open **Ask a coding agent** in Overview.

- **Without the CLI**, choose **Slowdown** and select **Use a snapshot
  without the CLI** once local readings are available. Review the values and
  UTC times, then choose **Copy prompt**. If clipboard access is denied,
  select and copy the text manually. Paste it into your agent and add what
  you were doing when the slowdown happened. The snapshot stays fixed as
  readings change. Clear and reselect the option for a new sample.
- **With the CLIs**, check that both tools target the intended local
  installation. Choose **Slowdown**, **Storage** or **Job fit**. To reuse
  these checks, choose **Skill** and save the download under
  `vega-machine-check/SKILL.md` in your agent’s skills directory. Ask
  “Use vega-machine-check before my next build.”
- **For one or more jobs**, open **Plan**. Choose **Plan a job** or an example
  to open a compact composer: enter the command, adjust resources/start/repeat
  while the live preview shows the capacity timeline with the job's load
  stacked on the forecast. **Add to plan** puts it on the schedule; **Add
  another job** builds a multi-job plan. Drag a job block along its row's time
  track (or use the arrow keys) to reschedule it in 15-minute steps; **Undo**
  and **Confirm** appear outside the form. Click a row to edit all settings.
  **Copy agent prompt** (or **Preview prompt**) hands the ready jobs to your
  agent to queue with `vrooli capacity defer`. Nothing starts, is reserved or
  is ordered by the preview. One unified **Plan** view puts the current
  Memory / CPU / GPU memory tiles first, then the live capacity timeline with
  real queued work and planned runs, plain-language insights about reserved
  space, extra GPU use and good times for heavy work, then the weekly rhythm,
  forecast and a details card for reservations, policy and run history.

Snapshot prompts omit names, paths and logs. Measurements and timestamps
can still reveal work patterns. Review them before sharing with an external
service. For troubleshooting, follow the [support checklist](operations/RUNBOOK.md#support-diagnostics).

## Run from a Vrooli checkout

Use the repository toolchain and the Vrooli CLI. From the repository root run

```bash
make -C scenarios/system-monitor start
vrooli scenario wait system-monitor
vrooli scenario port system-monitor UI_PORT
system-monitor health
```

Open the reported UI port on localhost. A healthy service can still have
collection paused. Check the monitoring control in Vega.

## Read-only checks

```bash
system-monitor status
system-monitor metrics current --json
system-monitor metrics process-timeline --window 5m --rank cpu --json
system-monitor metrics storage --json
system-monitor alerts --json
vrooli capacity usage --json
system-monitor capacity check --cpu-millis 1000 --memory-mib 1024 --duration-minutes 20 --json
```

The example checks one CPU core and 1 GiB for 20 minutes. Replace those
values with your job requirements. Keep raw command output private.

To stop a checkout you started, run `make -C scenarios/system-monitor stop`
from the repository root.

## Next Steps

- [Architecture Overview](concepts/ARCHITECTURE.md)
- [API Endpoints Reference](reference/api-endpoints.md)
- [CLI Commands Reference](reference/cli-commands.md)
- [Configuration Reference](reference/configuration.md)
- [Troubleshooting](guides/troubleshooting.md)
