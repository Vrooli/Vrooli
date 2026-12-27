import { ConnectError } from "@connectrpc/connect";

/** Where a person can do what was refused. The library writes it behind its sentence too, for a terminal. */
const WAY_HEADER = "Vrooli-Way-Url";
export const wayOf = (error: unknown): string => ConnectError.from(error).metadata.get(WAY_HEADER) ?? "";

/** Why something was refused, in the words of who refused it. */
export function reason(error: unknown): string {
  const { rawMessage } = ConnectError.from(error);
  const way = wayOf(error);
  return way ? rawMessage.replace(`: ${way}`, "") : rawMessage;
}
