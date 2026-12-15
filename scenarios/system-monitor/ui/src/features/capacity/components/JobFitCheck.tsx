import { revealInMain } from '../../../shared/dom/appShellScroll';
import { useEffect, useRef, useState, type SubmitEvent } from 'react';
import { ArrowUpRight, Monitor, Server, SlidersHorizontal } from 'lucide-react';
import { AgentHandoff } from '../../agents/AgentHandoff';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { ActionButton } from '../../../shared/components/ActionButton';
import { settleRequestWithDeadline } from '../../../shared/asyncRequest';
import type { Machine } from '../../../types';
import { checkJobFit, checkRemoteJobFit } from '../api';
import { formatPoolAmount, poolShortLabel } from '../capacityFormat';
import type { CapacityOverview, PoolUsage } from '../types';
import { MemoryHeadroom } from './MemoryHeadroom';
import './JobFitCheck.css';

type Result = Awaited<ReturnType<typeof checkJobFit>>;
type StartWindow = Result['windows'][number];
type WindowControl = { selected?: StartWindow; inspect: (window: StartWindow) => void };

function initialWindow(windows: StartWindow[]) {
  return windows.find(w => w.outlook === 'room') ?? windows[0];
}

// Only numeric broker demand is transferable. Never interpolate machine
// names, provider responses, command lines or free-form reasons into a shell.
function previewCommand(demand: NonNullable<Result['demand']>) {
  const { cpuMillis, memoryMib, durationMinutes, gpuIndex, gpuMemoryMib } = demand;
  const args = ['system-monitor capacity check', '--cpu-millis', cpuMillis, '--memory-mib', memoryMib];
  if (durationMinutes) args.push('--duration-minutes', durationMinutes);
  if (gpuIndex !== undefined) args.push('--gpu-index', gpuIndex, '--gpu-memory-mib', gpuMemoryMib);
  return [...args, '--json'].join(' ');
}

export interface MachineOptions {
  rentalReview?: string;
  machines?: Machine[];
  discovery?: 'loading' | 'ready' | 'error';
  refreshMachines?: () => void;
  linkMachine?: () => void;
}

