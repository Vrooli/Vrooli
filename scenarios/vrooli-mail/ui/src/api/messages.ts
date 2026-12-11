import { createClient } from "@connectrpc/connect";
import { MessagesService } from "@vrooli/proto-types/vrooli-mail/v1/messages/messages_pb";
import { transport } from "./client";

export const messagesClient = createClient(MessagesService, transport);
