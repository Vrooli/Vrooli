import type { Computer } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { Placement, Task } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { useQueries } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { explainTask, useProblem } from '../apply.js';
import { seen } from '../computer.js';
import { useSay } from '../computers.js';
import { useCompute } from '../context.js';
import { amountOf } from '../format.js';
import { Locked } from '../locked.js';
import { Panel, PanelLoading } from '../panel.js';
import { sendOnce } from '../press.js';
import { Button, Note } from '../primitives.js';
import { isLocked, useComputers, useRefresh, useTasks } from '../queries.js';
import { isAlwaysOn, isOver, isRunning, titleOf } from '../task.js';

/** Where a task would go: the soonest computer that adds nothing to the bill. */
const freePlace = (placements: readonly Placement[], from: string): Placement | undefined =>
  placements
    .filter(p => p.fits && !p.offer && p.id !== from && (!p.about || amountOf(p.about) === 0))
    .sort((a, b) => Number((a.startsAt?.seconds ?? 0n) - (b.startsAt?.seconds ?? 0n)))[0];

/** A computer that stopped answering: every task on it, and where each would go. */
export function RescuePanel({ computerId }: { computerId: string }) {
  const { w } = useCompute();
  const computers = useComputers();
  const tasks = useTasks(computerId);
  const computer = computers.data?.computers.find(c => c.id === computerId);
  if (computers.isPending || tasks.isPending) return <PanelLoading title={w.rescue.title} />;
  if (!computer) return <Panel title={w.rescue.title}><p>{w.common.gone}</p></Panel>;
  if (!tasks.data && isLocked(tasks.error)) return <Panel title={w.rescue.title}><Locked /></Panel>;
  if (!tasks.data) return <Panel title={w.rescue.title}><p role="alert">{w.common.monitorUnreachable}</p></Panel>;
  return <Rescue computer={computer} tasks={tasks.data.tasks.filter(t => !isOver(t))} />;
}

function Rescue({ computer, tasks }: { computer: Computer; tasks: readonly Task[] }) {
  const say = useSay();
  const { f, w } = say;
  const { clients, close, open, say: tell } = useCompute();
  const refresh = useRefresh();
  const [moving, setMoving] = useState(false);
  const [problem, setProblem] = useProblem();
  const busy = useRef(false);
  const movable = tasks.filter(t => !isAlwaysOn(t));
  const always = tasks.filter(isAlwaysOn);
  const answers = useQueries({
    queries: movable.map(task => ({
      queryKey: ['compute', 'rescue', task.id],
      queryFn: ({ signal }: { signal: AbortSignal }) => clients.tasks.findPlaces({ spec: task.spec, taskId: task.id, includeOffers: false }, { signal }),
    })),
  });
  const plans = movable.map((task, i) => ({ task, place: freePlace(answers[i]?.data?.placements ?? [], computer.id) }));
  const looking = answers.some(answer => answer.isPending);
  const going = plans.filter(plan => plan.place);

  const move = async () => {
    if (busy.current) return;
    busy.current = true;
    setMoving(true);
    setProblem('');
    let moved = 0;
    let failure = '';
    for (const { task, place } of plans) {
      try {
        await sendOnce(`task:${task.id}:move`, key => clients.tasks.updateTask({
          id: task.id, idempotencyKey: key, action: { case: 'move', value: { computerId: place?.id ?? '' } },
        }));
        moved++;
      } catch (error) {
        failure = explainTask(error, w);
      }
    }
    await refresh();
    busy.current = false;
    setMoving(false);
    if (failure) {
      setProblem([moved > 0 && w.rescue.some(f.number(moved), f.number(plans.length - moved)), failure].filter(Boolean).join(' '));
      return;
    }
    close();
    tell(w.rescue.moved(moved, f.number(moved)));
  };

  return (
    <Panel
      title={w.rescue.title}
      footer={(
        <>
          {problem && <div role="alert"><Note hot>{problem}</Note></div>}
          <div className="vc-two">
            <Button onClick={close}>{movable.length ? w.rescue.leave : w.common.close}</Button>
            {movable.length > 0 && (
              <Button look="go" disabled={looking} busy={moving} onClick={() => { void move(); }}>{movable.length > 1 ? w.rescue.moveAll : w.rescue.moveOne}</Button>
            )}
          </div>
        </>
      )}
    >
      <p className="vc-for"><b>{computer.name}</b>{seen(computer, say)}.</p>
      {movable.length > 0 && (
        <ul className="vc-fate" aria-busy={looking}>
          {plans.map(({ task, place }, i) => (
            <li key={task.id}>
              <b>{titleOf(task)}</b>
              {answers[i]?.isPending ? w.plan.finding
                : [place ? (place.startsAt ? w.end.movesToAt(place.computerName, f.when(place.startsAt)) : w.end.movesTo(place.computerName)) : w.end.waits, isRunning(task) && w.rescue.startsOver].filter(Boolean).join(w.common.period)}
            </li>
          ))}
        </ul>
      )}
      {!tasks.length && <p>{w.rescue.none}</p>}
      {going.some(plan => isRunning(plan.task)) && <p>{w.rescue.ifStill(computer.name)}</p>}
      {always.map(task => <Button key={task.id} wide onClick={() => { open({ kind: 'plan', taskId: task.id, away: true }); }}>{w.end.moveNamed(titleOf(task))}</Button>)}
    </Panel>
  );
}
