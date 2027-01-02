import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, it, expect, vi } from "vitest";
import { Agent } from "./Agent";
import { request } from "./shops";

vi.mock("./shops", () => ({ request: vi.fn() }));

afterEach(() => {
  cleanup();
  sessionStorage.clear();
  vi.resetAllMocks();
});

const run = { run_id: "run-9", status: "running", progress: 43, files: 0 };
function show() {
  const handlers = { back: vi.fn(), done: vi.fn(), manual: vi.fn() };
  const view = renderWithProviders(
    <Agent
      {...handlers}
      app="web-console"
      subject="Google Play"
      issues={["Developer account", "Signing key"]}
    />,
  );
  return { ...handlers, unmount: view.unmount };
}

function click(name: string) {
  fireEvent.click(screen.getByRole("button", { name }));
}

it("keeps manual fixes with their setup owner and requires a selection to delegate", () => {
  const handlers = show();
  fireEvent.click(screen.getByLabelText("Delegate Signing key"));
  fireEvent.click(screen.getByLabelText("Delegate Developer account"));
  expect(screen.getByText(/Review access/)).toBeDisabled();
  click("Do it myself");
  const signing = screen.getAllByText("Open setup")[1];
  if (!signing) throw new Error("Missing manual signing option");
  fireEvent.click(signing);
  expect(handlers.manual).toHaveBeenCalledWith("Signing key");
  expect(request).not.toHaveBeenCalled();
});

it("sends only reviewed issues, holds the fee limit at zero and reports the confirmed stop", async () => {
  const handlers = show();
  vi.mocked(request).mockImplementation(async (_path, _body, method) =>
    method === "DELETE" ? { ...run, status: "cancelled" } : run,
  );
  fireEvent.click(screen.getByLabelText("Delegate Developer account"));
  fireEvent.change(screen.getByLabelText(/Instructions/), {
    target: { value: "Keep the existing key" },
  });
  click("Review access →");
  expect(screen.queryByLabelText(/Fee limit/)).toBeNull();
  fireEvent.change(screen.getByLabelText(/Run time/), {
    target: { value: "31" },
  });
  expect(screen.getByText("Approve task")).toBeDisabled();
  fireEvent.change(screen.getByLabelText(/Run time/), {
    target: { value: "7" },
  });
  fireEvent.click(screen.getByLabelText(/Draft changes/));
  expect(request).not.toHaveBeenCalled();
  click("Approve task");
  expect(await screen.findByText("Investigating issues")).toBeVisible();
  expect(request).toHaveBeenNthCalledWith(
    1,
    expect.stringMatching(/^agent\/tasks\/[0-9a-f-]+$/),
    {
      app: "web-console",
      subject: "Google Play",
      issues: ["Signing key"],
      instructions: "Keep the existing key",
      minutes: 7,
      draft: true,
      fee_limit_cents: 0,
    },
    "POST",
  );
  const path = vi.mocked(request).mock.calls[0]?.[0];
  expect(screen.getByRole("progressbar")).toHaveValue(43);
  handlers.unmount();
  show();
  await screen.findByText("Investigating issues");
  expect(request).toHaveBeenLastCalledWith(path);
  click("Stop task");
  await screen.findByText("Task stopped");
  expect(request).toHaveBeenCalledWith(path, {}, "DELETE");
  expect(handlers.done).not.toHaveBeenCalled();
});

it("retries uncertain submissions under the same approval and never reports issues resolved", async () => {
  const handlers = show();
  vi.mocked(request)
    .mockRejectedValueOnce(new Error("Owner unavailable"))
    .mockResolvedValue({ ...run, status: "failed" });
  click("Review access →");
  click("Approve task");
  await screen.findByText("Owner unavailable");
  click("Retry task");
  await waitFor(() =>
    expect(screen.getByText("Investigation failed")).toBeVisible(),
  );
  const [first, retry] = vi.mocked(request).mock.calls;
  expect(retry).toEqual(first);
  expect(first?.[1]).toMatchObject({ draft: false });
  expect(handlers.done).not.toHaveBeenCalled();
});

