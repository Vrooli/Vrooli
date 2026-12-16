import { createClient } from "@connectrpc/connect";
import { OutreachService } from "@vrooli/proto-types/content-desk/v1/outreach/outreach_pb";

import { transport } from "./client";

export const outreachClient = createClient(OutreachService, transport);
