import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { CloudActivity } from "./CloudActivity";

const id = "release-op-order";
const profileId = "web-console/staging";
const operation = "/api/v1/release-operations/" + id;
const check = operation + "/check-staging-order";
const time = "2026-12-26T12:00:00Z";
const other = {
  deployment_id: "unrelated",
  target_id: "machine:other",
  scenario_id: "web-console",
  status: "running",
  environment: "staging",
};

function show(stage: string, unrelated = true, savedInstance?: string) {
  const calls: string[] = [];
  let result = "";
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    const { pathname: path, search } = new URL(url, location.href);
    if (path.includes("/embedded/"))
      return Response.json({ scenario: "compute-manager", url: "https://example.invalid/" });
    if (init.method === "POST") {
      calls.push(path + search);
      if (search === "?intent=cancel-reservation")
        return Response.json(
          { error: "Compute Manager couldn’t confirm the original server." },
          { status: 409 },
        );
      if (!result) return Response.json({ error: "Check the order again." }, { status: 409 });
      if (result === "reservation-confirmed") throw new Error("Lost reply after commit");
    }
    return Response.json({
      operation_id: id,
      profile_id: profileId,
      release_id: "order",
      created_at: time,
      updated_at: time,
      status: ["acquire-blocked", "acquire-refused", "acquire-unsent"].includes(stage) ? "failed" : "ambiguous",
      active_stage: stage,
      cloud_acquire_compute: true,
      ...((stage === "reservation-confirmed" || savedInstance) && {
        cloud_compute_manager_instance_id: "cm-original",
        cloud_acquire_receipt: { instance_id: savedInstance || "cm-original", persisted_at: time },
      }),
    });
  });
  renderWithProviders(
    <CloudActivity
      id={id}
      profileId={profileId}
      scenario="web-console"
      environment="staging"
      ready
      checking={false}
      selected={unrelated ? other : undefined}
      inventory={unrelated ? [other] : []}
      select={vi.fn()}
      replacement={<button>New order</button>}
    />,
  );
  return {
    calls,
    settle: (outcome: string) => { result = stage = outcome; },
  };
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it.each(["acquire-reconcile", "acquire-blocked"])(
  "requires a fresh check of the saved server after %s before a separate retirement decision",
  async (stage) => {
    const order = show(stage, true, "cm-original");
    const checkButton = await screen.findByRole("button", { name: "Check server order" });
    expect(screen.getByText(/Checking won’t order a server/)).toBeVisible();
    fireEvent.click(screen.getByText("Server and lease"));
    expect(screen.queryByText(/Hold to cancel|Hold to resume/)).toBeNull();
    fireEvent.click(checkButton);
    expect(await screen.findByRole("alert")).toHaveTextContent("Check the order again");
    expect(screen.queryByText(/Hold to cancel|Hold to resume/)).toBeNull();
    await waitFor(() => expect(checkButton).toBeEnabled());
    order.settle("reservation-confirmed");
    fireEvent.click(checkButton);
    const cancel = await screen.findByRole("button", { name: "Hold to cancel and retire" });
    await waitFor(() => expect(cancel).toBeEnabled());
    expect(order.calls).toEqual([check, check]);
    fireEvent.keyDown(cancel, { key: "Enter" });
    const message = await screen.findByRole("alert", {}, { timeout: 3500 });
    expect(message).toHaveTextContent("couldn’t confirm the original server");
    expect(screen.getByText("Server reserved")).toBeVisible();
    expect(screen.queryByText(/Server retired|Prepare another staging order/)).toBeNull();
    expect(order.calls).toEqual([check, check, operation + "/request-cloud-teardown?intent=cancel-reservation"]);
  },
);

it("protects the operation if the saved server differs from the order receipt", async () => {
  const order = show("acquire-reconcile", false, "cm-elsewhere");
  expect(await screen.findByRole("alert")).toHaveTextContent("server and order receipt don’t match");
  fireEvent.click(screen.getByText("Server and lease"));
  expect(screen.queryByText(/Check server order|Hold to resume|Hold to cancel|Hold to request retirement/)).toBeNull();
  expect(order.calls).toEqual([]);
});

it.each(["acquire-reconcile", "acquire-blocked"])(
  "checks %s even after inventory changes and retains the original server after a lost reply",
  async (stage) => {
    const order = show(stage);
    const button = await screen.findByRole("button", { name: "Check server order" });
    expect(screen.queryByText(/Hold to resume|Prepare a different build/)).toBeNull();
    expect(order.calls).toEqual([]);
    fireEvent.click(button);
    expect(await screen.findByRole("alert")).toHaveTextContent("Check the order again");
    expect(screen.queryByText(/Refresh before sending/)).toBeNull();
    expect(order.calls).toEqual([check]);
    await waitFor(() => expect(button).toBeEnabled());
    order.settle("reservation-confirmed");
    fireEvent.click(button);
    expect(await screen.findByText("Server reserved")).toBeVisible();
    expect(screen.queryByText(/Lost reply|Outcome unconfirmed/)).toBeNull();
    expect(screen.getByText("Hold to resume this operation")).toBeEnabled();
    fireEvent.click(screen.getByText("Server and lease"));
    expect(screen.getByText("Hold to cancel and retire")).toBeEnabled();
    expect(screen.getAllByText("cm-original").length).toBeGreaterThan(0);
    expect(order.calls).toEqual([check, check]);
  },
);

it.each([false, true])("settles a refusal and only offers a new purchase with vacant inventory (unrelated %s)", async (unrelated) => {
  const order = show("acquire-reconcile", unrelated);
  const button = await screen.findByRole("button", { name: "Check server order" });
  order.settle("acquire-refused");
  fireEvent.click(button);
  expect(await screen.findByText(/declined the order/)).toBeVisible();
  await waitFor(() => expect(screen.getByText("Refresh status")).toBeEnabled());
  expect(!!screen.queryByText(/Prepare another staging order/)).toBe(!unrelated);
  expect(order.calls).toEqual([check]);
});
