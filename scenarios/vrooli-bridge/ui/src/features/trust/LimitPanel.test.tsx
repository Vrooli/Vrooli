import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { selectors } from "../../consts/selectors";
import { i18n } from "../../i18n";
import { renderWithProviders } from "../../test-utils";

const { listReceivedAsks, setLimit } = vi.hoisted(() => ({ listReceivedAsks: vi.fn(), setLimit: vi.fn() }));
vi.mock("../../api/access", async (load) => ({ ...(await load<typeof import("../../api/access")>()), accessClient: { listReceivedAsks, setLimit } }));

import { LimitPanel } from "./LimitPanel";

const full = { asks: [], joined: true, allowedLevel: "full-control", limitSetBy: "", limitUnreadable: false };

describe("LimitPanel", () => {
  beforeEach(async () => {
    await i18n.changeLanguage("en");
    listReceivedAsks.mockReset().mockResolvedValue(full);
    setLimit.mockReset().mockResolvedValue({});
  });

  it("is not there on a computer that joined no other", async () => {
    listReceivedAsks.mockResolvedValue({ ...full, joined: false });
    renderWithProviders(<LimitPanel />);
    await waitFor(() => { expect(listReceivedAsks).toHaveBeenCalled(); });
    expect(screen.queryByTestId(selectors.trust.limit.panel)).not.toBeInTheDocument();
  });

  it("limits the first computer, says who did, and what still arrives", async () => {
    renderWithProviders(<LimitPanel />);
    const level = await screen.findByTestId(selectors.trust.limit.level);
    expect(level).toHaveValue("full-control");
    expect(screen.getByTestId(selectors.trust.limit.panel)).toHaveTextContent("What was already handed over still arrives");
    listReceivedAsks.mockResolvedValue({ ...full, allowedLevel: "look-only", limitSetBy: "Demo" });
    await userEvent.selectOptions(level, "look-only");
    expect(setLimit).toHaveBeenCalledWith({ level: "look-only" });
    await waitFor(() => { expect(screen.getByTestId(selectors.trust.limit.panel)).toHaveTextContent("Limited by Demo"); });
    expect(level).toHaveValue("look-only");
  });

  it("says when the limit cannot be read or changed", async () => {
    listReceivedAsks.mockResolvedValue({ ...full, allowedLevel: "look-only", limitUnreadable: true });
    renderWithProviders(<LimitPanel />);
    expect(await screen.findByRole("alert")).toHaveTextContent("cannot be read");
    setLimit.mockRejectedValue(new Error("no"));
    await userEvent.selectOptions(screen.getByTestId(selectors.trust.limit.level), "full-control");
    await waitFor(() => { expect(screen.getAllByRole("alert")).toHaveLength(2); });
    expect(screen.getByTestId(selectors.trust.limit.level)).toHaveValue("look-only");
  });
});