it("separates the reviewed quote and operator handoff from the agent’s actual grants", async () => {
  const handlers = show();
  const setup = {
    setup_requests: ["mail", "fee"],
    reviewed_fee_cents: 2501,
    fee_limit_cents: 2600,
  };
  vi.mocked(request).mockResolvedValue({
    ...run,
    setup: {
      ...setup,
      status: "accepted",
      granted: [],
      authorized_fee_cents: 0,
    },
  });
  click("Review access →");
  fireEvent.click(screen.getByLabelText(/verification email/));
  fireEvent.click(screen.getByLabelText(/Review an enrollment fee/));
  const submit = screen.getByText("Approve task & ask operator");
  expect(submit).toBeDisabled();
  fireEvent.change(screen.getByLabelText(/Reviewed fee/), {
    target: { value: "25.01" },
  });
  fireEvent.change(screen.getByLabelText(/Fee limit/), {
    target: { value: "25.00" },
  });
  expect(screen.getByRole("alert")).toHaveTextContent(/exceeds your ceiling/);
  expect(submit).toBeDisabled();
  fireEvent.change(screen.getByLabelText(/Fee limit/), {
    target: { value: "26.000" },
  });
  expect(submit).toBeDisabled();
  fireEvent.change(screen.getByLabelText(/Fee limit/), {
    target: { value: "26.00" },
  });
  expect(submit).toBeEnabled();
  expect(
    screen.getByText(/Reviewed fee \$25.01 · ceiling \$26.00/),
  ).toBeVisible();
  expect(request).not.toHaveBeenCalled();
  fireEvent.click(submit);
  await screen.findByText("Operator agreed to handle setup");
  expect(screen.getByText(/Spending authorized · \$0.00/)).toBeVisible();
  expect(vi.mocked(request).mock.calls[0]?.[1]).toMatchObject(setup);
  click("Open manual setup");
  expect(handlers.back).toHaveBeenCalled();
});

it("clears the fee and ceiling when the request is removed", () => {
  show();
  click("Review access →");
  const ask = screen.getByLabelText(/Review an enrollment fee/);
  fireEvent.click(ask);
  fireEvent.change(screen.getByLabelText(/Reviewed fee/), {
    target: { value: "22" },
  });
  fireEvent.change(screen.getByLabelText(/Fee limit/), {
    target: { value: "30" },
  });
  fireEvent.click(ask);
  expect(screen.getByText("Approve task")).toBeEnabled();
  fireEvent.click(ask);
  expect(screen.getByLabelText(/Reviewed fee/)).toHaveValue("");
  expect(screen.getByLabelText(/Fee limit/)).toHaveValue("0.00");
});

it("checks only the website selected for the approved task and distinguishes unavailable health results", async () => {
  vi.mocked(request).mockResolvedValue({
    ...run,
    observation: {
      domain: "shop.example",
      checked_at: "2026-09-10T10:00:00Z",
      homepage: 200,
      ui: 200,
      api: 0,
      ui_ready: true,
      api_ready: false,
    },
  });
  renderWithProviders(
    <Agent
      app="landing-page-business-suite"
      subject="shop.example"
      issues={["Confirm release"]}
      back={vi.fn()}
      done={vi.fn()}
    />,
  );
  click("Review access →");
  const check = screen.getByLabelText("Check shop.example for this task");
  expect(check).not.toBeChecked();
  fireEvent.click(check);
  expect(request).not.toHaveBeenCalled();
  click("Approve task");
  expect(
    await screen.findByText("Public check sent to the agent"),
  ).toBeVisible();
  expect(
    screen.getByText("API · No response · Readiness unconfirmed"),
  ).toBeVisible();
  expect(request).toHaveBeenCalledWith(
    expect.any(String),
    expect.objectContaining({ subject: "shop.example", check_website: true }),
    "POST",
  );
});

it("opens the store and private vault workflow without granting the agent access", async () => {
  const issue = "Google Play · Developer account · Link or enroll a seller";
  const manual = vi.fn();
  vi.mocked(request).mockImplementation(async (path) =>
    path === "office"
      ? { papers: [{ id: "Google Play Console", state: "waiting" }] }
      : {
          account: "Google Play Console",
          dashboard: "Play Console",
          url: "https://play.google.com/console/",
          vault_url: "https://owner.example/vault",
          settings_url: "https://owner.example/settings",
        },
  );
  renderWithProviders(
    <Agent
      app="writer"
      subject="Store setup"
      issues={[issue]}
      back={vi.fn()}
      done={vi.fn()}
      manual={manual}
    />,
  );
  expect(request).not.toHaveBeenCalled();
  click("Set up Google Play sign-in");
  expect(
    await screen.findByRole("link", { name: /Open Play Console/ }),
  ).toHaveAttribute("href", "https://play.google.com/console/");
  fireEvent.click(screen.getByText("Connect a private login"));
  expect(
    screen.getByRole("link", { name: /Secrets Manager settings/ }),
  ).toHaveAttribute("href", "https://owner.example/settings");
  expect(
    screen.getByRole("link", { name: /Manage saved logins/ }),
  ).toHaveAttribute("href", "https://owner.example/vault");
  expect(await screen.findByText("Office record · Pending")).toBeVisible();
  click("Record enrollment");
  expect(manual).toHaveBeenCalledWith(issue);
  expect(
    vi
      .mocked(request)
      .mock.calls.map((args) => args[0])
      .sort(),
  ).toEqual(["agent/provider/play", "office"]);
});