export function JobFitCheck({ gpus, pools = [], observedAt, ...options }: MachineOptions & { gpus: CapacityOverview['gpus']; pools?: PoolUsage[]; observedAt?: string }) {
  const [device, setDevice] = useState('');
  const [state, setState] = useState<Result | 'pending' | 'failed'>();
  const [inspected, inspect] = useState<StartWindow>();
  const active = useRef<AbortController | undefined>(undefined);
  const available = gpus.some(gpu => String(gpu.index) === device);
  useEffect(() => () => active.current?.abort(), []);

  function clear() {
    active.current?.abort();
    active.current = undefined;
    inspect(undefined);
    setState(undefined);
  }

  async function submit(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const demand = {
      ...(data.get('duration') && { durationMinutes: Number(data.get('duration')) }),
      cpuMillis: Math.ceil(Number(data.get('cores')) * 1000),
      memoryMib: Math.ceil(Number(data.get('ram')) * 1024),
      ...(device && { gpuIndex: Number(device), gpuMemoryMib: Math.ceil(Number(data.get('vram')) * 1024) }),
    };
    clear();
    const controller = new AbortController();
    active.current = controller;
    setState('pending');
    const result = await settleRequestWithDeadline(controller, signal => checkJobFit(demand, signal));
    if (active.current === controller) setState(result.status === 'fulfilled' ? result.value : 'failed');
  }

  const [ram, setRam] = useState('8');
  const [duration, setDuration] = useState('');
  const memory = pools.find(pool => pool.resourceKind === 'ram');
  const form = useRef<HTMLFormElement>(null);
  const report = useRef<HTMLDivElement>(null);
  const valid = !device || available;
  useEffect(() => {
    if (!valid) clear();
  }, [valid]);
  const result = valid && typeof state === 'object' ? state : undefined;
  const selection = result && (inspected ?? initialWindow(result.windows));
  useEffect(() => {
    if (!result && state !== 'failed') return;
    const element = report.current;
    element?.focus({ preventScroll: true });
    revealInMain(element, 'report');
  }, [result, state]);

  return <section className="job-fit" aria-label="Job planner">
    <h2>Where can this run?</h2>
    <p className="text-muted">Check this machine first. Nothing starts or gets reserved.</p>
    <div className="job-fit__layout" data-checked={Boolean(result)}>
      <SurfaceCard className="job-fit__requirements">
        <form ref={form} onChange={clear} onSubmit={event => { void submit(event); }}>
          <label>CPU cores<input required name="cores" type="number" step="0.001" min="0.001" max="2147483" defaultValue="2" /></label>
          <label>GPU<select value={device} onChange={e => { setDevice(e.target.value); }}>
            <option value="">None required</option>
            {device && !available && <option value={device}>GPU {device} unavailable</option>}
            {gpus.map(gpu => <option key={gpu.index} value={gpu.index}>{gpu.index} · {gpu.name}</option>)}
          </select></label>
          {device && <label className="job-fit__wide">VRAM (GiB)<input required name="vram" type="number" step="any" min="0.0009765625" max="2097151" placeholder="4" /></label>}
          <PresetField name="ram" label="RAM (GiB)" value={ram} options={[8,12,16,32]}
            change={setRam} clear={clear} />
          <PresetField name="duration" label="Minutes (optional)" value={duration} options={[60,120,240]}
            change={setDuration} clear={clear} />
          <p className="job-fit__wide text-muted">Include job overhead. Add a duration to see later start times.</p>
          <ActionButton className="job-fit__wide" type="submit" variant="primary" disabled={state === 'pending' || !valid}>
            {state === 'pending' ? 'Checking…' : 'Check fit'}
          </ActionButton>
        </form>
      </SurfaceCard>
      <div className="job-fit__answer" ref={report} tabIndex={-1} aria-label="Capacity preview" role="region">
        {result ? <JobOptions edit={name => {
          const field = form.current?.elements.namedItem(name);
          if (field instanceof HTMLInputElement) {
            field.focus({ preventScroll: true });
            revealInMain(field, 'center');
          }
        }} key={result.observedAt} result={result} selected={selection} inspect={inspect} {...options} /> :
          <SurfaceCard className="job-fit__decision">
            <div className="job-fit__eyebrow">This machine</div>
            <div role="status"><strong>{!valid ? 'Choose an available GPU to check again.' :
              state === 'failed' ? 'Couldn’t check capacity. Try again.' :
              state === 'pending' ? 'Checking this job…' : 'Available capacity'}</strong></div>
            <dl className="job-fit__free">
              {pools.filter(p => p.gpuIndex === undefined || String(p.gpuIndex) === device).map(pool =>
                <div key={pool.pool}><dt>{poolShortLabel(pool.pool, pool.gpuIndex)}</dt>
                  <dd>{pool.now ? formatPoolAmount(pool.pool, pool.now.free) : 'Unavailable'}</dd></div>)}
            </dl>
            <p>{pools.length ? 'Free after reservations. Check the whole job before starting.' : 'Check the job to request a fresh reading.'}</p>
          </SurfaceCard>}
      </div>
      {memory && memory.ahead.length > 0 && <MemoryHeadroom observedAt={observedAt} pool={memory} ram={ram} run={selection} windows={result?.windows} />}
    </div>
  </section>;
}

function PresetField({ name, label, value, options, change, clear }: {
  name: 'ram' | 'duration'; label: string; value: string; options: number[]; clear: () => void; change: (value: string) => void;
}) {
  const memory = name === 'ram';
  return <div className="job-fit__wide">
    <label className="job-fit__amount">{label}<input type="number" name={name} required={memory}
      step={memory ? 'any' : 1} min={memory ? 1/1024 : 1} max={memory ? 2097151 : 1440}
      value={value} placeholder={memory ? 'GiB' : 'Now only'} onChange={e => { change(e.target.value); }} /></label>
    <div className="job-fit__presets" role="group" aria-label={memory ? 'Memory presets' : 'Duration presets'}>
      {options.map(n => <button key={n} type="button" aria-pressed={Number(value) === n}
        onClick={() => { if (Number(value) !== n) { clear(); change(String(n)); } }}>{memory ? String(n) + ' GiB' : String(n / 60) + (n === 60 ? ' hr' : ' hrs')}</button>)}
    </div>
  </div>;
}

const clock = new Intl.DateTimeFormat(undefined, {
  weekday: 'short', hour: '2-digit', minute: '2-digit', timeZoneName: 'shortOffset',
});
const stamp = (iso: string) => clock.format(new Date(iso));

