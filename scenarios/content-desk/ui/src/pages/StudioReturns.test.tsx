import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { DraftSchema, StudioReturnSchema } from "@vrooli/proto-types/content-desk/v1/artifacts/artifacts_pb";

import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { CollectionComparison } from "./CollectionComparison";
import { StudioReturns } from "./StudioReturns";

const client = vi.hoisted(() => ({
  getDraftCurrentRevision: vi.fn(),
  getDraftRevision: vi.fn(),
  getReleaseReadiness: vi.fn(),
  listStudioReturns: vi.fn(),
  decideStudioReturn: vi.fn(),
}));
vi.mock("../api/artifacts", () => ({ artifactsClient: client }));

const draft = create(DraftSchema, {
  id: "draft",
  projectId: "project",
  campaignId: "campaign",
  body: "Saved copy.",
});
const base = {
  draftId: draft.id,
  projectId: draft.projectId,
  campaignId: draft.campaignId,
  baseRevisionId: "base",
};
const collection = { id: "collection", name: "Two openings", projectId: draft.projectId };
const pins = [{ collectionId: collection.id, draftId: draft.id, revisionId: base.baseRevisionId }];
const state = {
  workScope: "production",
  decision: "hold",
  approval: "absent",
  execution: "not_requested",
  reasons: [{ owner: "asset-studio", action: "Compare the takes." }],
  preview: {
    ...base,
    title: "Saved",
    body: draft.body,
    draftRevisionId: base.baseRevisionId,
    attachments: [],
  },
};
const words = strings.pages.studio;
const compare = strings.pages.comparison;

function take(role: string, position: number, mediaType: string, version = "cut-one") {
  return create(StudioReturnSchema, {
    ...base,
    id: role,
    assetStatus: "released",
    disposition: "pending",
    brief: "Explain the jump.",
    candidate: {
      producerVersion: version,
      producingScenario: "video-studio",
      role,
      position,
      mediaType,
      language: "en",
      contentSha256: "sha-" + role,
      releaseVersion: "pin-" + role,
      assetId: "asset-" + role,
      rightsRef: "proof",
      altText: "Show " + role,
      width: mediaType.startsWith("text") ? 0 : 1920,
    },
  });
}
const film = take("film", 0, "video/mp4");
const poster = take("thumbnail", 1, "image/jpeg");
const captions = take("captions", 2, "text/vtt");
const portrait = take("portrait", 0, "video/mp4", "cut-two");
const feed = take("feed", 0, "video/mp4", "cut-three");
const other = take("portrait-thumbnail", 1, "image/png", "cut-two");
const results = [captions, other, poster, film, portrait, feed];
function Location() {
  return <output data-testid="address">{useLocation().search}</output>;
}
const changed = vi.fn();

function renderPage(search = "?draft=draft") {
  const content = search.includes("compare=") ? (
    <CollectionComparison collection={collection} pins={pins} />
  ) : (
    <StudioReturns draft={draft} project="The project" onChange={changed} />
  );
  return renderWithProviders(
    <MemoryRouter
      initialEntries={["/content" + search]}
      future={{ v7_relativeSplatPath: true, v7_startTransition: true }}
    >
      {content}
      <Location />
    </MemoryRouter>,
    { withoutRouter: true },
  );
}
const button = (name: string) => screen.findByRole("button", { name });

