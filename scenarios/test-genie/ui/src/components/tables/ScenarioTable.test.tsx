import { describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expectNoA11yViolations } from "@vrooli/api-base/testing";
import { ScenarioTable } from "./ScenarioTable";
import type { ScenarioDirectoryEntry } from "../../hooks/useScenarios";
import { renderWithProviders } from "../../test-utils";

const scenarios: ScenarioDirectoryEntry[] = [
  { scenarioName: "alpha", scenarioDescription: "First scenario", scenarioStatus: "ready", totalExecutions: 2, lastActivity: 2 },
  { scenarioName: "beta", scenarioDescription: "Second scenario", scenarioStatus: "failed", totalExecutions: 1, lastActivity: 1 }
];

describe("ScenarioTable", () => {
  it("opens a scenario and dispatches its row action", async () => {
    const user = userEvent.setup();
    const onScenarioClick = vi.fn();
    const onRunClick = vi.fn();
    renderWithProviders(<ScenarioTable scenarios={scenarios} onScenarioClick={onScenarioClick} onRunClick={onRunClick} />);

    await user.click(screen.getByRole("button", { name: "alpha" }));
    expect(onScenarioClick).toHaveBeenCalledWith("alpha");
    await user.click(screen.getByRole("button", { name: "Run beta" }));
    expect(onRunClick).toHaveBeenCalledWith(scenarios[1]);
  });

  it("filters by scenario name and is accessible", async () => {
    const user = userEvent.setup();
    const { container } = renderWithProviders(<ScenarioTable scenarios={scenarios} onScenarioClick={vi.fn()} onRunClick={vi.fn()} />);
    await expectNoA11yViolations(container);
    await user.type(screen.getByRole("searchbox", { name: "Search scenarios" }), "beta");
    expect(screen.getByText("beta")).toBeInTheDocument();
    expect(screen.queryByText("alpha")).not.toBeInTheDocument();
  });
});
