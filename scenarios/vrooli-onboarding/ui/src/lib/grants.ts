import { timestampFromDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import type { PermissionDescriptor } from "@vrooli/proto-types/vrooli-onboarding/v1/permissions/permissions_pb";

/** The kinds of the permission registry that this screen explains. Everything else has a screen of its own. */
export const WAITS = "pending-operator-decision";
export const STANDING = "standing-grant";
export const SENT_KEY = "sealed-credential-grant";
export const SEND_KEY = "credential-grant-create";
export const TAKE_KEY_BACK = "credential-grant-revoke";
export const STARTS = "cli-manifest-catalog";
export const OUTSIDE = "approved-dependency-registry";

/** Each kind has its own owner and its own shape, so a value is read with care and a missing piece stays missing. */
export type Value = Record<string, unknown>;

const asValue = (raw: unknown): Value => (typeof raw === "object" && raw !== null && !Array.isArray(raw) ? (raw as Value) : {});
export const readValue = (bytes: Uint8Array): Value => {
  try {
    return asValue(JSON.parse(new TextDecoder().decode(bytes)));
  } catch {
    return {};
  }
};
export const text = (from: Value, name: string): string => (typeof from[name] === "string" ? from[name] : "");
export const texts = (from: Value, name: string): string[] => (Array.isArray(from[name]) ? from[name].filter((one): one is string => typeof one === "string") : []);
export const values = (from: Value, name: string): Value[] => (Array.isArray(from[name]) ? from[name].map(asValue) : []);
export function moment(from: Value, name: string): Timestamp | undefined {
  const day = new Date(text(from, name));
  return Number.isNaN(day.getTime()) ? undefined : timestampFromDate(day);
}

/** Taking a key back counts on the revision its owner wrote into the offer. */
export const revisionOf = ({ schemaVersion }: PermissionDescriptor): string => /expected=(\d+)$/.exec(schemaVersion)?.[1] ?? /#(\d+)$/.exec(schemaVersion)?.[1] ?? "";
