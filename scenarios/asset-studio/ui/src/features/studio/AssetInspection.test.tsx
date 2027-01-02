import { fireEvent, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Routes, Route, useLocation } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { strings } from "../../consts/strings";
import { AssetInspection } from "./AssetInspection";
import { IdentityWorkbench } from "./IdentityWorkbench";

const owner = vi.hoisted(() => ({
  listIdentities: vi.fn(),
  createIdentity: vi.fn(),
  resolveSpec: vi.fn(),
  createRender: vi.fn(),
  getRender: vi.fn(),
  getAssetCandidate: vi.fn(),
  releaseAsset: vi.fn(),
  selectCandidate: vi.fn(),
  judgeConformance: vi.fn(),
}));
vi.mock("@connectrpc/connect", async (original) => ({
  ...(await original<typeof import("@connectrpc/connect")>()),
  createClient: () => owner,
}));
vi.mock("../../api/client", () => ({ transport: {}, API_BASE: "https://example.test" }));

const labels = strings.studio;
const sha = "a".repeat(64);
const path = "/inspect?asset=file&sha256=" + sha;
const asset = {
  id: "file",
  altText: "The missing click",
  producerVersion: "cut-one",
  producingScenario: "video-studio",
  status: "in_review",
  contentSha256: sha,
  byteLength: 125n,
  rightsRef: "",
  disclosure: "Produced locally.",
  mediaType: "video/mp4",
  derivationOperation: "external-ingest:video-studio",
  width: 1920,
  height: 1080,
};
function Address() {
  return <output data-testid="address">{useLocation().search}</output>;
}
function renderPage(initial = path) {
  return renderWithProviders(
    <MemoryRouter
      initialEntries={[initial]}
      future={{ v7_relativeSplatPath: true, v7_startTransition: true }}
    >
      <Routes>
        <Route path="/" element={<IdentityWorkbench />} />
        <Route path="/inspect" element={<AssetInspection />} />
      </Routes>
      <Address />
    </MemoryRouter>,
    { withoutRouter: true },
  );
}
function confirmRights(value = "proof:123") {
  fireEvent.change(screen.getByLabelText(labels.rightsRef), { target: { value } });
  fireEvent.click(screen.getByRole("checkbox"));
}
const btn = (name: string) => screen.findByRole("button", { name });

beforeEach(() => {
  vi.resetAllMocks();
  owner.getAssetCandidate.mockResolvedValue({ asset });
  owner.releaseAsset.mockResolvedValue({
    asset: { ...asset, status: "released", releaseVersion: "released-v1", rightsRef: "proof:123" },
  });
});
afterEach(() => vi.unstubAllGlobals());

