import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { CommitmentSchema } from "@vrooli/proto-types/personal-planner/v1/commitments/commitments_pb";
import {
  CreateGrantResponseSchema, PreviewProjectionResponseSchema, RevokeGrantResponseSchema,
  ShareGrantSchema, SharedField,
} from "@vrooli/proto-types/personal-planner/v1/sharing/sharing_pb";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { fetchCommitments } from "../../api/commitments";
import { createShare, listShares, previewShare, revokeShare } from "../../api/sharing";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { SessionContext } from "../access/workspaceSession";
import { SharingSettings } from "./SharingSettings";

vi.mock("../../api/commitments", () => ({ fetchCommitments: vi.fn() }));
vi.mock("../../api/sharing", () => ({
  createShare: vi.fn(),
  listShares: vi.fn(),
  previewShare: vi.fn(),
  revokeShare: vi.fn(),
}));

const copy = strings.pages.sharing;
const ownerCode = "a".repeat(64);
const recipientCode = "b".repeat(64);
const ownerTitle = "Prepare private supplier prototype";
const publicResult = "Deliver the prototype";
const grantId = "74a58f28-c1ff-46f1-9536-c251467f70b3";

function mountSettings() {
  const user = userEvent.setup();
  renderWithProviders(
    <SessionContext.Provider value={{ workspace: ownerCode }}>
      <SharingSettings />
    </SessionContext.Provider>,
  );
  return user;
}

async function openForm(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole("button", { name: i18n.t(copy.openShares) }));
  return within(await screen.findByRole("group", { name: i18n.t(copy.newShare) }));
}

function makeGrant(expiresAtUnixSeconds: bigint, id = grantId, result = publicResult) {
  return create(ShareGrantSchema, {
    ownerCode, grantId: id, version: 1n,
    draft: { expiresAtUnixSeconds, records: [{ commitmentId: "selected", publicResult: result }] },
  });
}

