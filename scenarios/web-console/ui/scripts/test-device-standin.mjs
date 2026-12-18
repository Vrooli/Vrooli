import { spawn } from 'node:child_process';
import { closeSync, mkdirSync, openSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const repo = fileURLToPath(new URL('../../../../', import.meta.url));
const scenarios = join(repo, 'scenarios');
const webConsole = join(scenarios, 'web-console', 'ui');
const deviceControl = join(scenarios, 'device-control', 'api');
const bridge = join(scenarios, 'vrooli-bridge', 'api');
const require = createRequire(import.meta.url);
const vitest = join(dirname(require.resolve('vitest/package.json')), 'vitest.mjs');
const evidenceDir = process.env.MB4_STANDIN_EVIDENCE_DIR;

async function runStep(label, cwd, receipt, command, args, env = process.env) {
  let fd;
  if (evidenceDir) {
    mkdirSync(evidenceDir, { recursive: true });
    fd = openSync(join(evidenceDir, receipt), 'w');
  }
  const print = (stream, data) => {
    if (fd !== undefined) writeFileSync(fd, data);
    stream.write(data);
  };

  try {
    print(process.stdout, `=== SOFTWARE SIMULATION ONLY · ${label} ===\nCommand: ${JSON.stringify([command, ...args])}\n`);
    const stdio = fd === undefined ? 'inherit' : ['inherit', 'pipe', 'pipe'];
    const child = spawn(command, args, { cwd, env, stdio });
    child.stdout?.on('data', data => print(process.stdout, data));
    child.stderr?.on('data', data => print(process.stderr, data));
    return await new Promise((resolve, reject) => {
      child.once('error', reject);
      child.once('close', status => resolve(status ?? 1));
    });
  } finally {
    if (fd !== undefined) closeSync(fd);
  }
}

const steps = [
  ['Web Console production caller', webConsole, 'mb4-device-standin-web-console-20261126.txt', process.execPath, [
    vitest, 'run', 'src/features/desktop/DesktopMachineTab.test.tsx', 'src/features/desktop/DesktopPane.test.tsx',
    'src/features/desktop/desktopTransport.test.ts', '--reporter=dot', '--silent',
  ]],
  ['Device Control plus cross-process Bridge HTTP owner composition', deviceControl, 'mb4-device-standin-device-control-20261126.txt', 'go', [
    'test', './handlers/desktop', './internal/desktopwebrtc', '-run',
    '^(TestSoftwareSimulationCrossProcessBridgeComposition|TestSoftwareSimulationDesktopSessionHTTPContract|TestSoftwareSimulationDesktopSessionServiceLifecycle|TestDesktopSessionServiceMapsReadinessAndInvalidCalls|TestManagerRefusesNotReadyAndRequiresExplicitDisplay|TestManagerEnforcesControllerEpochAndExplicitClipboard|TestManagerReturnsClipboardTextOnlyInAuthorizedReceipt|TestManagerHandlesBrowserDataInputWithReceipt|TestManagerRevokesSessionWhenPeerTransportFails)$',
    '-count=1', '-v',
  ], { ...process.env, MB4_BRIDGE_API_DIR: bridge }],
  ['Bridge HTTP/admission owner', bridge, 'mb4-device-standin-bridge-20261126.txt', 'go', [
    'test', './handlers/interactive', './internal/interactive', '-run',
    '^(TestSoftwareSimulationBridgeHTTPAdmissionLifecycle|TestSoftwareSimulationBridgeAdmissionAndRevocation|TestAdmissionRejectsControllerConflictAndOversizedSignal|TestAdmissionRejectsForgedGrantIdentityAndUnsupportedLane|TestAdmissionBoundsPendingSignalsAndReleasesCapacity)$',
    '-count=1', '-v',
  ]],
];

for (const step of steps) {
  const status = await runStep(...step);
  if (status !== 0) {
    process.exitCode = status;
    break;
  }
}
