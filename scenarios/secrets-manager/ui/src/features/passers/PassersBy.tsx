import { useEffect, useRef, useState } from "react";
import { mayPass, nextPasserBy, type PasserBy } from "./passers";
import type { PassersState } from "./usePassers";

// One passer-by at a time, floating behind everything. Pressing it shows what it
// is and remembers it. It never appears when passers-by are off or the device
// asks for less movement, and it takes no pointer focus from the page's buttons
// until you look at it.
export function PassersBy({ passers }: { passers: PassersState }) {
  const [current, setCurrent] = useState<PasserBy | null>(null);
  const [spoken, setSpoken] = useState(false);
  const turnRef = useRef(0);
  const sinceRef = useRef(Date.now());

  useEffect(() => {
    if (!mayPass({ enabled: passers.enabled, reducedMotion: passers.reducedMotion })) {
      setCurrent(null);
      setSpoken(false);
      return;
    }
    const timer = window.setInterval(() => {
      if (current) return;
      const { passer } = nextPasserBy({ since: sinceRef.current, now: Date.now(), seen: passers.seen, turn: turnRef.current });
      if (passer) {
        sinceRef.current = Date.now();
        turnRef.current += 1;
        setSpoken(false);
        setCurrent(passer);
      }
    }, 1000);
    return () => window.clearInterval(timer);
  }, [passers.enabled, passers.reducedMotion, passers.seen, current]);

  if (!current) return null;

  if (spoken) {
    return <div className="passer-by passer-spoken" data-testid="passer-by" role="status">
      <p data-testid="passer-says">{current.says}</p>
      <button type="button" className="button button-quiet" onClick={() => { setCurrent(null); setSpoken(false); sinceRef.current = Date.now(); }}>That&rsquo;s fine</button>
    </div>;
  }

  return <button
    type="button"
    className={`passer-by passer-${current.shape}`}
    data-testid="passer-by"
    aria-label={`${current.name} — press to see what it is`}
    style={{ color: current.colour }}
    onClick={() => { setSpoken(true); passers.markSeen(current.id); }}
  >
    <span aria-hidden="true">{current.name}</span>
  </button>;
}
