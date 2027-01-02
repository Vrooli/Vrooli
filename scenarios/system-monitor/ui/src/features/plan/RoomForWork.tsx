import { gbToBytes, isDown, needFrom, toDate, useCompute, usePlaces } from '@vrooli/compute-ui';
import type { Computer } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { NeedBasis, type Task } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { HOUR, freeUntil, isArriving } from './planModel';

/** A usual heavy task: long, and with a model on the graphics card. */
const HEAVY = { cores: 2, memoryGb: 8, graphicsGb: 8, minutes: 120 };
const REQUEST = { spec: { title: 'Heavy work', need: needFrom(HEAVY, NeedBasis.GUESS) }, includeOffers: false };

interface RoomForWorkProps {
  computers: readonly Computer[];
  tasks: readonly Task[];
}

/** Where a long graphics task could go next without renting, and for how long. */
export function RoomForWork({ computers, tasks }: RoomForWorkProps) {
  const { f, now } = useCompute();
  const able = computers.filter(computer => (computer.hardware?.gpuMemoryBytes ?? 0n) > 0n && !isDown(computer) && !isArriving(computer));
  const query = usePlaces(able.length > 0 ? REQUEST : undefined);
  const graphics = gbToBytes(HEAVY.graphicsGb);
  const rooms = (query.data?.placements ?? []).flatMap(place => {
    const computer = able.find(one => one.id === place.id);
    if (!computer || !place.fits) return [];
    const from = place.startsAt ? toDate(place.startsAt) : now;
    const to = freeUntil(computer, tasks, from, graphics);
    return to && to.getTime() - from.getTime() < HOUR ? [] : [{ computer, from, to }];
  });
  const unknown = able.length > 0 && !query.data;
  return (
    <section className="plan-box" aria-label="Room for heavy work">
      <h2>Room for heavy work</h2>
      {rooms.length > 0 ? (
        <ul className="plan-rooms">
          {rooms.map(({ computer, from, to }) => {
            const start = from <= now ? 'Now' : f.when(from);
            return (
              <li key={computer.id}>
                <span><b>{computer.name}</b><small>{f.bytes(computer.hardware?.gpuMemoryBytes ?? 0n)} graphics card</small></span>
                <strong>{to ? `${start} to ${f.when(to)}` : from <= now ? 'Now' : `From ${start}`}</strong>
              </li>
            );
          })}
        </ul>
      ) : (
        <p className="plan-none">{unknown ? (query.isError ? 'This couldn’t be worked out just now.' : 'Looking…') : 'No long gaps with graphics to spare.'}</p>
      )}
    </section>
  );
}
