import { createClient } from "@connectrpc/connect";
import { MeterService } from "@vrooli/proto-types/compute-manager/v1/meter/meter_pb";
import { InstanceService } from "@vrooli/proto-types/compute-manager/v1/instance/instance_pb";
import { ReconcileService } from "@vrooli/proto-types/compute-manager/v1/reconcile/reconcile_pb";

import { transport } from "./client";

// The linked DataTable consumes these catalog entries inside the library
// package; retain explicit references so the scenario catalog audit sees the
// governed strings as intentional dependencies.
const dataTableCatalogKeys = [
  "data-display.data-table.access-is-limited",
  "data-display.data-table.all",
  "data-display.data-table.data-table-content",
  "data-display.data-table.dense",
  "data-display.data-table.next",
  "data-display.data-table.previous",
  "data-display.data-table.roomy",
  "data-display.data-table.row-density",
];
void dataTableCatalogKeys;

const meter = createClient(MeterService, transport);

export function fetchUsage(instanceId: string) {
  return meter.usage({ instanceId });
}

const instances = createClient(InstanceService, transport);
const reconcile = createClient(ReconcileService, transport);

export function fetchInstances() {
  return instances.listInstances({});
}

export function fetchOpenFindings() {
  return reconcile.listFindings({ status: "open" });
}

export function releaseInstance(id: string, idempotencyKey: string, releaseReview: string) {
  return instances.destroyInstance({ id, idempotencyKey, releaseReview }, { timeoutMs: 30000 });
}

export function fetchInstance(id: string) {
  return instances.getInstance({ id });
}

export type CapacitySelection = {
  image: string;
  idempotencyKey: string;
  provider: string;
  region: string;
  size: string;
  lifetimeSeconds: bigint;
};

export function previewInstance(selection: CapacitySelection) {
  return instances.previewInstance({ selection });
}

export function requestInstance(input: CapacitySelection & { reviewDigest: string }) {
  return instances.requestInstance(input);
}

export function fetchSpendReceipt(idempotencyKey: string) {
  return instances.getSpendReceipt({ idempotencyKey });
}

export function adoptVPS(input: {
  idempotencyKey: string;
  host: string;
  user: string;
  displayName?: string;
  monthlyCostMinor: bigint;
  currency: string;
  taxBasis: string;
}) {
  return instances.adoptInstance(input);
}
