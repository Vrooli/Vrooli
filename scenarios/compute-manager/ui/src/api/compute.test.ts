import { beforeEach, describe, expect, it, vi } from "vitest";

const clients = vi.hoisted(() => ({
  meter: { usage: vi.fn() },
  instances: { listInstances: vi.fn(), getInstance: vi.fn(), destroyInstance: vi.fn(), previewInstance: vi.fn(), requestInstance: vi.fn(), getSpendReceipt: vi.fn() },
  reconcile: { listFindings: vi.fn() },
}));

vi.mock("@connectrpc/connect", () => ({
  createClient: ({ typeName }: { typeName: string }) => {
    switch (typeName.split(".").pop()) {
      case "InstanceService": return clients.instances;
      case "ReconcileService": return clients.reconcile;
      case "MeterService": return clients.meter;
      default: throw new Error(typeName);
    }
  },
}));
vi.mock("./client", () => ({ transport: {} }));

import { fetchUsage, fetchInstance, fetchInstances, fetchOpenFindings, fetchSpendReceipt, releaseInstance, previewInstance, requestInstance } from "./compute";

describe("compute API wrappers", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("forwards instance and finding queries", async () => {
    await fetchUsage("i-1");
    expect(clients.meter.usage).toHaveBeenCalledWith({ instanceId: "i-1" });
    await fetchInstances();
    await fetchOpenFindings();
    await fetchInstance("i-1");

    expect(clients.instances.listInstances).toHaveBeenCalledWith({});
    expect(clients.reconcile.listFindings).toHaveBeenCalledWith({ status: "open" });
    expect(clients.instances.getInstance).toHaveBeenCalledWith({ id: "i-1" });
    await fetchSpendReceipt("request-1");
    expect(clients.instances.getSpendReceipt).toHaveBeenCalledWith({ idempotencyKey: "request-1" });
  });

  it("sends the reviewed target and stable release key in one request", async () => {
    await releaseInstance("i-1", "unique-operation-1", "reviewed");
    expect(clients.instances.destroyInstance).toHaveBeenCalledTimes(1);
    expect(clients.instances.destroyInstance).toHaveBeenCalledWith(
      { id: "i-1", idempotencyKey: "unique-operation-1", releaseReview: "reviewed" },
      { timeoutMs: 30000 },
    );
  });

  it("forwards a capacity request unchanged", async () => {
    const selection = { image: "ubuntu-24.04", idempotencyKey: "k", provider: "hetzner", region: "fsn1", size: "cx22", lifetimeSeconds: 60n };
    await previewInstance(selection);
    expect(clients.instances.previewInstance).toHaveBeenCalledWith({ selection });
    const input = { ...selection, reviewDigest: "reviewed" };
    await requestInstance(input);
    expect(clients.instances.requestInstance).toHaveBeenCalledWith(input);
  });

  it("returns generated-client inventory responses unchanged", async () => { // [REQ:COMPUTEM-P1-005]
    const instances = { instances: [{ id: "instance-1" }] };
    const findings = { findings: [{ id: "finding-1", kind: 1 }] };
    clients.instances.listInstances.mockResolvedValueOnce(instances);
    clients.reconcile.listFindings.mockResolvedValueOnce(findings);

    await expect(fetchInstances()).resolves.toEqual(instances);
    await expect(fetchOpenFindings()).resolves.toEqual(findings);
  });
});
