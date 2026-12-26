import { createClient } from "@connectrpc/connect";
import { AgentService } from "@vrooli/proto-types/device-control/v1/agents/agents_pb";
import { DeviceService } from "@vrooli/proto-types/device-control/v1/devices/devices_pb";
import { transport } from "./client";

export const deviceApps: Pick<ReturnType<typeof createClient<typeof DeviceService>>, "listDevices" | "launchApp"> =
  createClient(DeviceService, transport);

export const deviceAgent = createClient(AgentService, transport);
