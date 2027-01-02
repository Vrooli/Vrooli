import { createClient } from "@connectrpc/connect";
import { ChannelManagerService } from "@vrooli/proto-types/channel-manager/v1/channelmanager/channel_manager_pb";
import { transport } from "./client";

// One typed contract for the campaign workspace and the operations drawer.
export const publisher = createClient(ChannelManagerService, transport);
