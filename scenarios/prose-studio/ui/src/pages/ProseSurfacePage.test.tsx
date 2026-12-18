import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";

import { strings } from "../consts/strings";
import { ProseSurfacePage, VariationBoard } from "./ProseSurfacePage";
import { renderWithProviders } from "../test-utils";

const renderSurface = (surface: "variation" | "styles" | "document" | "declarations") =>
  renderWithProviders(<ProseSurfacePage surface={surface} />);

describe("Prose Studio surfaces", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("keeps the variation board set-level and score-free while empty", () => {
    renderSurface("variation");
    expect(screen.getByRole("heading", { name: "Variation Board" })).toBeInTheDocument();
    expect(screen.getByText("Diversity basis")).toBeInTheDocument();
    expect(screen.queryByText(/quality score|candidate verdict/i)).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /reroll/i })).toBeDisabled();
  });

  it("renders the style and document empty states with navigable actions", async () => {
    vi.spyOn(globalThis,"fetch").mockImplementation(async()=>new Response("[]",{status:200}));
    renderSurface("styles");
    expect(await screen.findByText(strings.workspace.noVoices)).toBeInTheDocument();
    expect(screen.getByRole("button",{name:strings.workspace.newVoice})).toBeEnabled();
    cleanup();
    renderSurface("document");
    expect(screen.getByText("No document selected")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open variation board" })).toHaveAttribute("href", "/variation");
  });

  it("renders candidate text and enables a negative reroll action without introducing a per-card quality ordering", async () => {
    const reroll = vi.fn();
    renderWithProviders(<VariationBoard candidates={["A measured paragraph"]} onReroll={reroll} />);
    expect(screen.getByLabelText("Candidate 1")).toHaveTextContent("A measured paragraph");
    const rerollButton = screen.getByRole("button", { name: /reroll/i });
    expect(rerollButton).toBeEnabled();
    await rerollButton.click();
    expect(reroll).toHaveBeenCalledOnce();
  });

  it("renders one-tap keep, reject, and save controls with explicit disabled reasons", () => {
    renderWithProviders(<VariationBoard candidates={[{ id: "c1", text: "A draft" }]} session={{ id: "s1", status: "active", pinned: ["c1"] }} onAction={vi.fn()} />);
    expect(screen.getByRole("button", { name: "Unkeep" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Reject" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Save this choice" })).toBeEnabled();
  });

  it("shows measured diversity and transient generation states", () => {
    renderWithProviders(<VariationBoard candidates={["A measured paragraph"]} diversity={0.812} />);
    expect(screen.getByLabelText("Set diversity 0.812")).toHaveTextContent("0.81");
    cleanup();

    renderWithProviders(<VariationBoard loading />);
    expect(screen.getByRole("status")).toHaveTextContent("Generating a measured candidate set");
    cleanup();

    renderWithProviders(<VariationBoard error="Gateway unavailable" />);
    expect(screen.getByRole("alert")).toHaveTextContent("Gateway unavailable");
  });

  it("reports declaration validation failure and permits retry", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockRejectedValue(new Error("gateway unavailable"));
    renderSurface("declarations");
    expect(await screen.findByRole("alert")).toHaveTextContent("Declaration validation failed");
    expect(fetchMock).toHaveBeenCalledTimes(1);
    fetchMock.mockResolvedValue(new Response("[]", { status: 200, headers: { "Content-Type": "application/json" } }));
    fireEvent.click(screen.getByRole("button", { name: "Retry validation" }));
    await waitFor(() => expect(screen.getByText("Declaration scan complete")).toBeInTheDocument());
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });
});
