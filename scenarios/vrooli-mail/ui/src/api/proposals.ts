import { createClient } from "@connectrpc/connect";
import { ProposalsService } from "@vrooli/proto-types/vrooli-mail/v1/proposals/proposals_pb";
import { transport } from "./client";

export const proposalsClient = createClient(ProposalsService, transport);
