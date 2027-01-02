import { createClient } from "@connectrpc/connect";
import { AccessService } from "@vrooli/proto-types/tunnel-manager/v1/access/access_pb";

import { transport } from "./client";

// accessClient is the generated Connect-Web client for AccessService: whether
// each published address asks a stranger to sign in, and what was done when one
// didn't. getAccessHistory asks nobody; auditAccess asks Cloudflare and every
// address from outside, which takes seconds.
export const accessClient = createClient(AccessService, transport);
