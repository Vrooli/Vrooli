import { useEffect, useRef, useState } from 'react';
import { extractErrorMessage } from '../../shared/api/apiFetch';
import { isAbortError } from '../../shared/utils/errors';
import { checkJobFit } from './api';
import { demandKey, validateJob, type JobDemand, type JobFitState, type PlanJob } from './scheduleModel';
import type { CapacityOverview } from './types';

interface ActiveCheck {
  key: string;
  tick: string;
  controller: AbortController;
  timer: number;
}

interface FitEntry {
  key: string;
  tick: string;
  state: JobFitState;
}

const CHECK_DEBOUNCE_MS = 180;

/**
 * Live broker fit checks for the plan's editable jobs. Jobs are checked only
 * when their numeric demand changes (after a short debounce); unchanged jobs
 * keep their last result. Editing any job cancels only the request it
 * invalidates. `tickKey` forces a fresh check after an explicit refresh or a
 * new usage snapshot.
 */
export function useJobFits(
  jobs: PlanJob[],
  gpus: CapacityOverview['gpus'],
  tickKey: string,
): Record<string, JobFitState> {
  const [entries, setEntries] = useState<Record<string, FitEntry>>({});
  const runs = useRef(new Map<string, ActiveCheck>());
  const mounted = useRef(true);

  useEffect(() => () => {
    mounted.current = false;
    for (const active of runs.current.values()) {
      window.clearTimeout(active.timer);
      active.controller.abort();
    }
    runs.current.clear();
  }, []);

  useEffect(() => {
    const desired = new Map<string, { key: string; demand: JobDemand }>();
    for (const job of jobs) {
      const validated = validateJob(job, gpus);
      if (!validated.demand) continue;
      desired.set(job.id, { key: demandKey(validated.demand), demand: validated.demand });
    }

    // Drop or restart checks whose job disappeared, changed demand or needs a
    // fresh read from an explicit refresh.
    for (const [id, active] of runs.current) {
      const wanted = desired.get(id);
      if (!wanted || wanted.key !== active.key || active.tick !== tickKey) {
        window.clearTimeout(active.timer);
        active.controller.abort();
        runs.current.delete(id);
      }
    }

    setEntries(current => {
      let changed = false;
      const next: Record<string, FitEntry> = {};
      for (const [id, entry] of Object.entries(current)) {
        const wanted = desired.get(id);
        if (!wanted) {
          changed = true;
          continue;
        }
        if (entry.key !== wanted.key || entry.tick !== tickKey) {
          changed = true;
          // Keep the entry pending until the replacement check answers.
          next[id] = { key: wanted.key, tick: tickKey, state: { status: 'pending' } };
          continue;
        }
        next[id] = entry;
      }
      return changed ? next : current;
    });

    for (const [id, wanted] of desired) {
      const existing = runs.current.get(id);
      if (existing) continue;
      const active: ActiveCheck = {
        key: wanted.key,
        tick: tickKey,
        controller: new AbortController(),
        timer: 0,
      };
      runs.current.set(id, active);
      setEntries(current => {
        const currentEntry = current[id];
        if (currentEntry && currentEntry.key === wanted.key && currentEntry.tick === tickKey) return current;
        return { ...current, [id]: { key: wanted.key, tick: tickKey, state: { status: 'pending' } } };
      });
      active.timer = window.setTimeout(() => {
        if (!mounted.current || runs.current.get(id) !== active) return;
        void checkJobFit(wanted.demand, active.controller.signal)
          .then(result => {
            if (!mounted.current || runs.current.get(id) !== active || active.controller.signal.aborted) return;
            setEntries(current => ({
              ...current,
              [id]: { key: wanted.key, tick: tickKey, state: { status: 'ready', result } },
            }));
          })
          .catch((error: unknown) => {
            if (!mounted.current || runs.current.get(id) !== active || active.controller.signal.aborted || isAbortError(error)) return;
            setEntries(current => ({
              ...current,
              [id]: {
                key: wanted.key,
                tick: tickKey,
                state: { status: 'error', message: extractErrorMessage(error, 'Could not check capacity') },
              },
            }));
          });
      }, CHECK_DEBOUNCE_MS);
    }
  }, [jobs, gpus, tickKey]);

  const result: Record<string, JobFitState> = {};
  for (const job of jobs) {
    const entry = entries[job.id];
    if (entry) result[job.id] = entry.state;
  }
  return result;
}