function WindowTimeline({ windows, selected, inspect }: Pick<Result, 'windows'> & WindowControl) {
  const first = windows.findIndex(w => w.outlook === 'room');
  const gaps = windows.some(w => w.outlook === 'unknown');
  if (!selected) return null;
  const index = windows.indexOf(selected);
  const match = windows[first];
  const span = (w: Result['windows'][number]) => stamp(w.start) + ' – ' + stamp(w.end);
  const description = [
    selected.outlook === 'room' ? 'Forecast room across all requested resources' : '',
    selected.limitingPools.length ? 'Tight on ' + selected.limitingPools.join(', ').toUpperCase() : '',
    selected.missingPools.length ? 'Missing evidence for ' + selected.missingPools.join(', ').toUpperCase() : '',
  ].filter(Boolean).join(' · ');

  return <section className="job-windows" aria-label="Later start times">
    <strong>{match ? 'First forecast match · ' + span(match) :
      gaps ? 'Later starts uncertain · incomplete history' : 'No forecast match in the next 24 full hours'}</strong>
    <p className="text-muted">Hourly starts in your time zone · based on weekly usage patterns. Recheck before starting.</p>
    <div className="job-windows__track">
      {windows.map((w, i) => <span key={w.start} data-outlook={w.outlook} data-active={i === index} />)}
      <input type="range" aria-label="Inspect hourly start" min={0} max={windows.length-1} value={index}
        aria-valuetext={span(selected) + ' · ' + description} onChange={e => {
          const next = windows[e.target.valueAsNumber];
          if (next) inspect(next);
        }} />
    </div>
    <div className="job-windows__legend">
      <span data-outlook="room">Room</span><span data-outlook="tight">Tight</span><span data-outlook="unknown">Unknown</span>
    </div>
    <p><b>{span(selected)}</b> · {description}</p>
  </section>;
}


function hasMeasuredShortage(result: Result) {
  return result.decisions.some(d => d.verdict !== 'grant' && d.refusal !== 'unsensed');
}

function FitSummary({ result, remote = false }: { result: Result; remote?: boolean }) {
  return <>
    {remote && <strong>{result.fits ? 'Fits at check time' : hasMeasuredShortage(result) ? 'Didn’t fit at check time' : 'Fit unconfirmed'}</strong>}
    <div><time dateTime={result.observedAt}>{new Date(result.observedAt).toLocaleString(undefined, {
      month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit', second: '2-digit', timeZoneName: 'shortOffset',
    })}</time></div>
    {result.decisions.map(d => <p key={d.resourceKind}>
      <b>{d.resourceKind.toUpperCase()}</b> · {d.reason || (d.verdict === 'grant' ? (d.warnings.length ? 'Check measurement' : 'Fits') : d.verdict)} {d.warnings.join(' ')}
    </p>)}
    {result.forecastWarning && <p>{result.forecastWarning}</p>}
  </>;
}

type Comparison = { binding: string; result: Result };

// A fragment survives the local redirect without putting job data in the HTTP request.
function rentalLink(base: string, demand: Result['demand']) {
  if (!demand) return base;
  const { cpuMillis, memoryMib, durationMinutes, gpuIndex, gpuMemoryMib } = demand;
  const hints = new URLSearchParams({ cpuMillis: String(cpuMillis), memoryMib: String(memoryMib) });
  if (durationMinutes) hints.set('minutes', String(durationMinutes));
  if (gpuIndex !== undefined) hints.set('vramMib', String(gpuMemoryMib));
  return base + '#job?' + hints.toString();
}