describe("Exact asset inspection", () => {
  it("requires loaded bytes, fresh consent and matching proof before confirming a release", async () => {
    renderPage();
    const video = await screen.findByLabelText(asset.altText);
    expect(video.getAttribute("src")).toContain("/api/v1/assets/file/content?preview_sha256=" + sha);
    const release = await btn(labels.rights);
    confirmRights();
    expect(release).toBeDisabled();
    fireEvent.loadedMetadata(video);
    expect(release).toBeEnabled();
    fireEvent.change(screen.getByLabelText(labels.rightsRef), { target: { value: "proof:changed" } });
    expect(release).toBeDisabled();
    confirmRights();
    fireEvent.click(release);
    expect(await screen.findByText(/released-v1/)).toBeInTheDocument();
    expect(owner.judgeConformance).not.toHaveBeenCalled();
    expect(owner.releaseAsset).toHaveBeenCalledWith(
      expect.objectContaining({ assetId: "file", expectedContentSha256: sha, rightsRef: "proof:123" }),
    );
  });
  it.each(["/inspect?asset=file", path + "&render=unrelated", "/inspect?asset=bad&sha256=invalid"])(
    "refuses an incomplete or mixed inspection URL %s",
    async (initial) => {
      renderPage(initial);
      expect(await screen.findByRole("alert")).toHaveTextContent(labels.missing);
      expect(owner.getAssetCandidate).not.toHaveBeenCalled();
      expect(owner.releaseAsset).not.toHaveBeenCalled();
    },
  );
  it.each([
    { ...asset, id: "another" },
    { ...asset, contentSha256: "b".repeat(64) },
    { ...asset, contentSha256: "" },
  ])("does not display or release an asset that differs from the source", async (changed) => {
    owner.getAssetCandidate.mockResolvedValue({ asset: changed });
    renderPage();
    expect(await screen.findByRole("alert")).toHaveTextContent(labels.missing);
    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  });
  it("requires a fresh owner read after an uncertain release acknowledgment", async () => {
    const image = { ...asset, mediaType: "image/jpeg" };
    owner.getAssetCandidate.mockResolvedValue({ asset: image });
    owner.releaseAsset.mockResolvedValue({
      asset: {
        ...image,
        status: "released",
        contentSha256: "other",
        rightsRef: "proof:123",
        releaseVersion: "wrong",
      },
    });
    renderPage();
    fireEvent.load(await screen.findByAltText(asset.altText));
    confirmRights();
    fireEvent.click(await btn(labels.rights));
    expect(await screen.findByRole("alert")).toHaveTextContent(labels.releaseError);
    expect(await btn(labels.rights)).toBeDisabled();
    owner.getAssetCandidate.mockResolvedValue({
      asset: { ...image, status: "released", releaseVersion: "found", rightsRef: "proof:123" },
    });
    fireEvent.click(await btn(labels.recheck));
    expect(await screen.findByText(/found/)).toBeInTheDocument();
    expect(owner.releaseAsset).toHaveBeenCalledTimes(1);
  });
  it("shows the pinned caption rather than interpreting the contents", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValue(
          new Response("WEBVTT\n\n<script>example()</script>", { headers: { "Content-Type": "text/vtt" } }),
        ),
    );
    owner.getAssetCandidate.mockResolvedValue({
      asset: { ...asset, mediaType: "text/vtt", width: 0, height: 0 },
    });
    renderPage();
    expect(await screen.findByText(/<script>example/)).toBeInTheDocument();
    expect(document.querySelector("article script")).toBeNull();
    expect(await btn(labels.rights)).toBeDisabled();
  });
  it("rejects substituted caption types", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("replacement")));
    owner.getAssetCandidate.mockResolvedValue({ asset: { ...asset, mediaType: "text/vtt" } });
    renderPage();
    expect(await screen.findByRole("alert")).toHaveTextContent(labels.missing);
    confirmRights();
    expect(await btn(labels.rights)).toBeDisabled();
  });
  it("preserves a queued render and reopens its completed result without a second order", async () => {
    owner.listIdentities.mockResolvedValue({
      identities: [{ id: "author", name: "The maker", version: 2, kind: "product" }],
    });
    owner.resolveSpec.mockResolvedValue({ specId: "drawing", resolvedPayload: "The description" });
    owner.createRender.mockResolvedValue({ renderId: "receipt", status: "queued", candidates: [] });
    owner.getRender
      .mockResolvedValueOnce({ render: { id: "receipt", status: "queued", candidates: [] } })
      .mockResolvedValue({
        render: {
          id: "receipt",
          status: "succeeded",
          actualCostRecorded: true,
          actualCost: 0,
          provenance: { identityVersionIds: ["author"], model: "fixture-only" },
          candidates: [{ id: "file", status: "produced" }],
        },
      });
    owner.selectCandidate.mockResolvedValue({ selected: { id: "file" } });
    owner.getAssetCandidate.mockResolvedValue({
      asset: {
        ...asset,
        derivationOperation: "generated",
        producingScenario: "asset-studio",
        producerVersion: "receipt",
        mediaType: "image/png",
      },
    });
    renderPage("/");
    fireEvent.click(await screen.findByText("The maker"));
    fireEvent.click(await btn(labels.render));
    expect(await screen.findByText(labels.unknownCost,{exact:false})).toBeInTheDocument();
    expect(screen.getByTestId("address")).toHaveTextContent("render=receipt");
    fireEvent.click(await btn(labels.recheck));
    expect(await screen.findByText(/fixture-only/)).toHaveTextContent("$0");
    fireEvent.click(await btn(labels.candidate));
    const image = await screen.findByAltText(asset.altText);
    fireEvent.load(image);
    expect(owner.judgeConformance).not.toHaveBeenCalled();
    confirmRights();
    fireEvent.click(await btn(labels.release));
    await waitFor(() =>
      expect(owner.judgeConformance).toHaveBeenCalledWith(
        expect.objectContaining({ identityVersionId: "author", assetId: "file" }),
      ),
    );
    expect(await screen.findByText(/released-v1/)).toBeInTheDocument();
    expect(owner.createRender).toHaveBeenCalledTimes(1);
  });
});
