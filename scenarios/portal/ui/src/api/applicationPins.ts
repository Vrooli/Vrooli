import { createClient, type CallOptions } from "@connectrpc/connect";
import { ApplicationPinService } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import { transport } from "./client";
import type { ChatAccess } from "./chat";

const client = createClient(ApplicationPinService, transport);
function options(access?: ChatAccess): CallOptions | undefined {
  access?.signal.throwIfAborted();
  if (access?.account && (!access.account.token || access.account.expires <= Date.now())) throw new Error("Portal account authentication required");
  const result: CallOptions = {};
  if (access?.account) result.headers = { Authorization: `Bearer ${access.account.token}` };
  if (access?.signal) result.signal = access.signal;
  return result.headers || result.signal ? result : undefined;
}
export async function listApplicationPins(access?: ChatAccess): Promise<string[]> {
  const response = await client.listPinnedApplications({}, options(access));
  return response.applications.map(item => item.scenario);
}
export async function setApplicationPin(scenario: string, pinned: boolean, access?: ChatAccess): Promise<string[]> {
  const response = await client.setPinnedApplication({ scenario, pinned }, options(access));
  return response.applications.map(item => item.scenario);
}
