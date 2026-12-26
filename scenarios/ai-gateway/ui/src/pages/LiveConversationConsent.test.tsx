import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { Checkbox } from "@vrooli/react-component-library/Checkbox/1";
import { issueLiveConsent, listLiveConsent, revokeLiveConsent } from "../api/liveConsent";
import { strings } from "../consts/strings";
import { expectNoA11yViolations, renderWithProviders } from "../test-utils";
import { LiveConversationConsent } from "./LiveConversationConsent";

vi.mock("../api/liveConsent", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../api/liveConsent")>();
  return { ...actual, issueLiveConsent: vi.fn(), listLiveConsent: vi.fn(), revokeLiveConsent: vi.fn() };
});

it("requires new approval after expiry edits and clears the one-time receipt on page hide", async () => {
  const copy = strings.pages.settings.liveConsent;
  const user = userEvent.setup();
  const grant = { id: "isolated-grant", expiresAt: "2099-01-01T00:00:00Z", revoked: false };
  vi.mocked(listLiveConsent).mockResolvedValue([]);
  vi.mocked(issueLiveConsent).mockResolvedValue({ grant, receipt: "isolated-receipt" });
  vi.mocked(revokeLiveConsent).mockResolvedValue(undefined);

  const { container } = renderWithProviders(<LiveConversationConsent />);
  const approve = await screen.findByRole("checkbox", { name: copy.approval });
  const submit = screen.getByRole("button", { name: copy.issue });
  expect(submit).toBeDisabled();

  await user.click(approve);
  await user.selectOptions(screen.getByRole("combobox", { name: copy.duration }), "7");
  expect(approve).not.toBeChecked();
  expect(submit).toBeDisabled();
  expect(issueLiveConsent).not.toHaveBeenCalled();
  await user.click(approve);
  await user.click(submit);
  expect(issueLiveConsent).toHaveBeenCalledTimes(1);
  expect(issueLiveConsent).toHaveBeenCalledWith(7);

  const receipt = await screen.findByLabelText(copy.receipt);
  expect(receipt).toHaveAttribute("type", "password");
  expect(receipt).toHaveValue("isolated-receipt");
  await user.click(screen.getByRole("button", { name: copy.show }));
  expect(receipt).toHaveAttribute("type", "text");
  expect(receipt).toHaveValue("isolated-receipt");
  await expectNoA11yViolations(container);
  fireEvent(window, new Event("pagehide"));
  expect(screen.queryByLabelText(copy.receipt)).toBeNull();

  await user.click(screen.getByRole("button", { name: copy.revokeGrant }));
  expect(revokeLiveConsent).toHaveBeenCalledTimes(1);
  expect(revokeLiveConsent).toHaveBeenCalledWith(grant.id);
  await waitFor(() => expect(screen.queryByRole("button", { name: copy.revokeGrant })).toBeNull());
});

it("keeps native checkbox names, checked state, labels, and successful values", async () => {
  const user = userEvent.setup();
  const { container } = render(
    <form aria-label="Checkbox values">
      <Checkbox name="implicit" label="Implicit value" />
      <Checkbox name="explicit" value="confirmed" label="Explicit value" defaultChecked />
    </form>,
  );

  const implicit = screen.getByRole("checkbox", { name: "Implicit value" });
  const explicit = screen.getByRole("checkbox", { name: "Explicit value" });
  expect(explicit).toBeChecked();
  await user.click(implicit);
  expect(implicit).toBeChecked();

  const formData = new FormData(container.querySelector("form")!);
  expect(formData.get("implicit")).toBe("on");
  expect(formData.get("explicit")).toBe("confirmed");
  await expectNoA11yViolations(container);
});
