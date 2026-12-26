import { renderWithProviders } from "../test-utils";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { i18n } from "../i18n";
import { Agreements } from "./Agreements";

vi.mock("../app/workspace", () => ({ useWorkspace: () => ({ guest: false }) }));
afterEach(() => vi.unstubAllGlobals());

const person = { id: "one", label: "Person A", library_id: "lib", created_at: "", kind: "person" as const };
it("requests separate agreement for each use", async () => {
  await i18n.changeLanguage("en");
  const user = userEvent.setup();
  const scopes = new Set<string>();
  const request = vi.fn((url: string, init: RequestInit) => {
    if (init.method === "GET") {
      expect(url.endsWith("/safety/agreements?asset_id=p")).toBe(true);
      return Promise.resolve(
        Response.json({
          agreements: Array.from(scopes, (scope) => ({
            scope,
            subject_id: person.id,
            recorded_at: "2026-01-01T00:00:00Z",
          })),
        }),
      );
    }
    if (typeof init.body !== "string") throw new Error("Missing agreement");
    const body = JSON.parse(init.body) as { subject_id: string; asset_id: string; adult: boolean; scope: string };
    expect(body.subject_id).toBe(person.id);
    expect(body.asset_id).toBe("p");
    if (init.method === "POST") {
      expect(body.adult).toBe(body.scope === "sexual");
      scopes.add(body.scope);
    } else scopes.delete(body.scope);
    return Promise.resolve(new Response(null, { status: 204 }));
  });
  vi.stubGlobal("fetch", request);
  renderWithProviders(
    <>
      <Agreements asset="p" person={person} />
      <Agreements asset="p" person={{ ...person, kind: "pet", label: "Pet" }} />
    </>,
  );
  expect(request).not.toHaveBeenCalled();
  expect(screen.queryByText(/Pet/)).toBeNull();
  await user.click(screen.getByText(/Permission for Person A/));
  await user.click(await screen.findByRole("button", { name: /Record permission to use/ }));
  await screen.findByRole("button", { name: /Withdraw permission.*likeness/ });
  expect([...scopes]).toEqual(["likeness"]);
  await user.click(screen.getByText(/Separate permission for intimate images/));
  const note = screen.getByRole("button", { name: "Record separate permission" });
  expect(note).toBeDisabled();
  await user.click(screen.getByLabelText(/explicitly agreed/));
  await user.click(note);
  await screen.findByRole("button", { name: /Withdraw permission.*Intimate/ });
  await user.click(screen.getByRole("button", { name: /Withdraw permission.*likeness/ }));
  await waitFor(() => expect([...scopes]).toEqual(["sexual"]));
});
