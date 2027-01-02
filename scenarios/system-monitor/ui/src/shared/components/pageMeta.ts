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
  question: 'What runs where, and when?',
  description:
    'Every computer’s tasks on one timeline. Pick one computer to see its free room, its next 24 hours and when it’s usually busy.',
  lessons: [
    {
      title: 'The timeline',
      body: 'A filled bar is running. An outlined bar is planned. A striped stretch comes after a rented computer ends.',
    },
    {
      title: 'Plan a task',
      body: 'You see which computers have room, when it would start and what it would cost. Nothing starts until you say yes.',
    },
    {
      title: 'Move a task',
      body: 'Open a task to change its computer or its time. You see any change in price first.',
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
  if (pathname === '/plan' || pathname === '/capacity') return { title: 'Plan', help: planHelp };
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
