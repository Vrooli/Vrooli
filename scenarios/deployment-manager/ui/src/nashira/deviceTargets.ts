export const channels = {
  testflight: "TestFlight",
  app_store: "App Store",
  play_test: "Google Play test",
  google_play: "Google Play",
  microsoft_store: "Microsoft Store",
  mac_app_store: "Mac App Store",
  developer_id: "Developer ID download",
  linux_download: "Linux download",
};
interface DeviceTarget {
  label: string;
  os: string;
  desktop: boolean;
  packageRequired?: boolean;
  releaseChannel?: keyof typeof channels;
  channels: (keyof typeof channels)[];
}
const targets = new Map<string, DeviceTarget>([
  [
    "ios",
    {
      label: "an iPhone",
      os: "iOS",
      desktop: false,
      releaseChannel: "app_store",
      channels: ["testflight", "app_store"],
    },
  ],
  [
    "play",
    {
      label: "an Android phone",
      os: "Android",
      desktop: false,
      releaseChannel: "google_play",
      channels: ["play_test", "google_play"],
    },
  ],
  [
    "win",
    {
      label: "a Windows PC",
      os: "Windows",
      desktop: true,
      packageRequired: true,
      channels: ["microsoft_store"],
    },
  ],
  [
    "mas",
    { label: "a Mac", os: "macOS", desktop: true, channels: ["mac_app_store"] },
  ],
  [
    "mac",
    {
      label: "a Mac",
      os: "macOS",
      desktop: true,
      packageRequired: true,
      channels: ["developer_id"],
    },
  ],
  [
    "linux",
    {
      label: "a Linux computer",
      os: "Linux",
      desktop: true,
      channels: ["linux_download"],
    },
  ],
]);
export function deviceTarget(shop: string) {
  return targets.get(shop);
}
const installation = [
  ["install", "Installed from the named channel"],
  ["launch", "Opened the app"],
  ["access", "Used an entitled feature"],
  ["update", "Updated the existing installation"],
  ["retained", "Found the saved work after updating"],
] as const;
const desktop = [
  ["clean_start", "Computer at the start"],
  ["identity", "App name and icon"],
  ["integrity", "Signature or file integrity"],
  ["no_warning", "Unexpected system warnings"],
  ["unattended", "Manual workaround"],
] as const;
export type Outcome = "passed" | "failed" | "unchecked";
export type Observations = Record<(typeof installation)[number][0], Outcome> &
  Partial<Record<(typeof desktop)[number][0], Outcome>>;
export function questions(shop: string) {
  return deviceTarget(shop)?.desktop
    ? [...desktop, ...installation]
    : installation;
}
