import { createClient } from "@connectrpc/connect";
import { DraftsService } from "@vrooli/proto-types/vrooli-mail/v1/drafts/drafts_pb";
import { AccountsService } from "@vrooli/proto-types/vrooli-mail/v1/accounts/accounts_pb";
import { transport } from "./client";

export const draftsClient = createClient(DraftsService, transport);
export const accountsClient = createClient(AccountsService, transport);
