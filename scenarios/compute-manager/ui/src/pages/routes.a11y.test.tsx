import { cleanup, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { InstanceState } from "@vrooli/proto-types/compute-manager/v1/instance/instance_pb";

import { fetchOpenFindings, fetchInstances } from "../api/compute";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { expectNoA11yViolations, renderWithProviders } from "../test-utils";
import { TestAppRouter } from "../app/routes";

vi.mock("../api/compute", () => ({
  fetchOpenFindings: vi.fn().mockResolvedValue({ findings: [] }),
  fetchInstance: vi.fn().mockResolvedValue({ instance: { id: "instance-1", state: InstanceState.RUNNING, provider: "fake", address: "198.51.100.1" } }),
  fetchInstances: vi.fn().mockResolvedValue({ instances: [] }),
}));

describe("compute routes accessibility", () => {
  afterEach(() => cleanup());

  it("keeps account inventory visible when operator findings are denied", async () => {
    const region = "fsn1";
    vi.mocked(fetchOpenFindings).mockRejectedValueOnce(new Error("permission denied"));
    vi.mocked(fetchInstances).mockResolvedValueOnce({ instances: [
      { id: "i-1", region, size: "cx22", state: InstanceState.RUNNING, remainingSeconds: 60n },
    ] } as Awaited<ReturnType<typeof fetchInstances>>);
    renderWithProviders(<TestAppRouter initialEntries={["/"]} />, { withoutRouter: true });
    expect(await screen.findByText(region)).toBeInTheDocument();
    expect(await screen.findByText(strings.pages.findings.error)).toBeInTheDocument();
    expect(screen.queryByText(strings.pages.dashboard.noFindings)).not.toBeInTheDocument();
  });

  it("renders findings without axe violations", async () => { // [REQ:COMPUTEM-P1-005]
    const { container } = renderWithProviders(<TestAppRouter initialEntries={["/findings"]} />, { withoutRouter: true });
    await waitFor(() => {
      expect(screen.getByTestId(selectors.pages.findings)).toBeInTheDocument();
      expect(screen.getByText(strings.pages.findings.empty)).toBeInTheDocument();
    });
    await expectNoA11yViolations(container);
  });

  it("renders an instance detail without axe violations", async () => { // [REQ:COMPUTEM-P1-005]
    const { container } = renderWithProviders(<TestAppRouter initialEntries={["/instances/instance-1"]} />, { withoutRouter: true });
    expect(await screen.findByText(/198\.51\.100\.1/)).toBeInTheDocument();
    await expectNoA11yViolations(container);
  });
});