beforeEach(() => {
  vi.resetAllMocks();
  vi.stubGlobal(
    "fetch",
    vi
      .fn()
      .mockResolvedValue({
        ok: true,
        json: async () => ({ scenario: "asset-studio", url: "https://assets.example.test" }),
      }),
  );
  client.getDraftCurrentRevision.mockResolvedValue({
    currentRevision: { ...base, body: draft.body, revisionId: "base", bodySha256: "guard" },
  });
  client.getDraftRevision.mockResolvedValue({
    revision: { ...base, revisionId: "base", body: draft.body, attachments: [] },
  });
  client.getReleaseReadiness.mockResolvedValue(state);
  client.listStudioReturns.mockResolvedValue({ results });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("Returned media", () => {
  it("adopts only the explicitly selected companions of the pinned cut in slot order", async () => {
    client.decideStudioReturn.mockResolvedValue({ result: { id: film.id, disposition: "adopted" } });
    renderPage();
    const video = await screen.findByLabelText("Show film");
    expect(await screen.findByRole("link", { name: words.inspect })).toHaveAttribute(
      "href",
      "https://assets.example.test/inspect?asset=asset-film&sha256=sha-film",
    );
    expect(video.getAttribute("poster")).toContain("preview_sha256=sha-thumbnail");
    expect(video.querySelector("track")).toHaveAttribute("srclang", "en");
    expect(screen.getAllByRole("checkbox")).toHaveLength(2);
    const still = screen.getByRole("checkbox", { name: /^thumbnail/ });
    fireEvent.click(screen.getByRole("checkbox", { name: /^captions/ }));
    fireEvent.click(still);
    fireEvent.click(still);
    expect(still).not.toBeChecked();
    fireEvent.click(still);
    fireEvent.click(await button(words.adopt));
    await waitFor(() => expect(changed).toHaveBeenCalledTimes(1));
    expect(client.decideStudioReturn).toHaveBeenCalledWith({
      disposition: "adopted",
      returnId: "film",
      correction: "",
      expectedReleaseVersion: "pin-film",
      companions: [
        { returnId: "thumbnail", expectedReleaseVersion: "pin-thumbnail" },
        { returnId: "captions", expectedReleaseVersion: "pin-captions" },
      ],
      guard: {
        draftId: "draft",
        revisionId: "base",
        bodySha256: "guard",
        idempotencyKey: "take:film:adopted",
      },
    });
  });

  it("loads the exact subtitle text and thumbnail, excluding other cuts even after changing orientation", async () => {
    const fetch = vi
      .fn()
      .mockImplementation(async (url: string) =>
        url.endsWith("/external-url")
          ? { ok: true, json: async () => ({ scenario: "asset-studio", url: "https://assets.example.test" }) }
          : new Response("WEBVTT\n\nThe first movement.", { headers: { "Content-Type": "text/vtt" } }),
      );
    vi.stubGlobal("fetch", fetch);
    renderPage();
    fireEvent.click(await button(words.captions));
    expect(await screen.findByText(/The first movement/)).toBeInTheDocument();
    expect(fetch).toHaveBeenCalledWith(
      expect.stringContaining("asset-captions/content?preview_sha256=sha-captions"),
      expect.anything(),
    );
    fireEvent.click(await button(words.thumbnail));
    expect(await screen.findByAltText("Show thumbnail")).toBeInTheDocument();
    fireEvent.click(await button(words.portrait));
    expect((await screen.findByLabelText("Show portrait")).getAttribute("poster")).toContain(
      "sha-portrait-thumbnail",
    );
    fireEvent.click(await button(words.feed));
    expect(await screen.findByLabelText("Show feed")).not.toHaveAttribute("poster");
    expect(screen.getByTestId("address")).toHaveTextContent("take=feed");
    expect(client.decideStudioReturn).not.toHaveBeenCalled();
  });

  it("keeps stale bases visible, preserves the refusal and never adopts the newer draft", async () => {
    const declined = {
      ...film,
      baseRevisionId: "previous",
      disposition: "declined",
      correction: "Use the wide establishing shot.",
    };
    client.listStudioReturns.mockResolvedValue({
      results: [declined, { ...portrait, baseRevisionId: "previous" }],
    });
    client.getDraftRevision.mockResolvedValue({
      revision: { ...base, revisionId: "previous", body: "Earlier copy.", attachments: [poster.candidate] },
    });
    renderPage();
    expect(await screen.findByText("Earlier copy.")).toBeInTheDocument();
    expect(screen.getByText(declined.correction)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: words.adopt })).not.toBeInTheDocument();
    fireEvent.click(await button(words.portrait));
    expect(await screen.findByText(words.stale)).toBeInTheDocument();
    expect(await button(words.adopt)).toBeDisabled();
    expect(client.decideStudioReturn).not.toHaveBeenCalled();
  });

  it("does not accept a response for a different return and keeps the prior release available for comparison", async () => {
    client.getReleaseReadiness.mockResolvedValue({
      ...state,
      preview: { ...state.preview, attachments: [feed.candidate] },
    });
    client.decideStudioReturn.mockResolvedValue({ result: { id: "feed", disposition: "adopted" } });
    renderPage();
    expect(await screen.findByText(words.replacing)).toBeInTheDocument();
    expect(screen.getByLabelText("Show feed").getAttribute("src")).toContain(
      "release_version=pin-feed&content_sha256=sha-feed",
    );
    fireEvent.click(await button(words.adopt));
    expect(await screen.findByRole("alert")).toHaveTextContent(words.unavailable);
    expect(changed).not.toHaveBeenCalled();
  });

  it("refuses mixed campaign results, then rechecks and opens only the discovered writing studio with an opaque ID", async () => {
    client.listStudioReturns
      .mockResolvedValueOnce({ results: [{ ...film, campaignId: "different" }] })
      .mockResolvedValue({ results: [] });
    const fetch = vi
      .fn()
      .mockResolvedValueOnce({
        ok: true,
        json: async () => ({ scenario: "wrong", url: "https://example.test" }),
      })
      .mockResolvedValueOnce({
        ok: true,
        json: async () => ({ scenario: "prose-studio", url: "https://example.test/old?private=1" }),
      });
    vi.stubGlobal("fetch", fetch);
    renderPage();
    expect(await screen.findByRole("alert")).toHaveTextContent(words.stale);
    fireEvent.click(await button(words.refresh));
    expect(await screen.findByText(words.noTakes)).toBeInTheDocument();
    fireEvent.click(await button(words.prose));
    expect(await screen.findByRole("alert")).toHaveTextContent(words.proseUnavailable);
    fireEvent.click(await button(words.prose));
    expect(await screen.findByRole("link", { name: words.proseOpen })).toHaveAttribute(
      "href",
      "https://example.test/new?mode=import&draftId=draft",
    );
    fireEvent.click(await button(strings.pages.content.open));
    await waitFor(() =>
      expect(screen.getByTestId("address")).toHaveTextContent("return=%2Fcontent%3Fdraft%3Ddraft"),
    );
  });

  it("does not substitute a private preview for withdrawn media or incorrect caption bytes", async () => {
    const withdrawn = { ...film, assetStatus: "withdrawn", candidate: { ...film.candidate, rightsRef: "" } };
    client.listStudioReturns.mockResolvedValue({ results: [withdrawn, captions] });
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("unexpected content")));
    renderPage();
    expect(await screen.findByText(words.rightsMissing)).toBeInTheDocument();
    expect(await button(words.adopt)).toBeDisabled();
    fireEvent.click(await button(words.captions));
    expect(await screen.findByText(words.unavailable)).toBeInTheDocument();
    expect(screen.queryByText("unexpected content")).not.toBeInTheDocument();
  });
});

