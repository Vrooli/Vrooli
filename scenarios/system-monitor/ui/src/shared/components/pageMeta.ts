export interface PageHelpLesson {
  title: string;
  body: string;
}

export interface PageHelpContent {
  question: string;
  description: string;
  lessons: PageHelpLesson[];
}

export interface ShellPageMeta {
  title: string;
  help?: PageHelpContent;
}

const planHelp: PageHelpContent = {
  question: 'How do I schedule work around capacity?',
  description:
    'Add a job to preview when it can run against this machine’s forecast, then copy a prompt for your agent to queue it. Nothing is reserved by the preview.',
  lessons: [
    {
      title: 'Capacity timeline · all series together',
      body: 'Reserved, cannot yield, accounted for and the forecast lines share one clock. Scheduled jobs add a striped load block on top of the forecast so you can see their effect. Hatched hours have no forecast and stay unknown, never zero.',
    },
    {
      title: 'Drag a job to reschedule',
      body: 'Each row has a time track. Drag the block or use the arrow keys on the track to move its start in 15-minute steps; Undo or Confirm appears outside the form. Click the row to edit resources, start rule and repeat in the composer.',
    },
    {
      title: 'Copy agent prompt',
      body: 'Only ready jobs enter the prompt: each command, resource request, timing and repeat cadence queues with vrooli capacity defer after checking capacity. Preview prompt shows it first. Plan combines current capacity and scheduling: Memory, CPU and GPU memory tiles, the live capacity timeline with scheduled work and planned runs, plain-language insights about reserved space, extra GPU use and good times for heavy work, then the weekly rhythm and details.',
    },
  ],
};

const workloadsHelp: PageHelpContent = {
  question: 'What is using memory?',
  description:
    'A workload is a running service, test or agent. Each row shows how much it uses and whether anyone reserved space for it.',
  lessons: [
    {
      title: 'Matched',
      body: 'These processes have a reservation. The reservation can differ from the amount currently in use.',
    },
    {
      title: 'Unmatched',
      body: 'These processes have no matching memory reservation. They can be normal background activity.',
    },
    {
      title: 'Free',
      body: 'This is unused memory at the sample time. Reservations and the safety margin can limit how much a new job may use.',
    },
  ],
};

const historyHelp: PageHelpContent = {
  question: 'How good were our estimates?',
  description:
    'Compare each completed job with its original estimate. A late job and an early one can cancel out in the daily total.',
  lessons: [
    {
      title: 'Planned duration',
      body: 'The duration recorded when work was planned. Partial hours cannot prove what happened inside them.',
    },
    {
      title: 'Actual duration',
      body: 'The duration observed on completion. A run more than a quarter over its estimate is highlighted.',
    },
    {
      title: 'No estimate',
      body: 'A real run with no advance booking is excluded from estimate error.',
    },
  ],
};

const incidentsHelp: PageHelpContent = {
  question: 'Does this need attention?',
  description:
    'An incident groups a warning with the readings that help explain it. Choose an event to inspect the sequence.',
  lessons: [
    {
      title: 'Read the timeline',
      body: 'Check what changed before the warning appeared.',
    },
    {
      title: 'Check the recommendation',
      body: 'The recovery estimate depends on the listed conditions. Missing samples never resolve an incident.',
    },
    {
      title: 'Mark reviewed',
      body: 'This records a local review for this session. It leaves the host untouched.',
    },
  ],
};

const fleetHelp: PageHelpContent = {
  question: 'Which machine can take the next job?',
  description:
    'The fleet lists trusted machines with their latest health, ownership and availability. Readings carry their source age, and offline machines retain dated values with controls disabled.',
  lessons: [
    {
      title: 'Local and remote',
      body: 'Selecting a remote machine changes the subject of every page. A slow switch never shows one host under another host’s name.',
    },
    {
      title: 'Availability and grants',
      body: 'Reachability, trust and permission are separate. A machine can be online while changes or local diagnostics remain unavailable.',
    },
  ],
};

const metricTitles: Record<string, string> = {
  cpu: 'CPU',
  memory: 'Memory',
  gpu: 'GPU',
  disk: 'Disk',
  network: 'Network',
};

/** Title and context help for each shell destination. */
export function shellPageMeta(pathname: string): ShellPageMeta {
  if (pathname === '/') return { title: 'Overview' };
  if (pathname === '/plan' || pathname === '/capacity') return { title: 'Capacity plan', help: planHelp };
  if (pathname === '/workloads') return { title: 'Workloads', help: workloadsHelp };
  if (pathname === '/history') return { title: 'History', help: historyHelp };
  if (pathname === '/incidents') return { title: 'Incidents', help: incidentsHelp };
  if (pathname === '/fleet') return { title: 'Fleet', help: fleetHelp };
  if (pathname === '/logs') return { title: 'Logs' };
  if (pathname === '/forensics') return { title: 'Forensics' };
  if (pathname === '/scripts') return { title: 'Scripts' };
  if (pathname === '/reports') return { title: 'Reports' };
  if (pathname.startsWith('/metrics/')) {
    const metric = pathname.split('/')[2] ?? '';
    return { title: metricTitles[metric] ?? 'Metric' };
  }
  return { title: 'Vega' };
}
