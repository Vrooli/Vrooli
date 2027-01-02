import type { TaskKind } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { useCompute } from './context.js';
import { KindIcon } from './icons.js';
import { Stepper } from './primitives.js';
import type { NeedKey, Needs } from './task.js';
import { stepDown, stepUp } from './task.js';

interface KindChipsProps {
  kinds: readonly TaskKind[];
  /** An empty id is something typed by the person. Undefined is none of them. */
  value: string | undefined;
  onChange: (id: string) => void;
}

/** What people run, to start from. */
export function KindChips({ kinds, value, onChange }: KindChipsProps) {
  const { w } = useCompute();
  // The server lists a typed command as a kind of its own. Here it is the one with a place to type it.
  const all = [...kinds.filter(kind => !kind.typed).map(kind => ({ id: kind.id, name: kind.name, icon: kind.icon })), { id: '', name: w.plan.somethingElse, icon: 'wand-sparkles' }];
  return (
    <div className="vc-chips" role="group" aria-label={w.plan.whatLabel}>
      {all.map(kind => (
        <button key={kind.id} type="button" aria-pressed={kind.id === value} onClick={() => { onChange(kind.id); }}>
          <KindIcon name={kind.icon} />{kind.name}
        </button>
      ))}
    </div>
  );
}

interface NeedSteppersProps {
  needs: Needs;
  /** Leave out how long, where it is asked another way. */
  withTime?: boolean;
  onChange: (needs: Needs) => void;
}

/** The figures behind "about 2 h, 8 cores". */
export function NeedSteppers({ needs, withTime, onChange }: NeedSteppersProps) {
  const { f, w } = useCompute();
  const rows: { key: NeedKey; label: string; text: string }[] = [
    { key: 'cores', label: w.parts.processor, text: needs.cores < 1 ? w.size.underOneCore : w.size.cores(needs.cores, f.number(needs.cores)) },
    { key: 'memoryGb', label: w.parts.memory, text: f.bytes(needs.memoryGb * 1024 ** 3) },
    { key: 'graphicsGb', label: w.parts.graphicsMemory, text: needs.graphicsGb > 0 ? f.bytes(needs.graphicsGb * 1024 ** 3) : w.size.none },
    ...(withTime ? [{ key: 'minutes' as const, label: w.parts.howLong, text: f.span(needs.minutes * 60_000) }] : []),
  ];
  return (
    <div className="vc-steps">
      {rows.map(({ key, label, text }) => {
        const less = stepDown(key, needs[key]);
        const more = stepUp(key, needs[key]);
        return (
          <div className="vc-step" key={key}>
            <span>{label}</span>
            <Stepper
              label={label}
              value={text}
              onLess={less === undefined ? undefined : () => { onChange({ ...needs, [key]: less }); }}
              onMore={more === undefined ? undefined : () => { onChange({ ...needs, [key]: more }); }}
            />
          </div>
        );
      })}
    </div>
  );
}
