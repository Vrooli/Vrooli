import fs from 'node:fs/promises';

/** Restrict files created by this standalone capture and its child processes. */
export function restrictEvidenceFileMode() {
  process.umask(0o077);
}

export async function createPrivateEvidenceDirectory(directory) {
  await fs.mkdir(directory, { mode: 0o700 });
}

export async function writePrivateEvidenceFile(filename, contents) {
  await fs.writeFile(filename, contents, { mode: 0o600 });
}
