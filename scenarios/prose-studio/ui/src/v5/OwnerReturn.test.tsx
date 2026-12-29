import { requestURL, requestPayload } from "./fetchFixture";
import { transferableAbortController } from "node:util";
import { beforeEach, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import { ContentIntake } from "./OwnerReturn";
import {
  button,
  chapter,
  launchEditor,
  press,
  unavailable,
} from "./editor/editorFixture";

const labels = en.ownerReturn;
const original = {
  kind: "content-desk",
  sourceId: "copy/one",
  baseId: "original-v5",
  digest: "saved-digest",
};
const open = launchEditor(renderWithProviders);
const changed = () =>
  Response.json({ message: "conflict", code: "stale" }, { status: 409 });

beforeEach(async () => {
  await setLocale("en");
});

function intake(path: string) {
  vi.stubGlobal("AbortController", transferableAbortController().constructor);
  const router = createMemoryRouter(
    [
      { path: "/new", element: <ContentIntake /> },
      { path: "/pieces/:id/write", element: <h1>Private workspace</h1> },
    ],
    { initialEntries: [path], future: { v7_relativeSplatPath: true } },
  );
  renderWithProviders(
    <RouterProvider router={router} future={{ v7_startTransition: true }} />,
    { withoutRouter: true },
  );
  return router;
}

it("opens only the inspected revision and clears the preview when the source ID changes", async () => {
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(
      Response.json({ target: original, text: "Earlier copy" }),
    )
    .mockResolvedValueOnce(changed())
    .mockResolvedValueOnce(
      Response.json({
        target: { ...original, sourceId: "second", baseId: "v6" },
        text: "Checked copy",
      }),
    )
    .mockResolvedValueOnce(Response.json(chapter));
  const router = intake("/new?draftId=copy%2Fone");
  expect(screen.getByLabelText(labels.id)).toHaveValue("copy/one");
  await press(labels.check);
  expect(await screen.findByLabelText(labels.body)).toHaveValue("Earlier copy");
  expect(requestURL(fetcher.mock.calls[0]![0])).toMatch(
    /content-desk\/copy%2Fone$/,
  );
  await press(labels.privateCopy);
  expect(await screen.findByRole("alert")).toHaveTextContent(labels.changed);
  fireEvent.change(screen.getByLabelText(labels.id), {
    target: { value: " " },
  });
  expect(button(labels.check)).toBeDisabled();
  expect(screen.queryByLabelText(labels.body)).toBeNull();
  expect(screen.queryByRole("alert")).toBeNull();
  fireEvent.change(screen.getByLabelText(labels.id), {
    target: { value: " second " },
  });
  await press(labels.check);
  expect(await screen.findByLabelText(labels.body)).toHaveAttribute("readonly");
  await press(labels.privateCopy);
  await screen.findByRole("heading", { name: "Private workspace" });
  expect(router.state.location.pathname).toBe("/pieces/port/write");
  expect(requestPayload(fetcher.mock.calls[3]?.[1]?.body)).toEqual({
    ...original,
    sourceId: "second",
    baseId: "v6",
  });
});

it("keeps the private-copy action unavailable on an unreadable source", async () => {
  vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(unavailable());
  intake("/new");
  fireEvent.click(screen.getByText(labels.open));
  fireEvent.change(screen.getByLabelText(labels.id), {
    target: { value: "missing" },
  });
  await press(labels.check);
  expect(await screen.findByRole("alert")).toHaveTextContent("Connection lost");
  expect(screen.queryByText(labels.privateCopy)).toBeNull();
});

it("binds a return to the generation, consumes consent, and offers the newer original after a conflict", async () => {
  let next = original;
  const { requests } = open("export", ({ path }) => {
    if (path.endsWith("/destination")) return next;
    if (path.endsWith("/return")) {
      next = { ...original, baseId: "newer-revision" };
      return changed();
    }
  });
  const consent = await screen.findByLabelText(labels.draftConsent);
  expect(button(labels.send)).toBeDisabled();
  fireEvent.click(consent);
  expect(button(labels.send)).toBeEnabled();
  fireEvent.click(consent);
  expect(button(labels.send)).toBeDisabled();
  fireEvent.click(consent);
  await press(labels.send);
  await screen.findByText(labels.changed);
  await screen.findByText(/Revision · newer-re/);
  expect(consent).not.toBeChecked();
  expect(button(labels.send)).toBeDisabled();
  expect(screen.getByRole("link", { name: labels.current })).toHaveAttribute(
    "href",
    "/new?mode=import&draftId=copy%2Fone",
  );
  const writes = requests("/pieces/port/return");
  expect(writes).toHaveLength(1);
  expect(writes[0]?.tag).toBe('"4"');
  expect(writes[0]?.body).toEqual({ target: original, consent: true });
});

it("retries destination discovery, confirms a document section and refreshes its bound revision", async () => {
  let target = { ...original, kind: "section", documentId: "walking-guide" };
  let ready = false;
  const { requests } = open("export", ({ path }) => {
    if (path.endsWith("/destination")) return ready ? target : unavailable();
    if (path.endsWith("/return"))
      return (target = { ...target, baseId: "revision-6" });
  });
  await screen.findByText(labels.unavailable);
  ready = true;
  await press(labels.retry);
  const consent = await screen.findByLabelText(labels.docConsent);
  expect(screen.queryByRole("link", { name: labels.current })).toBeNull();
  fireEvent.click(screen.getByText(/Revision · original/));
  expect(screen.getByText(/walking-guide/)).toBeVisible();
  fireEvent.click(consent);
  await press(labels.send);
  await screen.findByText(labels.returned.replace("{{id}}", "revision-6"));
  await waitFor(() => expect(consent).toBeEnabled());
  expect(requests("/pieces/port/return")).toHaveLength(1);
  expect(button(labels.send)).toBeDisabled();
});
