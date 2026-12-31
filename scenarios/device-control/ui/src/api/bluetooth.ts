import { request } from "./client";

export type BluetoothAdapter = {
  path?: string;
  address?: string;
  name?: string;
  alias?: string;
  powered: boolean;
  discoverable: boolean;
  pairable: boolean;
  discovering: boolean;
};

export type BluetoothDevice = {
  address: string;
  name?: string;
  alias?: string;
  icon?: string;
  paired: boolean;
  trusted: boolean;
  connected: boolean;
  class?: number;
  rssi?: number;
  adapter?: string;
  controller: boolean;
};

export type BluetoothStatus = {
  adapter: BluetoothAdapter;
  discovering: boolean;
  auto_stop_seconds: number;
  auto_stop_at?: string;
};

export type BluetoothDeviceList = {
  devices: BluetoothDevice[];
  all: boolean;
  discovering: boolean;
  auto_stop_at?: string;
};

export const bluetoothStatus = (signal?: AbortSignal) =>
  request<BluetoothStatus>("/api/v1/bluetooth", { signal });

export const bluetoothDevices = (all = false, signal?: AbortSignal) =>
  request<BluetoothDeviceList>(`/api/v1/bluetooth/devices${all ? "?all=1" : ""}`, { signal });

export const startBluetoothDiscovery = () =>
  request<BluetoothStatus>("/api/v1/bluetooth/discovery", {
    method: "POST",
    body: JSON.stringify({ action: "start" }),
  });

export const stopBluetoothDiscovery = () =>
  request<BluetoothStatus>("/api/v1/bluetooth/discovery", {
    method: "POST",
    body: JSON.stringify({ action: "stop" }),
  });

export const pairBluetoothDevice = (address: string) =>
  request<{ device: BluetoothDevice }>("/api/v1/bluetooth/pair", {
    method: "POST",
    body: JSON.stringify({ address }),
  });

export const forgetBluetoothDevice = (address: string) =>
  request<{ address: string; forgotten: boolean }>(
    `/api/v1/bluetooth/devices/${encodeURIComponent(address)}`,
    { method: "DELETE" },
  );

export const bluetoothKeys = {
  all: ["bluetooth"] as const,
  status: ["bluetooth", "status"] as const,
  devices: (all: boolean) => ["bluetooth", "devices", all] as const,
};
