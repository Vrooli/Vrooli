/**
 * Sample data for the products' own components. Everything here is invented:
 * no customer, machine or file on these pages is real.
 */
export interface HandedJob { id: string; name: string; agent?: string }
export interface PlannedJob { id: string; name: string; at: string }
export interface LedgerRow { at: string; appKey: string; did: string; note: string; open?: boolean }

export const EVENING_JOBS = [
  { id: 'j1', name: 'Test the checkout', ask: 'Buy a kettle on the test shop. Was I charged once?', tools: 12, browser: true, reply: 'Yes. **One charge of $64**, order 1042.', at: '21:37', done: 'Bought a kettle on the test shop', note: 'charged once' },
  { id: 'j2', name: 'Release notes 2.4', ask: 'Write the release notes for 2.4', tools: 12, reply: 'Drafted in `notes/2.4.md`.\n\nI led with the **two changes people asked for**. Nothing is published yet.', at: '22:48', done: 'Wrote the release notes for 2.4', note: 'a draft, not published' },
  { id: 'j3', name: 'Photos to WebP', ask: 'Turn every product photo into WebP', tools: 9, reply: 'All 212 are done and **61% smaller**. The originals are still there.', at: '00:15', done: 'Turned 212 product photos into WebP', note: 'originals kept' },
];

export const MORNING_ASK = { id: 'avatars', sender: 'Echo', question: 'Delete the old avatars?', bigPicture: '', choices: ['Keep a copy first', 'Leave them'], thanks: { 'Keep a copy first': 'Thanks. Copying first.', 'Leave them': 'Fine. They stay.' } };
export const GUIDE_ASK = { id: 'guide', sender: 'Echo', question: 'Ship the field guide today?', bigPicture: '', choices: ['Ship it', 'Wait a day'], thanks: { 'Ship it': 'Shipping it now.', 'Wait a day': 'Tomorrow, then.' } };
export const COLOUR_ASK = { id: 'colour', sender: 'Nova', question: 'Which blue for the cover?', bigPicture: '', choices: [] };

/** Readings for Vega's instrument at three hours of an ordinary day. */
export const HOURS = {
  '03:00': { gpu: 94, memory: 71, cpu: 38, network: 3.1, shape: 'night', until: '03:00' },
  '09:30': { gpu: 12, memory: 58, cpu: 27, network: 24.6, shape: 'calm', until: '09:30' },
  '17:00': { gpu: 47, memory: 82, cpu: 88, network: 9.8, shape: 'calm', until: '17:00' },
} as const;

const MACHINE_JOBS: Readonly<Record<string, readonly [string, string]>> = {
  a: ['Trained the photo tagger', 'Studio PC had room'], b: ['Rendered the product video', 'Studio PC had room'], c: ['Ran every test', 'all passed'],
};

export interface Night { handed: readonly HandedJob[]; planned: readonly PlannedJob[]; answer: string | null }
export const QUIET_NIGHT: Night = { handed: [], planned: [], answer: null };

/** 23:00 comes before 02:00 when the day in question is a night. */
function nightMinutes(time: string): number {
  const hour = Number(time.slice(0, 2));
  return (hour < 12 ? hour + 24 : hour) * 60 + Number(time.slice(3));
}

/** The morning list is made from what the visitor did on the way down the page. */
export function ledger({ handed, planned, answer }: Night): LedgerRow[] {
  const jobs: readonly HandedJob[] = handed.length ? handed : [{ id: 'j1', name: '', agent: 'Claude' }, { id: 'j2', name: '', agent: 'Codex' }];
  const rows: LedgerRow[] = jobs.map(job => {
    const known = EVENING_JOBS.find(sample => sample.id === job.id);
    const agent = job.agent === 'Claude' || !job.agent ? 'Claude Code' : job.agent;
    return { at: known?.at ?? '23:26', appKey: 'web-console', did: known?.done ?? job.name, note: `${agent}, ${known?.note ?? 'waiting for you to read'}` };
  });
  for (const job of planned.length ? planned : [{ id: 'a', at: '23:00' }]) {
    const said = MACHINE_JOBS[job.id];
    if (said) rows.push({ at: job.at, appKey: 'system-monitor', did: said[0], note: said[1] });
  }
  rows.push(answer
    ? { at: '06:49', appKey: 'prompt-manager', did: answer === 'Leave them' ? 'Left the old avatars alone' : 'Copied the old avatars, then deleted them', note: 'you answered Echo' }
    : { at: '06:48', appKey: 'prompt-manager', did: 'Echo is waiting for an answer', note: 'about the old avatars', open: true });
  return rows.sort((a, b) => nightMinutes(a.at) - nightMinutes(b.at));
}
