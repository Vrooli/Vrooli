import { expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../test-utils";
import { fetchPolicies, updatePolicy } from "../lib/api";
import { PoliciesPage } from "./PoliciesPage";

vi.mock("../lib/api", () => ({
  fetchPolicies: vi.fn(), updatePolicy: vi.fn(), createPolicy: vi.fn(), deletePolicy: vi.fn(),
}));

it("names a rule and waits for the confirmed policy before re-enabling its switch", async () => {
  const rule = { id: 7, rule_type: "access", source_scenario: "web-console", target_scenario: "agent-manager", enabled: false };
  vi.mocked(fetchPolicies).mockResolvedValueOnce([rule] as never)
    .mockResolvedValue([{ ...rule, enabled: true }] as never);
  let complete!: () => void;
  vi.mocked(updatePolicy).mockImplementationOnce(() => new Promise(resolve => {
    complete = () => resolve({ ...rule, enabled: true } as never);
  }));
  const user = userEvent.setup();
  renderWithProviders(<PoliciesPage />);
  const toggle = await screen.findByRole("switch", { name: /access from web-console to agent-manager, rule 7/ });
  expect(toggle).not.toBeChecked();
  await user.click(toggle);
  expect(updatePolicy).toHaveBeenCalledWith(7, { enabled: true });
  expect(toggle).toBeDisabled();
  complete();
  await waitFor(() => expect(toggle).toBeChecked());
  expect(toggle).toBeEnabled();
});
