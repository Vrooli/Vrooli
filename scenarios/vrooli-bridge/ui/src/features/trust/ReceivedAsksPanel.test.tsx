import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { selectors } from "../../consts/selectors";
import { i18n } from "../../i18n";
import { renderWithProviders } from "../../test-utils";

const { listReceivedAsks, answerReceivedAsk } = vi.hoisted(() => ({ listReceivedAsks: vi.fn(), answerReceivedAsk: vi.fn() }));
vi.mock("../../api/access", () => ({ accessClient: { listReceivedAsks, answerReceivedAsk } }));

import { ReceivedAsksPanel } from "./ReceivedAsksPanel";

const ask = { id: "ask-1", level: "full-control", reason: "To change apps on this computer.", askedBy: "Demo, on laptop" };

describe("ReceivedAsksPanel", () => {
  beforeEach(() => {
    listReceivedAsks.mockReset().mockResolvedValue({ asks: [ask] });
    answerReceivedAsk.mockReset().mockResolvedValue({});
  });

  it("shows who asks, for what and why", async () => {
    await i18n.changeLanguage("en");
    renderWithProviders(<ReceivedAsksPanel />);
    const row = await screen.findByTestId(selectors.trust.asks.row({ id: "ask-1" }));
    expect(row).toHaveTextContent("Demo, on laptop asks to do anything on this computer");
    expect(row).toHaveTextContent(ask.reason);
  });

  it.each([[true, "allow"], [false, "refuse"]] as const)("sends the answer %s once", async (allow, button) => {
    renderWithProviders(<ReceivedAsksPanel />);
    const row = await screen.findByTestId(selectors.trust.asks.row({ id: "ask-1" }));
    listReceivedAsks.mockResolvedValue({ asks: [] });
    await userEvent.click(within(row).getByTestId(selectors.trust.asks[button]({ id: "ask-1" })));
    await waitFor(() => { expect(screen.queryByTestId(selectors.trust.asks.panel)).not.toBeInTheDocument(); });
    expect(answerReceivedAsk).toHaveBeenCalledTimes(1);
    expect(answerReceivedAsk).toHaveBeenCalledWith({ id: "ask-1", allow });
  });

  it("says when an answer was not taken, and keeps the question", async () => {
    answerReceivedAsk.mockRejectedValue(new Error("this was answered already"));
    renderWithProviders(<ReceivedAsksPanel />);
    await userEvent.click(await screen.findByTestId(selectors.trust.asks.allow({ id: "ask-1" })));
    expect(await screen.findByRole("alert")).toBeInTheDocument();
    expect(screen.getByTestId(selectors.trust.asks.row({ id: "ask-1" }))).toBeInTheDocument();
  });
});
