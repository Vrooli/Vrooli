import { cleanup, screen } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { afterEach, expect, it, vi } from "vitest";
import { ProjectKeyInventory } from "./ProjectKeyInventory";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

// Open testing mode: the inventory surfaces the host credential list AND each
// configured row's value, so the operator sees everything with no ceremony.
it("lists the host project keys with values in open mode", async () => {
  const credentials = [
    {
      identity: "vrooli/production-vps",
      field: "root-password",
      label: "Production VPS root password",
      required: false,
      configured: true,
      provider: "encrypted-file (host-bound/tpm2)",
      state: "configured",
      value: "synthetic-open-value",
    },
    {
      identity: "vrooli/compute-manager",
      field: "digitalocean-api-token",
      label: "DigitalOcean token",
      required: false,
      configured: false,
      provider: "encrypted-file (host-bound/tpm2)",
      state: "missing",
    },
  ];
  const fetch = vi.fn().mockResolvedValue(Response.json({ items: [], credentials }));
  vi.stubGlobal("fetch", fetch);
  renderWithProviders(<ProjectKeyInventory />);
  expect(await screen.findByText("Your project credentials (1) · 1 not set")).toBeInTheDocument();
  expect(screen.getByText("Production VPS root password")).toBeInTheDocument();
  expect(screen.getAllByText("encrypted-file (host-bound/tpm2)")).toHaveLength(2);
  expect(screen.getByText("Configured")).toBeInTheDocument();
  expect(screen.getByText("Not set")).toBeInTheDocument();
  expect(String(fetch.mock.calls[0]?.[0])).toContain("/shared/items");
  // The configured row's value is visible; the missing row shows a placeholder.
  expect(screen.getByText("synthetic-open-value")).toBeInTheDocument();
  expect(screen.getByText("— not set —")).toBeInTheDocument();
});

// The list leads with the credentials that HAVE values, and a declared status
// flag is shown to the operator. It is informational: the panel never rotates,
// purges or deletes anything.
it("lists the credentials with values first and shows the informational status flag", async () => {
  const credentials = [
    {
      identity: "vrooli/unset",
      field: "api-key",
      label: "Unset key",
      required: false,
      configured: false,
      state: "missing",
    },
    {
      identity: "vrooli/old",
      field: "admin-password",
      label: "Old admin password",
      required: false,
      configured: true,
      state: "configured",
      value: "synthetic-open-value",
      attention: "rotation-advised",
    },
  ];
  const fetch = vi.fn().mockResolvedValue(Response.json({ items: [], credentials }));
  vi.stubGlobal("fetch", fetch);
  renderWithProviders(<ProjectKeyInventory />);
  expect(
    await screen.findByText("Your project credentials (1) · 1 not set · 1 need attention"),
  ).toBeInTheDocument();
  const chip = screen.getByTestId("project-key-attention");
  expect(chip).toHaveTextContent("Needs attention · rotation advised");
  expect(chip).toHaveAttribute("data-attention", "rotation-advised");
  // The row with a value comes first.
  const rows = screen.getAllByRole("listitem");
  expect(rows[0]).toHaveTextContent("Old admin password");
  expect(rows[1]).toHaveTextContent("Unset key");
});

// The discovery fetch must keep the browser's own credentials (same-origin
// cookies) so the Cloudflare Access session in front of the tunnel is presented
// on the API path as well as the document. `credentials: "omit"` dropped it and
// the tunnel showed zero.
it("keeps same-origin credentials on the discovery fetch", async () => {
  const fetch = vi.fn().mockResolvedValue(Response.json({ items: [], credentials: [] }));
  vi.stubGlobal("fetch", fetch);
  renderWithProviders(<ProjectKeyInventory />);
  await screen.findByText("This project declares no credentials.");
  const init = fetch.mock.calls[0]?.[1] as RequestInit | undefined;
  expect(init?.credentials).not.toBe("omit");
});