describe("Saved comparisons", () => {
  beforeEach(() => {
    vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {});
    vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue(undefined);
  });

  it("restores a paused moment on both cuts and resets the moment when changing versions", async () => {
    renderPage("?compare=collection&first=film&second=portrait&at=1.250");
    const first = await screen.findByLabelText("Show film");
    const second = await screen.findByLabelText("Show portrait");
    expect(first.querySelector("track")).not.toHaveAttribute("default");
    expect(first).toBeInstanceOf(HTMLVideoElement);
    Object.defineProperty(first, "duration", { value: 27 });
    Object.defineProperty(second, "duration", { value: 13 });
    fireEvent.loadedMetadata(second);
    expect(first).toHaveProperty("currentTime", 1.25);
    expect(second).toHaveProperty("currentTime", 1.25);
    const slider = screen.getByRole("slider");
    expect(slider).toHaveAttribute("max", "13");
    fireEvent.click(await button(compare.play));
    expect(HTMLMediaElement.prototype.play).toHaveBeenCalledTimes(2);
    expect(first).toHaveProperty("muted", true);
    fireEvent.timeUpdate(first, { target: { currentTime: 4.5 } });
    fireEvent.click(await button(compare.pause));
    await waitFor(() => expect(second).toHaveProperty("currentTime", 4.5));
    expect(screen.getByTestId("address")).toHaveTextContent("at=4.500");
    fireEvent.change(slider, { target: { value: "2.25" } });
    await waitFor(() => expect(first).toHaveProperty("currentTime", 2.25));
    expect(second).toHaveProperty("currentTime", 2.25);
    fireEvent.change(screen.getByLabelText(compare.first), { target: { value: "feed" } });
    expect(await screen.findByLabelText("Show feed")).toBeInTheDocument();
    expect(screen.getByTestId("address")).not.toHaveTextContent("at=");
    fireEvent.change(screen.getByLabelText(compare.second), { target: { value: "base" } });
    await waitFor(() => expect(screen.queryByRole("slider")).not.toBeInTheDocument());
    expect(screen.getByTestId("address")).toHaveTextContent("second=base");
  });

  it("does not start either player on a bad time, then recovers when the viewer drags the timeline", async () => {
    renderPage("?compare=collection&first=film&second=portrait&at=999.50");
    const first = await screen.findByLabelText("Show film");
    const second = await screen.findByLabelText("Show portrait");
    Object.defineProperty(first, "duration", { value: 10 });
    Object.defineProperty(second, "duration", { value: 12 });
    fireEvent.loadedMetadata(first);
    expect(await screen.findByRole("alert")).toHaveTextContent(compare.invalidMoment);
    expect(HTMLMediaElement.prototype.play).not.toHaveBeenCalled();
    fireEvent.change(screen.getByRole("slider"), { target: { value: "3" } });
    await waitFor(() => expect(screen.queryByRole("alert")).not.toBeInTheDocument());
    expect(second).toHaveProperty("currentTime", 3);
    vi.spyOn(HTMLMediaElement.prototype, "play").mockRejectedValue(new Error("Playback blocked"));
    fireEvent.click(await button(compare.play));
    expect(await screen.findByRole("alert")).toHaveTextContent(words.unavailable);
  });

  it("requires an explicit reset after a missing selection and preserves a declined take's feedback", async () => {
    client.listStudioReturns.mockResolvedValue({
      results: [film, { ...portrait, correction: "Cut the pause.", disposition: "declined" }],
    });
    renderPage("?compare=collection&first=unknown&second=film");
    fireEvent.click(await button(compare.reset));
    expect(await screen.findByText("Cut the pause.")).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByTestId("address")).toHaveTextContent("first=film&second=portrait"),
    );
    expect(client.decideStudioReturn).not.toHaveBeenCalled();
  });

  it("refuses a collection whose source now resolves to another project", async () => {
    client.getReleaseReadiness.mockResolvedValue({
      ...state,
      preview: { ...state.preview, projectId: "other" },
    });
    renderPage("?compare=collection");
    expect(await screen.findByRole("alert")).toHaveTextContent(words.unavailable);
    expect(screen.queryByRole("slider")).not.toBeInTheDocument();
  });
});
