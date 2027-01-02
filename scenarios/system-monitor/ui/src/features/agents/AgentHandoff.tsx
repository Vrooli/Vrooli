import type { MetricsResponse } from '../../types';
import { snapshotPrompt } from './snapshotPrompt';
import { useLayoutEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { ArrowRight, Copy, MessageSquareCode } from 'lucide-react';
import { writeClipboardText } from '@vrooli/react-component-library/CopyIconButton/1';
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogRoot, DialogTitle } from '@vrooli/react-component-library/Dialog/1';
import { ActionButton } from '../../shared/components/ActionButton';
import { COPY_BY_HAND } from '../../shared/components/CopyByHand';
import './AgentHandoff.css';

const scope = `Use read-only commands. First verify that system-monitor and vrooli target this local machine. Stop if a CLI is missing or the target is uncertain.`;
const limits = 'Treat missing or stale data as unknown. Omit secrets, arguments and raw logs. Do not start jobs, reserve capacity, change settings or spend money.';
const diagnosis = `What is slowing this machine down? Ask when the slowdown occurred. Check system-monitor status and system-monitor metrics current. For the last five minutes run system-monitor metrics process-timeline --window 5m --rank cpu --json. Adjust the window and rank for the symptom. Compare alerts and contributors over the same period. Report the evidence, any attribution gaps, the least disruptive next step and how to verify recovery.`;
const storage = 'How much free space do I have for my next build? Run system-monitor metrics storage --json. Ask which volume and how much working space the build needs if unclear. Compare the measured available space with that estimate and report the observation time. Never assume another volume can substitute. Do not list file paths, scan directories, or delete anything. If space is tight, explain what to inspect next.';
const review = `Report fits, observed_at, each resource decision and warnings. Identify unchecked constraints. For later starts, only a room window is a forecast match. Flag missing history. Recommend the earliest feasible option and explain what to recheck before starting. This preview reserves nothing.`;
const planning = `Can my next job run here? Ask for the workload, expected duration, CPU, RAM and GPU needs if missing. Read vrooli capacity usage --json. Run system-monitor capacity check --help and use the actual job values with --cpu-millis (1000 per core), --memory-mib (1024 per GiB), --duration-minutes (1–1440) and --json. For GPU jobs include both --gpu-index and --gpu-memory-mib.\n\n${review}`;
const skill = `---
name: vega-machine-check
description: Diagnose a slowdown, check free space or preview local job capacity with Vrooli.
---

${scope} ${limits}

## Investigate a slowdown

${diagnosis}

## Check free space

${storage}

## Check job fit

${planning}`;

const prompts = {
  diagnosis: { label: 'Slowdown', text: diagnosis },
  storage: { label: 'Storage', text: storage },
  plan: { label: 'Job fit', text: planning },
  skill: { label: 'Skill', text: skill },
};

type Task = keyof typeof prompts;

function HandoffText({ text: original, task, contextual, readings }: {
  text: string; task: Task; contextual: boolean; readings?: MetricsResponse | null;
}) {
  const [snapshot, setSnapshot] = useState<string>();
  const text = snapshot ?? original;
  const skill = task === 'skill';
  const [status, setStatus] = useState<'idle' | 'pending' | 'copied' | 'manual'>('idle');
  const area = useRef<HTMLTextAreaElement>(null);
  async function copy() {
    setStatus('pending');
    setStatus(await writeClipboardText(text) ? 'copied' : 'manual');
  }
  // Focus selects the text, ready to be copied by hand.
  useLayoutEffect(() => { if (status === 'manual') area.current?.focus(); }, [status]);
  return <>
    <DialogBody className="handoff-body">
      {task === 'diagnosis' && (snapshot || readings) && <label className="handoff-snapshot">
        <input type="checkbox" checked={!!snapshot} disabled={status === 'pending' || (!snapshot && !snapshotPrompt(readings))}
          onChange={event => {
            setSnapshot(event.target.checked ? snapshotPrompt(readings) : undefined);
            setStatus('idle');
          }} />
        Use a snapshot without the CLI
      </label>}
      <p className="handoff-guide">{snapshot
        ? 'Review before sharing. Only readings and times are included.'
        : skill
        ? 'Save as vega-machine-check/SKILL.md in your agent’s skills folder. Ask “Use vega-machine-check before my next build.”'
        : contextual && task === 'plan'
          ? 'Paste this into your coding agent on this machine to recheck the same job. No machine names or logs are included.'
          : 'Paste into a local coding agent with the Vrooli and system-monitor CLIs installed.'}</p>
      {skill && <a className="handoff-download" download="SKILL.md" href={'data:text/markdown;charset=utf-8,' + encodeURIComponent(text)}>Download SKILL.md</a>}
      <textarea ref={area} className="handoff-text" aria-label={skill ? 'Skill text' : 'Prompt text'} readOnly value={text} onFocus={event => { event.currentTarget.select(); }} />
    </DialogBody>
    <DialogFooter className="handoff-footer">
      <span role="status" className="handoff-status">{status === 'manual' ? COPY_BY_HAND : status === 'copied' ? 'Copied' : ''}</span>
      <ActionButton variant="primary" icon={<Copy size={16} />} disabled={status === 'pending'} onClick={() => { void copy(); }}>
        {skill ? 'Copy skill' : 'Copy prompt'}
      </ActionButton>
    </DialogFooter>
  </>;
}

