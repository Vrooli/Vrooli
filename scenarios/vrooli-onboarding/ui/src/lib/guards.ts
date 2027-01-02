import type { JsonObject } from "@bufbuild/protobuf";
import { type HostRequirement, SafeguardDisposition } from "@vrooli/proto-types/vrooli-onboarding/v1/host/host_pb";
import { capital } from "./words";

/** Short forms that are written in capitals. */
const SHORT = /\b(cpu|dns|edac|ip|nat|nvidia|tcp|tpm)\b/gi;

/** "tcp_tuning" is "TCP tuning". */
export const plainName = (id: string): string => capital(id.replaceAll("_", " ")).replace(SHORT, (word) => word.toUpperCase());

/** Its own plain words, or its name made readable while it has none. */
export const guardName = ({ name, plainName: plain }: HostRequirement): string => plain || plainName(name);
export const guardLine = ({ plainLine, description }: HostRequirement): string => plainLine || description;

export const isMade = ({ disposition }: HostRequirement): boolean => disposition === SafeguardDisposition.READY;
const isWanted = ({ required, status }: HostRequirement): boolean => required || status === "required" || status === "opted_in";
/** It should be there and is not, or not as it should be. */
export const needsALook = (guard: HostRequirement): boolean =>
  isWanted(guard) && [SafeguardDisposition.MISSING, SafeguardDisposition.CONTENT_MISMATCH, SafeguardDisposition.PERMISSION_DENIED].includes(guard.disposition);
export const isBig = ({ risk }: HostRequirement): boolean => risk === "high";

export interface GuardSetting {
  key: string;
  name: string;
  note: string;
  kind: "switch" | "choice" | "number" | "text";
  value?: string | number | boolean;
  options: string[];
  min?: number;
  max?: number;
}

const isObject = (value: unknown): value is JsonObject => typeof value === "object" && value !== null && !Array.isArray(value);
const isPlain = (value: unknown): value is string | number | boolean => ["string", "number", "boolean"].includes(typeof value);
const KINDS: Record<string, GuardSetting["kind"]> = { boolean: "switch", integer: "number", number: "number", string: "text" };

/** The settings its own description names. Lists and secrets have no place in a row, so they are only counted. */
export function settingsOf({ configSchema, config }: HostRequirement): { settings: GuardSetting[]; others: number } {
  const properties = isObject(configSchema?.properties) ? configSchema.properties : {};
  const settings: GuardSetting[] = [];
  let others = 0;
  for (const [key, one] of Object.entries(properties)) {
    const kind = isObject(one) && typeof one.type === "string" ? KINDS[one.type] : undefined;
    if (!isObject(one) || !kind || one.secret === true || one.sensitive === true || one.format === "password") {
      others += 1;
      continue;
    }
    const value = config?.[key] ?? one.default;
    const options = Array.isArray(one.enum) ? one.enum.filter((option) => typeof option === "string") : [];
    settings.push({
      key,
      name: plainName(key),
      note: typeof one.description === "string" ? one.description : "",
      kind: options.length ? "choice" : kind,
      value: isPlain(value) ? value : undefined,
      options,
      min: typeof one.minimum === "number" ? one.minimum : undefined,
      max: typeof one.maximum === "number" ? one.maximum : undefined,
    });
  }
  return { settings, others };
}
