import { Code, ConnectError, createClient, createRouterTransport } from "@connectrpc/connect";
import { ComputersService } from "@vrooli/proto-types/compute-manager/v1/computers/computers_pb";
import type { Session } from "@vrooli/compute-ui";
import { describe, expect, it, vi } from "vitest";

import { renewing } from "./renewing";

/** A server that wants a proof, and a door that has the session it is given. */
function elsewhere(state: Session["state"], refusal = Code.Unauthenticated) {
  let proof = false;
  const session = vi.fn(() => {
    proof = state === "proven";
    return Promise.resolve<Session>({ state, challenge: "", error: "", newPassword: false, email: "", forgot: "" });
  });
  const list = vi.fn(() => {
    if (!proof) throw new ConnectError("sign in", refusal);
    return {};
  });
  const transport = createRouterTransport(({ service }) => { service(ComputersService, { listComputers: list }); });
  return { session, list, computers: createClient(ComputersService, renewing(transport, { session })) };
}

describe("looking where the server asks who it is", () => {
  it("renews a sign-in that ran out, once for everything the page asks at the same time", async () => {
    const { computers, session } = elsewhere("proven");
    await Promise.all([computers.listComputers({}), computers.listComputers({}), computers.listComputers({})]);
    expect(session).toHaveBeenCalledTimes(1);
  });

  it("stays refused without a sign-in, and doesn’t ask again and again", async () => {
    const { computers, list } = elsewhere("signed_out");
    await expect(computers.listComputers({})).rejects.toMatchObject({ code: Code.Unauthenticated });
    expect(list).toHaveBeenCalledTimes(1);
  });

  it("leaves other failures alone", async () => {
    const { computers, session } = elsewhere("proven", Code.Unavailable);
    await expect(computers.listComputers({})).rejects.toMatchObject({ code: Code.Unavailable });
    expect(session).not.toHaveBeenCalled();
  });
});
