import { describe, expect, it } from "vitest";
import { compareJobSize, jobRequirements } from "./jobRequirements";

describe("catalogue sizing", () => {
  const job = { cores: 1.5, ram: 2048, vram: 0, minutes: 30 };
  it("uses numeric amounts even when the provider changes the display text", () => {
    const offer = { vcpuCount: 1, memoryGb: 4, cpu: "Basic", memory: "Standard" };
    expect(compareJobSize(job, offer)).toBe("short");
    expect(compareJobSize(job, { ...offer, vcpuCount: 2 })).toBe("within-advertised-size");
  });
  it("keeps missing evidence and ambiguous GB boundaries distinct from a shortage", () => {
    expect(compareJobSize(job)).toBe("unknown");
    expect(compareJobSize(job, { vcpuCount: 2, memoryGb: 0 })).toBe("unknown");
    expect(compareJobSize(job, { vcpuCount: 2, memoryGb: 2 })).toBe("unknown");
    expect(compareJobSize(job, { vcpuCount: 0, memoryGb: 1 })).toBe("short");
  });
  it("accepts numeric job hints without taking provider or billing instructions", () => {
    expect(jobRequirements("#job?cpuMillis=1500&memoryMib=2048&minutes=30")).toEqual(job);
    for (const suffix of ["&minutes=1441", "&vramMib=-1", "&cpuMillis=2", "&approve=1"]) {
      expect(jobRequirements("#job?cpuMillis=1500&memoryMib=2048" + suffix)).toBeUndefined();
    }
  });
});
