import { requestURL, respondToRequests } from "../fetchFixture";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
import { Account, Downloads, Integrations } from "./Owners";

const draftModel = "Draft small";
const baseModel = "Base model";
const stopped = "Stopped";
const c = en.studioSettings;
const click = (name: string) =>
  fireEvent.click(screen.getByRole("button", { name }));
const offline = (error: string) => Response.json({ error }, { status: 503 });
beforeEach(async () => {
  await setLocale("en");
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

it("checks just the selected integration and exposes its owner when it becomes reachable", async () => {
  let calls = 0;
  const fetcher = respondToRequests((input) => {
    const id = new URL(input, location.href).searchParams.get("id");
    if (id === "web-search" && ++calls === 2)
      return Response.json({
        online: true,
        version: "2.5",
        url: "https://search.example/",
      });
    return Response.json({
      online: false,
      status: id === "web-search" ? stopped : "Unavailable",
    });
  });
  renderWithProviders(<Integrations />);
  await screen.findByText(stopped);
  expect(screen.queryByRole("link", { name: new RegExp(c.manage) })).toBeNull();
  click(c.test + c.webSearch);
  await screen.findByText(c.online + " · 2.5");
  const manage = screen.getByRole("link", { name: new RegExp(c.manage) });
  expect(manage).toHaveAttribute("href", "https://search.example/");
  expect(manage).toHaveAttribute("rel", "noreferrer");
  expect(fetcher).toHaveBeenCalledTimes(7);
  expect(
    fetcher.mock.calls.every(
      ([, init]) => !init?.method || init.method === "GET",
    ),
  ).toBe(true);
});

it("distinguishes unverifiable model inventory from an empty local role and reports downloaded bases", async () => {
  let pass = 0;
  const role = { id: "write", label: "Drafting", description: "First pass" };
  respondToRequests((input) => {
    if (input.includes("/settings/integration"))
      return Response.json({ url: "https://gateway.example/" });
    if (++pass === 1) return offline("Inventory unavailable");
    if (pass === 2)
      return Response.json({ inventoryComplete: false, roles: [role] });
    return Response.json({
      inventoryComplete: true,
      roles: [
        role,
        {
          id: "review",
          label: "Review",
          local: [
            { provider: "local", model: draftModel, status: "installed" },
          ],
        },
      ],
      bases: [{ id: "base-1", model: baseModel }],
      datasets: ["a", "b"],
    });
  });
  renderWithProviders(<Downloads />);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Inventory unavailable",
  );
  click(c.refreshInventory);
  await screen.findByText(c.theGatewayCouldNotVerifyTheFullLocalInventory);
  expect(screen.getByText(c.unknown, { exact: false })).toBeVisible();
  expect(screen.queryByText(c.noLocalModel)).toBeNull();
  expect(screen.getByText(c.noLocalTrainingBasesReported)).toBeVisible();
  click(c.refreshInventory);
  await screen.findByText(baseModel);
  expect(screen.getByText(draftModel + " · installed")).toBeVisible();
  expect(screen.getByText(c.noLocalModel)).toBeVisible();
  expect(screen.getByText("2 " + c.savedDatasetManifests)).toBeVisible();
  expect(
    screen.getByRole("link", { name: c.configureTraining }),
  ).toHaveAttribute("href", "/training");
});

it("refreshes account discovery without requesting a grant until the writer asks for it", async () => {
  let checks = 0;
  let grants = 0;
  const fetcher = respondToRequests((input) => {
    const path = input;
    if (path.includes("integration"))
      return Response.json({ url: "https://onboarding.example/" });
    if (path.endsWith("/accounts")) {
      checks++;
      if (checks === 1) return offline("Cannot read account");
      return Response.json({
        accounts:
          checks === 2
            ? null
            : [{ id: "writer/1", display_name: "Writer", role: "Owner" }],
      });
    }
    if (path.includes("/entitlement?")) {
      grants++;
      if (grants === 1) return offline("Plan inaccessible");
      return Response.json({
        business_account_id: "writer/1",
        expiresAt: new Date(Date.now() + 3600000).toISOString(),
        minutesLimit: 120,
      });
    }
    return Response.json({
      business_account_id: "writer/1",
      tier: "Studio",
      billing_period: "Monthly",
      remaining: { ai_credits: -1 },
      limits: { ai_credits: -1 },
      usage: null,
      reserved: { ai_credits: 17 },
      wallet: { livemode: true, available: 46, on_hold: 8 },
    });
  });
  renderWithProviders(
    <MemoryRouter
      initialEntries={["/settings/credits"]}
      future={{ v7_startTransition: true, v7_relativeSplatPath: true }}
    >
      <Account />
    </MemoryRouter>,
    { withoutRouter: true },
  );
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Cannot read account",
  );
  click(c.refreshAccount);
  await screen.findByText(c.noLinkedBusinessAccounts);
  click(c.refreshAccount);
  expect(await screen.findByText(c.unlimited)).toBeVisible();
  expect(screen.getByText("46 · 8")).toBeVisible();
  expect(grants).toBe(0);
  click(c.verifyGrant);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Plan inaccessible",
  );
  click(c.verifyGrant);
  const notice = await screen.findByRole("status");
  await waitFor(() => expect(notice).toHaveTextContent(c.planLimit + " 120"));
  expect(
    fetcher.mock.calls
      .filter(([path]) => requestURL(path).includes("/entitlement?"))
      .every(([path]) =>
        requestURL(path).endsWith("business_account_id=writer%2F1"),
      ),
  ).toBe(true);
  expect(screen.getByRole("link", { name: c.viewActivity })).toHaveAttribute(
    "href",
    "/settings/compute#activity",
  );
});

it("never displays minutes from an expired grant", async () => {
  const verify = vi.fn();
  respondToRequests((input) => {
    const path = input;
    if (path.endsWith("/accounts"))
      return Response.json({
        accounts: [{ id: "a", display_name: "Writer", role: "Owner" }],
      });
    if (path.includes("entitlement")) {
      verify();
      return Response.json({
        business_account_id: "a",
        expiresAt: "2000-01-01T00:00:00Z",
        minutesLimit: 45,
      });
    }
    return Response.json({
      business_account_id: "a",
      remaining: { ai_credits: 13 },
    });
  });
  renderWithProviders(<Account />);
  await screen.findByText("13");
  click(c.verifyGrant);
  await waitFor(() => expect(verify).toHaveBeenCalledOnce());
  await screen.findByRole("button", { name: c.verifyGrant });
  expect(screen.queryByText(new RegExp(c.planLimit))).toBeNull();
  expect(
    screen.getByText(c.backUpYourLibrary, { exact: false }),
  ).toHaveAttribute("href", "/settings/backup");
});
