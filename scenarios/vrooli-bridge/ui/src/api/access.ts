import { createClient } from "@connectrpc/connect";
import { AccessService } from "@vrooli/proto-types/vrooli-bridge/v1/access/access_pb";

import { transport } from "./client";

/**
 * What the first computer may do on this one, and what it asks for while a
 * person here limits it. Only a person here answers or changes the limit.
 */
export const accessClient = createClient(AccessService, transport);

export interface ReceivedAsk {
  id: string;
  level: string;
  reason: string;
  askedBy: string;
}

export const LEVELS = ["look-only", "operate", "full-control"] as const;

export interface ReceivedAccess {
  asks: ReceivedAsk[];
  allowedLevel: string;
  limitSetBy: string;
  joined: boolean;
  limitUnreadable: boolean;
}