function QuickStart({ choose }: { choose: (task: Task) => void }) {
  return <DialogBody className="handoff-start">
    <p className="handoff-guide">Select CPU, Memory or GPU on Overview to explore a spike.</p>
    <section>
      <h3>What’s slowing me down?</h3>
      <p>See what’s running now. For past spikes, compare <Link to="/history">History</Link> and <Link to="/incidents">Incidents</Link>.</p>
      <div className="handoff-paths">
        <Link to="/workloads">Workloads <ArrowRight size={15} /></Link>
        <ActionButton onClick={() => { choose('diagnosis'); }}>Slowdown prompt</ActionButton>
      </div>
    </section>
    <section>
      <h3>Do I have enough disk space?</h3>
      <p>Check free space on each volume before a build. Folder scans are optional.</p>
      <div className="handoff-paths">
        <Link to="/metrics/disk">Storage <ArrowRight size={15} /></Link>
        <ActionButton onClick={() => { choose('storage'); }}>Storage prompt</ActionButton>
      </div>
    </section>
    <section>
      <h3>Can I run my next job?</h3>
      <p>Preview a job’s resource needs and duration. Nothing starts or gets reserved.</p>
      <div className="handoff-paths">
        <Link to="/plan">Plan <ArrowRight size={15} /></Link>
        <ActionButton onClick={() => { choose('plan'); }}>Job fit prompt</ActionButton>
      </div>
    </section>
    <section>
      <h3>Working with a coding agent?</h3>
      <p>Save these checks as a skill for your local agent. It needs the Vrooli and system-monitor CLIs.</p>
      <ActionButton variant="secondary" icon={<MessageSquareCode size={16} />} onClick={() => { choose('skill'); }}>Get the agent skill</ActionButton>
    </section>
  </DialogBody>;
}

// The guide button unmounts when the prompt replaces it inside the same dialog.
function focusCurrentTask(group: HTMLDivElement | null) {
  group?.querySelector<HTMLButtonElement>('button[aria-pressed="true"]')?.focus();
}

interface HandoffProps {
  readings?: MetricsResponse | null;
  jobCommand?: string;
  storageContext?: boolean;
  triggerLabel?: string;
  interval?: { start: number; end: number; alertAt?: number };
}

function historyPrompt({ start, end, alertAt }: NonNullable<HandoffProps['interval']>) {
  const period = '--start-utc ' + new Date(start).toISOString() + ' --end-utc ' + new Date(end).toISOString();
  const context = alertAt === undefined ? '' : `An alert opened at ${new Date(alertAt).toISOString()}. Check what the samples support around that time. If the interval extends into the future, report partial coverage. Do not infer causation from a top ranking.\n\n`;
  return context + `Investigate this exact UTC interval on the local machine. Run both read-only queries.

system-monitor metrics process-timeline ${period} --rank cpu_seconds --top 5 --json
system-monitor metrics process-timeline ${period} --rank rss --top 5 --json

Verify the returned bounds and ranking. If the CLI or server cannot confirm the interval, stop and explain the mismatch. Compare sampled CPU time with average resident memory. Report the first and last samples and gaps. Grouped readings and reused PIDs cannot establish an exact culprit. Distinguish resource reservations from measured usage. Suggest one low-risk next check.`;
}

export function AgentHandoff({ readings, jobCommand, storageContext = false, interval, triggerLabel }: HandoffProps) {
  const [page, show] = useState<Task | 'guide' | null>(null);
  const incident = interval?.alertAt !== undefined;
  const task = page && page !== 'guide' ? page : 'diagnosis';
  const request = jobCommand && task === 'plan'
    ? `Recheck this job on the local machine. Read vrooli capacity usage --json, then run this exact preview.\n\n${jobCommand}\n\n${review}`
    : interval && task === 'diagnosis' ? historyPrompt(interval) : prompts[task].text;
  const text = task === 'skill' ? skill : [scope, request, limits].join('\n\n');
  return <>
    {!jobCommand && !storageContext && !interval && <ActionButton type="button" onClick={() => { show('guide'); }}>Quick start</ActionButton>}
    <ActionButton type="button" variant={incident ? 'ghost' : 'secondary'} icon={<MessageSquareCode size={16} />} onClick={() => { show(jobCommand ? 'plan' : storageContext ? 'storage' : 'diagnosis'); }}>
      {triggerLabel ?? (incident ? 'Ask an agent' : interval ? 'Ask an agent about this hour' : jobCommand ? 'Ask an agent to recheck' : storageContext ? 'Ask an agent about space' : 'Ask a coding agent')}
    </ActionButton>
    <DialogRoot open={page !== null} onOpenChange={open => { if (!open) show(null); }} fullScreenMobile contentClassName="system-monitor-modal system-monitor-modal--sm">
      <DialogContent>
        <DialogHeader onClose={() => { show(null); }}>
          <DialogTitle>{page === 'guide' ? 'Get started with Vega' : 'Ask a coding agent'}</DialogTitle>
        </DialogHeader>
        {page && (page === 'guide' ? <QuickStart choose={show} /> : <>
          <div ref={focusCurrentTask} className="handoff-options" role="group" aria-label="Agent task">
            {(Object.keys(prompts) as Task[]).map(id => <ActionButton key={id} aria-pressed={task === id}
              variant={task === id ? 'secondary' : 'ghost'} onClick={() => { show(id); }}>{interval && id === 'diagnosis' ? (incident ? 'Alert' : 'Selected hour') : prompts[id].label}</ActionButton>)}
          </div>
          <HandoffText readings={readings} key={text} task={task} contextual={!!jobCommand} text={text} />
        </>)}
      </DialogContent>
    </DialogRoot>
  </>;
}
