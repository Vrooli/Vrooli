// Advisory amounts only. Never derive a provider selection, quote or approval from a link.
export function jobRequirements(hash: string) {
  const match = /^#job\?cpuMillis=([1-9]\d{0,9})&memoryMib=([1-9]\d{0,9})(?:&minutes=([1-9]\d{0,3}))?(?:&vramMib=([1-9]\d{0,9}))?$/.exec(hash);
  if (!match) return;
  const [, cpu, ram, duration, gpu] = match;
  const minutes = Number(duration ?? 0);
  const amounts = [Number(cpu), Number(ram), Number(gpu ?? 0)];
  if (minutes > 1440 || amounts.some(value => value > 2147483647)) return;
  return { cores: Number(cpu) / 1000, ram: Number(ram), minutes, vram: Number(gpu ?? 0) };
}

// Nominal GB can denote decimal or binary units. Use the larger bound to
// identify a definite shortage, and leave the ambiguous interval unverified.
export function compareJobSize(
  job: NonNullable<ReturnType<typeof jobRequirements>>,
  offer?: { vcpuCount: number; memoryGb: number },
) {
  const cores = offer?.vcpuCount ?? 0;
  const gb = offer?.memoryGb ?? 0;
  if ((cores > 0 && cores < job.cores) || (gb > 0 && gb * 1024 < job.ram)) return "short";
  if (!cores || !gb || gb * 1e9 < job.ram * 2 ** 20) return "unknown";
  return "within-advertised-size";
}
