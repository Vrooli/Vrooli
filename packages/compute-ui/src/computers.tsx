import type { Computer } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { ComputerState, Tenure } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { Receipt } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { ChevronRight, Clock, Play, ShieldCheck, WifiOff } from 'lucide-react';
import type { MouseEvent, ReactNode } from 'react';
import type { Part, Say } from './computer.js';
import { doing, freshReading, isBusy, isDown, noReading, partsOf, pill, terms, usedPercent } from './computer.js';
import { useCompute } from './context.js';
import { HardwarePicture, cx } from './primitives.js';

export const useSay = (): Say => {
  const { f, w, now } = useCompute();
  return { f, w, now };
};

interface OpenProps {
  /** Where it opens, so it can be opened in a new tab too. */
  href: string;
  onOpen: () => void;
}

function OpenLink({ href, onOpen, className, label, children }: OpenProps & { className: string; label: string; children: ReactNode }) {
  const onClick = (event: MouseEvent) => {
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0) return;
    event.preventDefault();
    onOpen();
  };
  return <a className={className} href={href} aria-label={label} onClick={onClick}>{children}</a>;
}

export const partName = (part: Part, say: Say, short = false): string => ({
  cpu: say.w.parts.processor,
  memory: say.w.parts.memory,
  graphics: short ? say.w.parts.graphics : say.w.parts.graphicsMemory,
  disk: say.w.parts.storage,
})[part];

/** How busy each part is, right now. A part nobody could read says so. */
export function Meters({ computer }: { computer: Computer }) {
  const say = useSay();
  const reading = freshReading(computer, say.now);
  const parts = partsOf(computer.hardware).filter(part => part !== 'disk');
  if (!reading) return <span className="vc-meters"><span className="vc-blank"><small>{noReading(computer, say)}</small></span></span>;
  return (
    <span className="vc-meters">
      {parts.map(part => {
        const used = usedPercent(reading, computer.hardware, part);
        return (
          <span key={part}>
            <small>{partName(part, say, true)}</small>
            <b>{used === undefined ? '–' : say.f.percent(used)}</b>
            <u aria-hidden="true">{used !== undefined && <i className={cx(used > 90 && 'vc-full')} style={{ width: `${String(used)}%` }} />}</u>
          </span>
        );
      })}
    </span>
  );
}

/** Everything the card shows, as one sentence. */
function spoken(computer: Computer, say: Say): string {
  const reading = freshReading(computer, say.now);
  const readings = reading
    ? partsOf(computer.hardware).flatMap(part => {
      const used = part === 'disk' ? undefined : usedPercent(reading, computer.hardware, part);
      return used === undefined ? [] : [`${partName(part, say, true)} ${say.f.percent(used)}`];
    })
    : [noReading(computer, say)];
  return [say.w.computer.open(computer.name), pill(computer, say).text, terms(computer, say), doing(computer, say), readings.join(say.w.common.comma)].filter(Boolean).join(say.w.common.period);
}

const tint = (computer: Computer): string =>
  computer.tenure === Tenure.UNTIL ? 'vc-until' : computer.tenure === Tenure.KEPT || computer.tenure === Tenure.FOUND ? 'vc-kept' : '';

export function ComputerCard({ computer, href, onOpen }: OpenProps & { computer: Computer }) {
  const say = useSay();
  const { text, tone } = pill(computer, say);
  const Icon = computer.state === ComputerState.NOT_ANSWERING ? WifiOff : isBusy(computer) ? Play : Clock;
  return (
    <OpenLink href={href} onOpen={onOpen} label={spoken(computer, say)} className={cx('vc-card', `vc-${tone}`, isDown(computer) && 'vc-faint')}>
      <span className={cx('vc-v', tint(computer))}>
        <HardwarePicture kind={computer.hardware?.picture} />
        <em>{text}</em>
      </span>
      <span className="vc-t"><b>{computer.name}</b><small>{terms(computer, say)}</small></span>
      <span className="vc-now"><Icon size={16} aria-hidden="true" /><span>{doing(computer, say)}</span></span>
      <Meters computer={computer} />
    </OpenLink>
  );
}

export function ComputerRow({ computer, href, onOpen }: OpenProps & { computer: Computer }) {
  const say = useSay();
  const { text, tone } = pill(computer, say);
  return (
    <OpenLink href={href} onOpen={onOpen} label={spoken(computer, say)} className="vc-line">
      <HardwarePicture kind={computer.hardware?.picture} />
      <span className="vc-n"><b>{computer.name}</b><small>{doing(computer, say)}</small></span>
      <em className={`vc-${tone}`}>{text}</em>
      <Meters computer={computer} />
      <span className="vc-c">{terms(computer, say)}</span>
      <ChevronRight size={18} aria-hidden="true" />
    </OpenLink>
  );
}

/** One ended rental. "Confirmed gone" only with proof for everything it had. */
export function EndedRow({ receipt, onOpen }: { receipt: Receipt; onOpen: () => void }) {
  const { f, w } = useSay();
  return (
    <button type="button" className="vc-line vc-past" onClick={onOpen}>
      <HardwarePicture kind={receipt.hardware?.picture} />
      <span className="vc-n">
        <b>{receipt.computerName}</b>
        <small>{[receipt.taskTitles[0], receipt.endedAt && w.receipt.endedAt(f.when(receipt.endedAt))].filter(Boolean).join(w.common.period)}</small>
      </span>
      {receipt.reallyGone
        ? <em className="vc-calm"><ShieldCheck size={15} aria-hidden="true" />{w.receipt.confirmedGone}</em>
        : <em className="vc-hot">{w.receipt.waitingProof}</em>}
      <span className="vc-c">{receipt.cost ? f.money(receipt.cost) : w.common.unknown}</span>
      <ChevronRight size={18} aria-hidden="true" />
    </button>
  );
}
