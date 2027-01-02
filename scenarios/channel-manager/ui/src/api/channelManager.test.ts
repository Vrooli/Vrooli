import { expect, it, vi } from "vitest";
import { publisher } from "./channelManager";

vi.mock("./client", async () => {
  const { createRouterTransport } = await import("@connectrpc/connect");
  const { ChannelManagerService } = await import("@vrooli/proto-types/channel-manager/v1/channelmanager/channel_manager_pb");
  return { transport: createRouterTransport((router) =>
    router.service(ChannelManagerService, {
      prepareWorkspaceRelease: (request) => ({
        draftId: request.postId.toString(),
        scheduledAt: request.scheduledAt,
        status: "preview",
      }),
    }),
  ) };
});

it("sends an exact offset and integer through the generated release client", async () => {
  const scheduledAt = "2027-11-07T01:15:00-05:00";
  const postId = 9223372036854775807n;
  expect(await publisher.prepareWorkspaceRelease({postId, scheduledAt})).toMatchObject({
    draftId: postId.toString(), scheduledAt, status: "preview",
  });
});
