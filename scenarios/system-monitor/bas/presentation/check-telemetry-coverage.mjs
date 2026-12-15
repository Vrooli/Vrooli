import process from 'node:process';
import path from 'node:path';
import { checkTelemetryCoverageFile } from './telemetry-coverage.mjs';

const args = process.argv.slice(2);
const inputPath = args.shift();
let outputPath;
let repositoryRoot = process.env.VROOLI_ROOT || process.cwd();
for (let i = 0; i < args.length; i++) {
  if (args[i] === '--summary') outputPath = args[++i];
  else if (args[i] === '--repo-root') repositoryRoot = args[++i];
  else if (!outputPath && !args[i].startsWith('--')) outputPath = args[i];
  else {
    console.error(`unknown argument: ${args[i]}`);
    process.exit(2);
  }
}
if (!inputPath || args.some((arg, index) => ['--summary', '--repo-root'].includes(arg) && !args[index + 1])) {
  console.error('usage: node check-telemetry-coverage.mjs <coverage-matrix.json> [summary.json] [--repo-root <repository-root>]');
  process.exit(2);
}

const result = checkTelemetryCoverageFile({
  inputPath: path.resolve(inputPath),
  outputPath: outputPath ? path.resolve(outputPath) : undefined,
  repositoryRoot: path.resolve(repositoryRoot),
});
process.stdout.write(`${JSON.stringify(result, null, 2)}\n`);
if (result.status !== 'pass') process.exitCode = 1;