beforeEach(async () => {
  vi.resetAllMocks();
  await setLocale("en");
  vi.mocked(fetchCommitments).mockResolvedValue([
    create(CommitmentSchema, { id: "selected", result: ownerTitle }),
    create(CommitmentSchema, { id: "unselected", result: "Private later commitment" }),
  ]);
  vi.mocked(listShares).mockResolvedValue([]);
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("SharingSettings", () => {
  it("requires the workspace context supplied by the host without adding a sign-in flow", () => {
    renderWithProviders(<SharingSettings />);

    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(fetchCommitments).not.toHaveBeenCalled();
    expect(listShares).not.toHaveBeenCalled();
  });

  it("copies the recipient code and preserves manual copy when the clipboard is unavailable", async () => {
    const user = mountSettings();
    const clipboard = vi.spyOn(navigator.clipboard, "writeText")
      .mockResolvedValueOnce(undefined)
      .mockRejectedValueOnce(new DOMException("Clipboard unavailable"));
    const code = screen.getByRole("textbox", { name: i18n.t(copy.recipientCode) });
    expect(code).toHaveValue(ownerCode);
    expect(code).toHaveAttribute("readonly");
    const copyButton = screen.getByRole("button", { name: i18n.t(copy.copy) });

    await user.click(copyButton);
    expect(await screen.findByRole("status")).toHaveTextContent("Copied.");
    expect(clipboard).toHaveBeenCalledWith(ownerCode);
    await user.click(copyButton);
    expect(await screen.findByText(i18n.t(copy.manualCopy))).toBeVisible();
    expect(code).toHaveValue(ownerCode);
    expect(fetchCommitments).not.toHaveBeenCalled();
    expect(listShares).not.toHaveBeenCalled();
  });

  it("validates record, field and recipient selection before sending an exact preview and claiming the grant", async () => {
    const user = mountSettings();
    const grant = makeGrant(BigInt(Math.floor(Date.now() / 1000) + 3600));
    vi.mocked(listShares).mockResolvedValueOnce([]).mockResolvedValue([grant]);
    vi.mocked(previewShare).mockResolvedValue(create(PreviewProjectionResponseSchema, {
      previewDigest: "reviewed",
      projection: { commitments: [{ result: publicResult, forecastDate: "2030-05-10" }] },
    }));
    vi.mocked(createShare).mockResolvedValue(create(CreateGrantResponseSchema, { grant }));
    const form = await openForm(user);
    const previewButton = form.getByRole("button", { name: i18n.t(copy.preview) });
    const record = form.getByRole("checkbox", { name: ownerTitle });
    const recipient = form.getByRole("textbox", { name: i18n.t(copy.recipientCode) });
    expect(previewButton).toBeDisabled();
    expect(screen.queryByRole("button", { name: i18n.t(copy.create) })).not.toBeInTheDocument();

    await user.click(record);
    expect(form.getByRole("textbox", { name: i18n.t(copy.publicField, { field: i18n.t(copy.result) }) })).toHaveValue("");
    for (const name of [copy.result, copy.status, copy.promisedBoundary, copy.updatedAt].map((key) => i18n.t(key))) {
      await user.click(form.getByRole("checkbox", { name }));
    }
    expect(previewButton).toBeDisabled();
    await user.click(form.getByRole("checkbox", { name: i18n.t(copy.result) }));
    await user.click(form.getByRole("checkbox", { name: i18n.t(copy.forecast) }));
    await user.click(record);
    expect(previewButton).toBeDisabled();
    await user.click(record);
    expect(form.getByRole("textbox", { name: i18n.t(copy.publicField, { field: i18n.t(copy.result) }) })).toHaveValue("");

    await user.type(recipient, "wrong-code");
    await user.type(form.getByRole("textbox", { name: i18n.t(copy.publicField, { field: i18n.t(copy.result) }) }), publicResult);
    await user.click(previewButton);
    expect(recipient).toBeInvalid();
    expect(previewShare).not.toHaveBeenCalled();
    fireEvent.change(recipient, { target: { value: recipientCode } });
    await user.click(previewButton);

    const preview = within(await screen.findByRole("article"));
    expect(preview.getByRole("heading", { name: publicResult })).toBeVisible();
    expect(preview.getByText(i18n.t(copy.forecast))).toBeVisible();
    expect(preview.queryByText(ownerTitle)).not.toBeInTheDocument();
    expect(previewShare).toHaveBeenCalledWith(expect.objectContaining({
      recipientCode,
      fields: [SharedField.RESULT, SharedField.FORECAST],
      records: [expect.objectContaining({ commitmentId: "selected", publicResult })],
      expiresAtUnixSeconds: expect.any(BigInt),
    }));
    expect(createShare).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: i18n.t(copy.create) }));
    expect(await screen.findByText(i18n.t(copy.created))).toBeVisible();
    expect(createShare).toHaveBeenCalledWith(vi.mocked(previewShare).mock.calls[0]?.[0], "reviewed");
    const link = new URL(`/shared#${ownerCode}.${grantId}`, window.location.origin).href;
    expect(await screen.findByRole("textbox", { name: i18n.t(copy.shareLink) })).toHaveValue(link);
  });

  it("discards previews after editing and asks for a fresh preview if the server detects a change", async () => {
    const user = mountSettings();
    vi.mocked(previewShare).mockResolvedValue(create(PreviewProjectionResponseSchema, {
      previewDigest: "reviewed",
      projection: { commitments: [{ result: publicResult }] },
    }));
    vi.mocked(createShare).mockRejectedValueOnce(new ConnectError("stale preview", Code.FailedPrecondition));
    const form = await openForm(user);
    fireEvent.change(form.getByRole("textbox", { name: i18n.t(copy.recipientCode) }), { target: { value: recipientCode } });
    await user.click(form.getByRole("checkbox", { name: ownerTitle }));
    const resultInput = form.getByRole("textbox", { name: i18n.t(copy.publicField, { field: i18n.t(copy.result) }) });
    await user.type(resultInput, publicResult);
    const previewButton = form.getByRole("button", { name: i18n.t(copy.preview) });
    await user.click(previewButton);
    expect(await screen.findByRole("button", { name: i18n.t(copy.create) })).toBeVisible();

    await user.type(resultInput, " today");
    expect(screen.queryByRole("button", { name: i18n.t(copy.create) })).not.toBeInTheDocument();
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
    await user.click(previewButton);
    await user.click(await screen.findByRole("button", { name: i18n.t(copy.create) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Review a fresh preview before granting access");
  });

  it("requires explicit revocation and removes the link only after the server confirms it", async () => {
    const user = mountSettings();
    const now = BigInt(Math.floor(Date.now() / 1000));
    const active = makeGrant(now + 3600n);
    const expired = makeGrant(now - 1n, "expired", "Past delivery");
    vi.mocked(listShares).mockResolvedValue([active, expired]);
    vi.mocked(revokeShare)
      .mockRejectedValueOnce(new ConnectError("offline", Code.Unavailable))
      .mockImplementationOnce(() => {
        const revoked = create(ShareGrantSchema, { ...active, revokedAtUnixSeconds: now, version: 2n });
        vi.mocked(listShares).mockResolvedValue([revoked, expired]);
        return Promise.resolve(create(RevokeGrantResponseSchema, { grant: revoked }));
      });
    await user.click(screen.getByRole("button", { name: i18n.t(copy.openShares) }));
    const issued = within(await screen.findByRole("region", { name: i18n.t(copy.issued) }));
    const expiredArticle = (await issued.findByRole("heading", { name: "Past delivery" })).closest("article");
    if (!expiredArticle) throw new Error("Expected the expired grant's article");
    const expiredShare = within(expiredArticle);
    expect(expiredShare.getByText(i18n.t(copy.expired))).toBeVisible();
    expect(expiredShare.queryByRole("textbox")).not.toBeInTheDocument();

    await user.click(issued.getByRole("button", { name: i18n.t(copy.revoke) }));
    expect(revokeShare).not.toHaveBeenCalled();
    await user.click(issued.getByRole("button", { name: i18n.t(copy.cancel) }));
    expect(issued.queryByRole("button", { name: i18n.t(copy.confirm) })).not.toBeInTheDocument();
    await user.click(issued.getByRole("button", { name: i18n.t(copy.revoke) }));
    await user.click(issued.getByRole("button", { name: i18n.t(copy.confirm) }));
    expect(await issued.findByRole("alert")).toHaveTextContent("Access couldn’t be revoked");
    expect(issued.getByRole("textbox", { name: i18n.t(copy.shareLink) })).toBeVisible();

    await user.click(issued.getByRole("button", { name: i18n.t(copy.confirm) }));
    expect(await issued.findByText(i18n.t(copy.revoked))).toBeVisible();
    expect(issued.queryByRole("textbox", { name: i18n.t(copy.shareLink) })).not.toBeInTheDocument();
    expect(revokeShare).toHaveBeenNthCalledWith(2, grantId);
  });

  it("explains an empty workspace and can close sharing management", async () => {
    const user = mountSettings();
    vi.mocked(fetchCommitments).mockResolvedValue([]);
    await user.click(screen.getByRole("button", { name: i18n.t(copy.openShares) }));
    expect(await screen.findByText(i18n.t(copy.noCommitments))).toBeVisible();
    expect(await screen.findByText(i18n.t(copy.noShares))).toBeVisible();
    await user.click(screen.getByRole("button", { name: i18n.t(copy.closeShares) }));
    await waitFor(() => expect(screen.queryByRole("heading", { name: i18n.t(copy.issued) })).not.toBeInTheDocument());
  });
});
