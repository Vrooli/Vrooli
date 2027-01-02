import type { Account } from "@vrooli/proto-types/compute-manager/v1/accounts/accounts_pb";
import { Permission } from "@vrooli/proto-types/compute-manager/v1/accounts/accounts_pb";

/** Something was allowed there and a key was given, even if it no longer works. */
export const isConnected = (account: Account): boolean =>
  (account.permission === Permission.LOOK || account.permission === Permission.RENT) && account.keyState !== "missing";
