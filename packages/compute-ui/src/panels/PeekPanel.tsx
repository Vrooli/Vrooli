import { ComputerState } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { Server } from 'lucide-react';
import { canTakeTasks, freshReading, isDown, isRented, seen, specs, terms } from '../computer.js';
import { Meters, useSay } from '../computers.js';
import { useCompute } from '../context.js';
import { Locked } from '../locked.js';
import { Panel, PanelLoading } from '../panel.js';
import { Button, HardwarePicture } from '../primitives.js';
import { isLocked, useComputers, useTasks } from '../queries.js';
import { TaskRow } from '../tasks.js';
import { isOver } from '../task.js';
import { EndControl } from '../until.js';

/** A computer seen from another app, without leaving it. */
export function PeekPanel({ computerId }: { computerId: string }) {
  const say = useSay();
  const { w, f } = say;
  const { go, open } = useCompute();
  const query = useComputers();
  const tasks = useTasks(computerId);
  const computer = query.data?.computers.find(c => c.id === computerId);
  if (query.isPending) return <PanelLoading title={w.common.loading} />;
  if (!computer) return <Panel title={w.common.gone}><p>{query.isError ? w.common.unreachable : w.common.gone}</p></Panel>;
  const provider = computer.rental?.providerName;
  const list = tasks.data?.tasks.filter(t => !isOver(t)) ?? [];
  return (
    <Panel
      title={computer.name}
      footerRow
      footer={(
        <>
          <Button icon={Server} onClick={() => { go({ to: 'computer', id: computer.id }); }}>{w.computer.openInComputeManager}</Button>
          {isRented(computer)
            ? (!isDown(computer) || computer.state === ComputerState.PARKED) && <Button look="red" onClick={() => { open({ kind: 'end', computerId }); }}>{w.computer.endIt}</Button>
            : canTakeTasks(computer) && <Button look="go" onClick={() => { open({ kind: 'plan', computerId }); }}>{w.computer.planTask}</Button>}
        </>
      )}
    >
      <p className="vc-who">
        <HardwarePicture kind={computer.hardware?.picture} />
        <span><b>{[terms(computer, say), provider && w.computer.from(provider)].filter(Boolean).join(w.common.period)}</b>{specs(computer.hardware, say)}<br />{seen(computer, say)}</span>
      </p>
      {freshReading(computer, say.now)
        ? <Meters computer={computer} />
        : <p className="vc-none">{computer.state === ComputerState.NOT_ANSWERING && computer.lastSeenAt ? w.computer.noReadingSince(f.when(computer.lastSeenAt)) : w.computer.noReadingYet}</p>}
      {computer.rental?.endsAt && !isDown(computer) && <><h3>{w.computer.endsAbout}</h3><EndControl computer={computer} /></>}
      <h3>{w.computer.tasks}</h3>
      {!tasks.data && isLocked(tasks.error) ? <Locked /> : tasks.isError ? <p>{w.computer.tasksUnknown}</p>
        : list.length ? <ul className="vc-tasks">{list.map(task => <li key={task.id}><TaskRow task={task} computer={computer} /></li>)}</ul>
          : tasks.data && <p>{w.computer.noTasks}</p>}
    </Panel>
  );
}
