import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import * as documentationApi from "../../shared/services/documentationApi";
import { DeepSearchPanelContainer } from "./DeepSearchPanelContainer";

vi.mock("../../shared/services/documentationApi", () => ({
  startDeepSearch: vi.fn(),
  fetchDeepSearchJob: vi.fn(),
}));
vi.mock("../../shared/lib/activityStore", () => ({ recordActivity: vi.fn() }));

describe("DeepSearchPanelContainer", () => {
  beforeEach(() => vi.resetAllMocks());

  it("applies a prefilled query and starts a search once when autoRun is enabled", async () => {
    vi.mocked(documentationApi.startDeepSearch).mockResolvedValue({ job_id: "prefill-job", status: "pending" });
    const user = userEvent.setup();
    renderWithProviders(<DeepSearchPanelContainer prefillQuery="  deployment rollback  " autoRun />);

    expect(await screen.findByTestId(selectors.deepSearch.input)).toHaveValue("  deployment rollback  ");
    await waitFor(() => expect(documentationApi.startDeepSearch).toHaveBeenCalledTimes(1));
    expect(documentationApi.startDeepSearch).toHaveBeenCalledWith(expect.objectContaining({
      query: "deployment rollback",
      scope: "global",
    }));

    await user.clear(screen.getByTestId(selectors.deepSearch.input));
    await user.type(screen.getByTestId(selectors.deepSearch.input), "another question");
    expect(documentationApi.startDeepSearch).toHaveBeenCalledTimes(1);
  });

  it("shows only the filter field for the selected scope and submits it", async () => {
    vi.mocked(documentationApi.startDeepSearch).mockResolvedValue({ job_id: "scope-job", status: "pending" });
    const user = userEvent.setup();
    renderWithProviders(<DeepSearchPanelContainer />);

    await user.selectOptions(screen.getByLabelText("Scope"), "scenario");
    const scenarioInput = screen.getByLabelText("Scenario name");
    await user.type(scenarioInput, "knowledge-observatory");
    expect(screen.queryByLabelText("Base path")).not.toBeInTheDocument();

    await user.type(screen.getByTestId(selectors.deepSearch.input), "find docs");
    await user.click(screen.getByTestId(selectors.deepSearch.submit));

    await waitFor(() => expect(documentationApi.startDeepSearch).toHaveBeenCalledWith(expect.objectContaining({
      query: "find docs",
      scope: "scenario",
      scenario: "knowledge-observatory",
    })));
    expect(screen.getByTestId(selectors.deepSearch.status)).toHaveTextContent("pending");
  });

  it("displays a scope validation error from the controller", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DeepSearchPanelContainer />);
    await user.selectOptions(screen.getByLabelText("Scope"), "path");
    await user.type(screen.getByTestId(selectors.deepSearch.input), "find docs");
    await user.click(screen.getByTestId(selectors.deepSearch.submit));

    expect(await screen.findByTestId(selectors.deepSearch.error)).toHaveTextContent(
      "Base path is required for path scope."
    );
    expect(documentationApi.startDeepSearch).not.toHaveBeenCalled();
  });
});
