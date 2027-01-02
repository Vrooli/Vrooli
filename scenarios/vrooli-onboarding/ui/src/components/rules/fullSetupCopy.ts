import type {
  FullSetupAcquisition,
  FullSetupDependency,
  FullSetupFootprint,
} from "@vrooli/proto-types/vrooli-onboarding/v1/managed/managed_pb";
import { t } from "../../i18n";
import { capital, sentence, size } from "../../lib/words";

export const EXACT_TAG = /^v(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)$/;

export interface ReviewInput {
  sourceId: string;
  version: string;
  revision: string;
  publisher: string;
  profile: string;
  noResources: boolean;
  runSetup: boolean;
}

export type PlanCost = { label: string; value: string; detail?: string };

export const short = (digest: string): string => (digest.length > 12 ? `${digest.slice(0, 12)}…` : digest);

export const clean = (value: string): string => value.trim();

export const toolName = (name: string): string => {
  const raw = clean(name);
  return raw ? capital(raw) : t("fullSetup.aTool");
};

export const reasonOf = (parts: string[]): string => {
  const said = parts.map(clean).filter(Boolean).map(sentence).join(" ");
  return said || t("fullSetup.neededReason");
};

const dependencyProfile = (requiredBy: string): "development" | "production" | "other" => {
  const raw = clean(requiredBy).toLowerCase();
  if (raw.includes("development")) return "development";
  if (raw.includes("production")) return "production";
  return "other";
};

/** The exact pin from the server. Protobuf decodes an absent or empty value as "". */
export const dependencyRequiredVersion = (dependency: FullSetupDependency): string => clean(dependency.requiredVersion);

export const dependencyDetail = (dependency: FullSetupDependency): string => {
  const use = t(`fullSetup.dependencyFor.${dependencyProfile(dependency.requiredBy)}`);
  const version = dependencyRequiredVersion(dependency);
  const needsVersion = version ? ` ${t("fullSetup.dependencyVersion", { version })}` : "";
  if (dependency.present) return `${use}${needsVersion}`;
  const raw = clean(dependency.detail).toLowerCase();
  const notFound = raw === "" || raw.includes("not found");
  return `${use}${needsVersion} ${t(notFound ? "fullSetup.dependencyMissing" : "fullSetup.dependencyUnchecked")}`;
};

/** One shared sentence covers every exact pin in the list. Files-only never prompts for a download. */
export const dependencyVersionNotice = (dependencies: FullSetupDependency[], runSetup: boolean): string => {
  if (!dependencies.some((dependency) => dependencyRequiredVersion(dependency) !== "")) return "";
  return t(runSetup ? "fullSetup.dependencyVersions" : "fullSetup.dependencyVersionsFiles");
};

export const missingTools = (missing: string[], dependencies: FullSetupDependency[]): string => {
  const names = missing.map((id) => {
    const found = dependencies.find((dependency) => dependency.name === id);
    return toolName(found?.name || id);
  });
  return names.length ? names.join(", ") : t("fullSetup.aTool");
};

const profileKey = (profile: string): string => (profile === "development" || profile === "production" ? profile : "other");

export const profileName = (profile: string): string => (profileKey(profile) === "other" ? profile : t(`fullSetup.profile.${profileKey(profile)}`));

const HOST_OS = ["windows", "linux", "darwin"];
const HOST_ARCH = ["amd64", "x86_64", "arm64", "aarch64"];

export const hostName = (os: string, arch: string): string => {
  const osKey = clean(os).toLowerCase();
  const archKey = clean(arch).toLowerCase();
  const system = HOST_OS.includes(osKey) ? t(`fullSetup.hostOs.${osKey}`) : capital(clean(os));
  const archWord = HOST_ARCH.includes(archKey) ? t(`fullSetup.hostArch.${archKey}`) : clean(arch);
  return [system, archWord ? `(${archWord})` : ""].join(" ").trim();
};

export function planCosts(acquisition?: FullSetupAcquisition, footprint?: FullSetupFootprint, extra: PlanCost[] = []): PlanCost[] {
  const items: Array<PlanCost | undefined> = [
    acquisition && acquisition.downloadBytes > 0n ? { label: t("managed.download"), value: size(acquisition.downloadBytes) } : undefined,
    acquisition && acquisition.localBytes > 0n ? { label: t("managed.local"), value: size(acquisition.localBytes) } : undefined,
    acquisition && acquisition.reuseBytes > 0n ? { label: t("managed.reuse"), value: size(acquisition.reuseBytes) } : undefined,
    footprint && footprint.installedBytes > 0n ? { label: t("managed.retained"), value: size(footprint.installedBytes) } : undefined,
    ...(footprint?.volumes ?? []).map((volume): PlanCost => ({
      label: t("managed.volume", { uses: volume.uses.join(", "), drive: volume.drive }),
      value: size(volume.peakBytes + volume.reserveBytes),
      detail: t("fullSetup.volumeKeep", { reserve: size(volume.reserveBytes), free: size(volume.freeBytes) }),
    })),
    ...extra,
  ];
  return items.filter((cost): cost is PlanCost => Boolean(cost));
}
