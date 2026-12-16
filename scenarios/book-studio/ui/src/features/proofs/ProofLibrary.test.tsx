import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";

import { renderWithProviders } from "../../test-utils";
import { ProofLibrary } from "./ProofLibrary";

afterEach(() => vi.unstubAllGlobals());

const proofID = "a".repeat(64);
const secondID = "b".repeat(64);
const summary = {
  proof_id: proofID, edition_id: proofID, title: "A Place Out of the Rain", version: "0.3.0",
  template_id: "picture-book", page_count: 32, audit_passed: true, audit_failures: [], audit_warnings: [],
  cover_count: 1, scene_count: 1, spread_count: 1, cover_front: "covers/v1-cover-front.png",
};
const second = { ...summary, proof_id: secondID, edition_id: secondID, title: "Board Book", version: "0.1.0", template_id: "board-book" };
const record = {
  ...summary, proof_id: proofID, edition_id: proofID,
  package: { pdf_sha256: "f".repeat(64), pdf_bytes: 100, epub_sha256: "e".repeat(64), epub_bytes: 50 },
  audit: {
    passed: true, failures: [], warnings: [],
    gates: [{ id: "files", label: "File hashes match", passed: true, detail: "1 file" }],
  },
  covers: [{
    slug: "v1-cover", style_id: "gouache-storybook-cover", style_name: "Gouache Storybook",
    front_asset: "covers/v1-cover-front.png", wrap_asset: "covers/v1-cover-wrap.png",
    pdf_asset: "covers/v1-cover-cover.pdf", receipt_asset: "covers/v1-cover-receipt.json",
    contrast: 17.8, palette: { paper: "#ffffff", ink: "#121820", accent: "#a04a2f" },
  }],
  scenes: [{ id: "scene-1", number: 1, asset: "scenes/scene-1.jpg", seed: 42, model: "flux-2-klein-4b",
             tier: "local-gpu", style_id: "gouache-picturebook-illustration", prompt: "A moth on the glass." }],
  spreads: [{ spread: 1, pages: [5, 6], asset: "spreads/spread-01.png" }],
  preview: { contact_sheet: "contact-sheet.png" },
};
const secondRecord = { ...record, proof_id: secondID, edition_id: secondID, title: "Board Book", version: "0.1.0",
  covers: [{ ...record.covers[0], slug: "board-cover", style_name: "Mid-Century Modern" }] };

it("renders proof summaries, audit gates, cover directions and scene provenance and switches proofs", async () => {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = new URL(url, window.location.origin).pathname;
    if (path.endsWith("/proofs")) return Response.json({ count: 2, proofs: [summary, second] });
    if (path.endsWith(`/proofs/${proofID}`)) return Response.json(record);
    if (path.endsWith(`/proofs/${secondID}`)) return Response.json(secondRecord);
    throw new Error(`Unexpected request: ${path}`);
  }));
  const user = userEvent.setup();
  renderWithProviders(<ProofLibrary />);

  const first = await screen.findByText("A Place Out of the Rain");
  expect(first).toBeInTheDocument();
  expect(await screen.findByText("File hashes match")).toBeInTheDocument();
  expect(screen.getByText("Gouache Storybook")).toBeInTheDocument();
  expect(screen.getByText(/A moth on the glass\./)).toBeInTheDocument();
  const pdfLink = screen.getByRole("link", { name: "proofs.openPdf" });
  expect(pdfLink.getAttribute("href")).toContain(`/editions/${proofID}/proof/pdf`);
  const wholeBookLink = screen.getByRole("link", { name: "proofs.wholeBookPdf" });
  expect(wholeBookLink.getAttribute("href")).toContain(`/editions/${proofID}/proof/whole-book`);
  const coverImage = screen.getByAltText(/A Place Out of the Rain — Gouache Storybook/);
  expect(coverImage.getAttribute("src")).toContain(`/proofs/${proofID}/asset/covers/v1-cover-front.png`);

  await user.click(screen.getByText("Board Book"));
  expect(await screen.findByText("Mid-Century Modern")).toBeInTheDocument();
  const covers = screen.getByTestId("proofs-covers");
  expect(within(covers).getByAltText(/Board Book — Mid-Century Modern/)).toBeInTheDocument();
});

it("shows forbidden state when the library denies read access", async () => {
  vi.stubGlobal("fetch", vi.fn(async () => new Response(null, { status: 403 })));
  renderWithProviders(<ProofLibrary />);
  expect(await screen.findByRole("alert")).toHaveTextContent("proofs.forbidden");
});
