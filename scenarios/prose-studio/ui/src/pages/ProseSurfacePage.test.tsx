import { beforeEach } from "vitest";
import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import { proseApi } from "../api/prose";
import en from "../i18n/locales/en.json";
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";

import { ProseSurfacePage, VariationBoard } from "./ProseSurfacePage";
import { renderWithProviders } from "../test-utils";

const renderSurface = (
  surface: "variation" | "styles" | "document" | "declarations",
) => renderWithProviders(<ProseSurfacePage surface={surface} />);

const candidateLabel = "Candidate 1";
const diversityLabel = "Set diversity 0.812";
beforeEach(async () => {
  await setLocale("en");
});
describe("Prose Studio surfaces", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("keeps the variation board set-level and score-free while empty", () => {
    renderSurface("variation");
    expect(
      screen.getByRole("heading", { name: "Variation Board" }),
    ).toBeInTheDocument();
    expect(screen.getByText(en.studioTools.diversityBasis)).toBeInTheDocument();
    expect(
      screen.queryByText(/quality score|candidate verdict/i),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /reroll/i })).toBeDisabled();
  });

  it("renders the style and document empty states with navigable actions", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(() =>
      Promise.resolve(new Response("[]", { status: 200 })),
    );
    renderSurface("styles");
    expect(await screen.findByText(en.workspace.noVoices)).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: en.workspace.newVoice }),
    ).toBeEnabled();
    cleanup();
    renderSurface("document");
    expect(
      screen.getByText(en.studioTools.noDocumentSelected),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Open variation board" }),
    ).toHaveAttribute("href", "/variation");
  });

  it("renders candidate text and enables a negative reroll action without introducing a per-card quality ordering", () => {
    const reroll = vi.fn();
    renderWithProviders(
      <VariationBoard
        candidates={["A measured paragraph"]}
        onReroll={reroll}
      />,
    );
    expect(screen.getByLabelText(candidateLabel)).toHaveTextContent(
      "A measured paragraph",
    );
    const rerollButton = screen.getByRole("button", { name: /reroll/i });
    expect(rerollButton).toBeEnabled();
    fireEvent.click(rerollButton);
    expect(reroll).toHaveBeenCalledOnce();
  });

  it("renders one-tap keep, reject, and save controls with explicit disabled reasons", () => {
    renderWithProviders(
      <VariationBoard
        candidates={[{ id: "c1", text: "A draft" }]}
        session={{ id: "s1", status: "active", pinned: ["c1"] }}
        onAction={vi.fn()}
      />,
    );
    expect(screen.getByRole("button", { name: "Unkeep" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Reject" })).toBeEnabled();
    expect(
      screen.getByRole("button", { name: "Save this choice" }),
    ).toBeEnabled();
  });

  it("hides the historical perfect score on a single draft", () => {
    renderWithProviders(
      <VariationBoard candidates={["Only draft"]} diversity={1} />,
    );
    expect(screen.getByText(en.studioTools.needSecondDraft)).toBeVisible();
    expect(screen.queryByText("1.00")).not.toBeInTheDocument();
    expect(screen.queryByLabelText(i18n.t(strings.studioTools.setDiversityScore, { score: 1 }))).not.toBeInTheDocument();
  });

  it("shows a measured zero and corrects the legacy lexical label", () => {
    renderWithProviders(
      <VariationBoard
        candidates={["First draft", "First draft"]}
        basis="lexical token 1-3 gram cosine/Jaccard blend; no embeddings available"
        diversity={0}
      />,
    );
    expect(screen.getByText(en.studioTools.lexicalComparison)).toBeVisible();
    expect(screen.getByText(i18n.t(strings.studioTools.pairsCompared, { pairs: 1 }))).toBeVisible();
    expect(screen.getByLabelText(i18n.t(strings.studioTools.setDiversityScore, { score: 0 }))).toHaveTextContent("0.00");
  });

  it("honors unavailable results and reads measurements from archived candidates", async () => {
    const firstDraft = "Alpha";
    const candidates = [
      { id: "one", text: firstDraft, set_measurements: { diversity: 1 } },
      { id: "two", text: "Beta", set_measurements: { diversity: 1 } },
    ];
    const session = { id: "comparison" };
    vi.spyOn(proseApi, "generate").mockResolvedValue({
      candidates, session,
      round: { semantic_set_measurements: { diversity: 0, diversity_available: false, pair_count: 0 } },
    });
    const sessionAction = vi.spyOn(proseApi, "sessionAction").mockResolvedValue(session);
    const reroll = vi.spyOn(proseApi, "reroll").mockResolvedValue({ candidates, session, round: {} });
    renderSurface("variation");
    fireEvent.change(screen.getByPlaceholderText(en.studioTools.describeTheShippedSubject), {
      target: { value: "A narrow comparison" },
    });
    fireEvent.click(screen.getByRole("button", { name: en.studioTools.generate }));
    await screen.findByText(firstDraft);
    expect(screen.getByText(en.studioTools.noComparisonYet)).toBeVisible();
    expect(screen.queryByText("0.00")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /reroll/i }));
    expect(await screen.findByText("1.00")).toBeVisible();
    expect(sessionAction).toHaveBeenCalledWith("reject", "comparison", "one");
    expect(sessionAction).toHaveBeenCalledWith("reject", "comparison", "two");
    expect(reroll).toHaveBeenCalledWith("comparison");
  });

  it("shows measured diversity and transient generation states", () => {
    renderWithProviders(
      <VariationBoard
        candidates={["First draft", "Second draft"]}
        diversity={0.812}
      />,
    );
    expect(screen.getByLabelText(diversityLabel)).toHaveTextContent("0.81");
    cleanup();

    renderWithProviders(<VariationBoard loading />);
    expect(screen.getByRole("status")).toHaveTextContent(
      "Generating a measured candidate set",
    );
    cleanup();

    renderWithProviders(<VariationBoard error="Gateway unavailable" />);
    expect(screen.getByRole("alert")).toHaveTextContent("Gateway unavailable");
  });

  it("reports declaration validation failure and permits retry", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockRejectedValue(new Error("gateway unavailable"));
    renderSurface("declarations");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      en.studioTools.declarationValidationFailed,
    );
    expect(fetchMock).toHaveBeenCalledTimes(1);
    fetchMock.mockResolvedValue(
      new Response("[]", {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    );
    fireEvent.click(screen.getByRole("button", { name: "Retry validation" }));
    await waitFor(() =>
      expect(
        screen.getByText(en.studioTools.declarationScanComplete),
      ).toBeInTheDocument(),
    );
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });
});