function JobOptions({ edit, rentalReview, result, selected, inspect, machines = [], discovery = 'ready', refreshMachines: refresh, linkMachine }: MachineOptions & WindowControl & { result: Result; edit: (name: string) => void }) {
  const linked = discovery === 'ready' ? machines.filter(m => m.id) : [];
  const [timelineFirst, setTimelineFirst] = useState(false);
  const [id, select] = useState('');
  const [comparison, setComparison] = useState<Comparison>();
  const target = id ? linked.find(machine => machine.id === id) : undefined;
  useEffect(() => { setComparison(undefined); }, [target?.comparison_binding]);
  const remote = comparison && target?.comparison_binding === comparison.binding && comparison.result.nodeId === id
    ? comparison.result : undefined;
  const comparable = remote && Math.abs(Date.parse(result.observedAt) - Date.parse(remote.observedAt)) <= 60_000;
  const alternative = !result.fits && comparable && remote.fits;
  const later = result.windows.find(w => w.outlook === 'room');
  const compare = useRef<HTMLSelectElement>(null);
  const shortages = new Set(result.decisions.filter(d => d.refusal === 'insufficient').map(d => d.resourceKind));
  const adjustments = [
    { resource: 'ram', field: 'ram', label: 'RAM' },
    { resource: 'cpu', field: 'cores', label: 'CPU cores' },
    { resource: 'vram', field: 'vram', label: 'GPU memory' },
  ].filter(item => shortages.has(item.resource));
  const uncertain = !result.fits && !hasMeasuredShortage(result);
  const recommendation = result.fits ? 'Fits at check time' :
    alternative ? 'Fits on ' + (target?.name || id) :
    later && !uncertain ? 'Recheck ' + stamp(later.start) :
    uncertain ? 'Fit unconfirmed' : 'Didn’t fit at check time';
  const guidance = result.fits ? 'This machine had room for the requested resources. Recheck before starting.' :
    alternative ? 'The linked machine had room. Your job has not moved.' :
    uncertain ? 'Verify missing readings before choosing a machine.' :
    later ? 'The first forecast opening covers your run. It does not reserve capacity.' :
    adjustments.length ? 'Insufficient ' + adjustments.map(item => item.label).join(' and ') + '. ' +
      (result.windows.length ? 'Try a smaller job or check again later.' : 'Add a duration to check later starts.') :
    result.windows.length ? 'Try a smaller job or check again later.' : 'Add a duration to check later starts or adjust your requirements.';
  const hasForecast = result.windows.some(w => w.outlook !== 'unknown');
  const timeline = hasForecast && <WindowTimeline key="local" windows={result.windows} selected={selected} inspect={inspect} />;
  const demand = result.demand;

  return <>
    {timeline && <ActionButton type="button" onClick={() => { setTimelineFirst(!timelineFirst); }}>
      {timelineFirst ? 'Show recommendation first' : 'Show timeline first'}
    </ActionButton>}
    {timelineFirst && timeline}
    <SurfaceCard className="job-fit__decision">
      <div role="status">
        <div className="job-fit__eyebrow">{result.fits || alternative ? 'Available at last check' : later && !uncertain ? 'Local forecast' : 'This machine'}</div>
        <strong>{recommendation}</strong>
        {demand && <p className="job-fit__requested">{[
          String(demand.cpuMillis / 1000) + (demand.cpuMillis === 1000 ? ' core' : ' cores'),
          String(demand.memoryMib / 1024) + ' GiB RAM',
          demand.gpuIndex !== undefined && 'GPU ' + String(demand.gpuIndex) + ' · ' + String(demand.gpuMemoryMib / 1024) + ' GiB VRAM',
          demand.durationMinutes ? String(demand.durationMinutes) + ' min' : 'Now only',
        ].filter(Boolean).join(' · ')}</p>}
        <p>{guidance}</p>
      </div>
      {!alternative && demand && !result.nodeId &&
        <div className="job-fit__handoff"><AgentHandoff jobCommand={previewCommand(demand)} /></div>}
    </SurfaceCard>
    {adjustments.length > 0 && !result.fits && !alternative && !result.nodeId && <SurfaceCard className="job-fit__choices">
      <h4>Other options</h4>
      {adjustments.map(({ field, label }) => <button key={field} type="button" onClick={() => { edit(field); }}>
        <SlidersHorizontal /><span>Adjust {label}</span><small>Local</small>
      </button>)}
      {linked.some(m => m.comparison_binding) && <button type="button" onClick={() => {
        compare.current?.focus({ preventScroll: true });
        revealInMain(compare.current, 'center');
      }}>
        <Monitor /><span>Compare a linked machine</span><small>Check fit</small>
      </button>}
      {rentalReview && <a href={rentalLink(rentalReview, demand)} target="_blank" rel="noopener noreferrer">
        <Server />Review rental prices in Compute Manager<small>Paid <ArrowUpRight /></small>
      </a>}
      {rentalReview && demand && <p className="text-muted">Only resource amounts and duration are shared. Check the size and cleanup time before renting.</p>}
    </SurfaceCard>}
    {!timelineFirst && timeline}
    <SurfaceCard className="job-fit__options">
      <h4>This machine</h4>
      <FitSummary result={result} />
      {!hasForecast && result.windows.length > 0 && <details className="job-fit__missing">
        <summary>Later starts unavailable · incomplete history</summary>
        <WindowTimeline windows={result.windows} selected={selected} inspect={inspect} />
      </details>}
      {demand && (linked.length > 0 || linkMachine || refresh) && <section className="job-windows" aria-label="Compare machines">
        {discovery !== 'ready' ? <p role="status">{discovery === 'loading' ? 'Checking linked machines…' : 'Couldn’t load linked machines. Refresh to try again.'}</p> :
          linked.length === 0 ? <>
            <strong>Have another machine?</strong>
            <p className="text-muted">Pair it in Bridge, confirm the matching words, then return here and refresh. Your job settings stay here.</p>
            {linkMachine && <ActionButton type="button" onClick={linkMachine}>Open Bridge ↗</ActionButton>}
          </> : <>
            <strong>Compare a linked machine</strong>
            <p className="text-muted">Only resource amounts and duration are sent. Your work stays here.</p>
            <label>Machine<select ref={compare} value={target?.id ?? ''} onChange={event => { setComparison(undefined); select(event.target.value); }}>
              <option value="">Choose a machine</option>
              {linked.map(m => <option key={m.id} value={m.id} title={m.id} disabled={!m.comparison_binding}>
                {m.name}{!m.comparison_binding && (m.dispatchable && m.heartbeat_fresh ? ' · access unavailable' : ' · unreachable')}
              </option>)}
            </select></label>
            {target?.comparison_binding && <RemotePreview key={target.comparison_binding} id={target.id} binding={target.comparison_binding}
              name={target.name} local={result.observedAt} demand={demand} result={remote} onResult={setComparison} />}
          </>}
        {refresh && discovery !== 'loading' && <ActionButton type="button" onClick={() => {
          select('');
          setComparison(undefined);
          refresh();
        }}>Refresh machines</ActionButton>}
      </section>}
    </SurfaceCard>
  </>;
}

