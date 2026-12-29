import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { ProfileSchema } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";
import { WorkspaceSchema } from "@vrooli/proto-types/nutrition-planner/v1/workspace/workspace_pb";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { readSetupProfile } from "./setupProfile";

const getProfile = vi.hoisted(() => vi.fn());
vi.mock("../../api/profile", () => ({ getProfile }));

describe("Setup profile discovery", () => {
  const workspace = (hasProfile?: boolean) => create(WorkspaceSchema, { id: "personal", hasProfile });
  beforeEach(() => { getProfile.mockReset(); });

  it("opens first setup without a failing profile read", async () => {
    await expect(readSetupProfile(workspace(false))).resolves.toBeUndefined();
    expect(getProfile).not.toHaveBeenCalled();
  });

  it("reads an unfinished draft without treating it as an empty kitchen", async () => {
    const draft = create(ProfileSchema, { workspaceId: "personal", revision: 2n, draftJson: '{"step":1}' });
    getProfile.mockResolvedValueOnce(draft);
    await expect(readSetupProfile(workspace(true))).resolves.toBe(draft);
    expect(getProfile).toHaveBeenCalledWith("personal");
  });

  it("distinguishes legacy absence, an unexpectedly missing draft and other failures", async () => {
    const missing = new ConnectError("missing", Code.NotFound);
    getProfile.mockRejectedValue(missing);
    await expect(readSetupProfile(workspace())).resolves.toBeUndefined();
    await expect(readSetupProfile(workspace(true))).rejects.toBe(missing);
    const unavailable = new ConnectError("server down", Code.Unavailable);
    getProfile.mockRejectedValue(unavailable);
    await expect(readSetupProfile(workspace())).rejects.toBe(unavailable);
  });
});
