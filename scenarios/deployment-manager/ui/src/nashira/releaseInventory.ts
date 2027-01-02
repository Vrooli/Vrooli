import { request } from "./shops";

export type Device = {
  id: string;
  name: string;
  platform: string;
  status: string;
  kind: string;
  automatic?: boolean;
};
export type Inventory = {
  version: string;
  previous?: string;
  history_unavailable?: boolean;
  inventory_unavailable?: boolean;
  devices: Device[];
};

export function releaseInventory(app: string) {
  return {
    queryKey: ["release-planner", app],
    queryFn: () => request<Inventory>("planner/" + encodeURIComponent(app)),
    retry: false,
    refetchOnWindowFocus: false,
  };
}

const versionFormat = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/;
export function suggestion({ version, previous }: Inventory) {
  if (!previous || !versionFormat.test(previous)) return version;
  const parts = previous.split(".").map(Number);
  const delta = version
    .split(".")
    .map((v, i) => Number(v) - Number(parts[i]))
    .find((n) => n !== 0);
  if (versionFormat.test(version) && delta && delta > 0) return version;
  return [parts[0], parts[1], Number(parts[2]) + 1].join(".");
}

export function versionProblem(version: string, info?: Inventory) {
  return version.length > 64
    ? "Use a shorter version."
    : !versionFormat.test(version)
      ? "Use three numbers, like 1.2.3."
      : version === info?.previous
        ? "Choose a new version."
        : "";
}