function RemotePreview({ id, binding, name, local, demand, result: response, onResult }: {
  result?: Result; onResult: (value: Comparison | undefined) => void;
  local: string;
  id: string; binding: string; name: string; demand: NonNullable<Result['demand']>;
}) {
  const [state, setState] = useState<'pending' | 'failed'>();
  const [remoteStart, inspectRemote] = useState<StartWindow>();
  const active = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => active.current?.abort(), []);
  async function compare() {
    inspectRemote(undefined);
    onResult(undefined);
    const controller = new AbortController();
    active.current = controller;
    setState('pending');
    const { cpuMillis, memoryMib, durationMinutes, gpuIndex, gpuMemoryMib } = demand;
    const result = await settleRequestWithDeadline(controller, signal => checkRemoteJobFit(
      id, binding, { cpuMillis, memoryMib, durationMinutes, gpuIndex, gpuMemoryMib }, signal,
    ));
    if (result.status === 'aborted') return;
    if (result.status === 'fulfilled') onResult({binding, result: result.value});
    setState(result.status === 'fulfilled' ? undefined : 'failed');
  }
  return <>
    {demand.gpuIndex !== undefined && <p>Checks GPU {demand.gpuIndex} on both machines. Device models may differ.</p>}
    <ActionButton type="button" variant="primary" disabled={state === 'pending'} onClick={() => { void compare(); }}>
      {state === 'pending' ? 'Checking…' : 'Check ' + name}
    </ActionButton>
    <div role="status">
      {state === 'failed' && <p>Couldn’t verify {name}. Refresh machines or try again.</p>}
      {response && <><b>{name} · </b><FitSummary result={response} remote />
        {Math.abs(Date.parse(local) - Date.parse(response.observedAt)) > 60_000 &&
          <p>Readings are over a minute apart. Check both machines again before comparing.</p>}
      </>}
    </div>
    {response && response.windows.length > 0 && <WindowTimeline key={response.observedAt} windows={response.windows} selected={remoteStart ?? initialWindow(response.windows)} inspect={inspectRemote} />}
  </>;
}
