import { beforeEach } from "vitest";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../test-utils";
import { VariationPage } from "./VariationPage";
import { DocumentPage } from "./DocumentPage";
import { StylesPage } from "./StylesPage";

const measuredLabel = "Measured prose";
const draftLabel = "Draft with checkable proof";
const savedLabel = "Choice saved to this session.";
const completedLabel = "A completed document.";
const assembledLabel = "Now assembled.";
beforeEach(async () => {
  await setLocale("en");
});
describe("production operator pages", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("generates and rerolls from the variation workspace", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              session: { id: "s" },
              round: { measurement_basis: "semantic" },
              candidates: [
                {
                  id: "c",
                  text: "Measured prose",
                  eligibility: { eligible: true },
                },
              ],
            }),
            { status: 200 },
          ),
        ),
      );
    renderWithProviders(<VariationPage />);
    fireEvent.change(screen.getByLabelText(en.studioTools.subject), {
      target: { value: "a shipped subject" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Generate" }));
    await waitFor(() =>
      expect(screen.getByText(measuredLabel)).toBeInTheDocument(),
    );
    fireEvent.click(screen.getByRole("button", { name: /reroll/i }));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
  });

  it("keeps the draft available and retries a failed save action", async () => {
    let commitAttempts = 0;
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input, init) => {
        const body = JSON.parse((init?.body ?? "{}") as string);
        const url =
          typeof input === "string"
            ? input
            : input instanceof URL
              ? input.href
              : "";
        if (
          url.includes("sessions/action") &&
          body.action === "commit" &&
          ++commitAttempts === 1
        ) {
          return Promise.resolve(
            new Response(JSON.stringify({ message: "temporary outage" }), {
              status: 503,
            }),
          );
        }
        if (url.includes("sessions/action") && body.action === "commit") {
          return Promise.resolve(
            new Response(
              JSON.stringify({ id: "s", status: "committed", pinned: ["c"] }),
              { status: 200 },
            ),
          );
        }
        return Promise.resolve(
          new Response(
            JSON.stringify({
              session: { id: "s", status: "active" },
              round: {},
              candidates: [
                {
                  id: "c",
                  text: "Draft with checkable proof",
                  eligibility: { eligible: true },
                },
              ],
            }),
            { status: 200 },
          ),
        );
      });
    renderWithProviders(<VariationPage />);
    fireEvent.change(screen.getByLabelText(en.studioTools.subject), {
      target: { value: "a role-specific resume draft" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Generate" }));
    await screen.findByText(draftLabel);
    fireEvent.click(screen.getByRole("button", { name: "Save this choice" }));
    await screen.findByRole("alert");
    expect(screen.getByText(draftLabel)).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Save this choice" }),
    ).toBeEnabled();
    fireEvent.click(screen.getByRole("button", { name: "Save this choice" }));
    await waitFor(() =>
      expect(screen.getByText(savedLabel)).toBeInTheDocument(),
    );
    expect(fetchMock).toHaveBeenLastCalledWith(
      expect.stringContaining("sessions/action"),
      expect.objectContaining({
        body: expect.stringContaining('"action":"commit"'),
      }),
    );
    expect(screen.getByText(draftLabel)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Choice saved" })).toBeDisabled();
  });

  it("creates a document and displays its committed output", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            document: {
              id: "d",
              outline: [
                { intent: "Opening", summary: "Hook", target_words: 100 },
              ],
              assembled_text: "A completed document.",
            },
          }),
          { status: 200 },
        ),
      ),
    );
    renderWithProviders(<DocumentPage />);
    fireEvent.change(screen.getByLabelText(en.studioTools.title), {
      target: { value: "A title" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Create document" }));
    await waitFor(() =>
      expect(screen.getByText(completedLabel)).toBeInTheDocument(),
    );
    expect(screen.getByText(/Opening/)).toBeInTheDocument();
  });

  it("can assemble an existing document from the workspace", async () => {
    const responses = [
      { document: { id: "d", outline: [], assembled_text: "" } },
      { document: { id: "d", outline: [], assembled_text: "Now assembled." } },
    ];
    let index = 0;
    vi.spyOn(globalThis, "fetch").mockImplementation(() =>
      Promise.resolve(
        new Response(JSON.stringify(responses[index++] ?? responses[1]), {
          status: 200,
        }),
      ),
    );
    renderWithProviders(<DocumentPage />);
    fireEvent.change(screen.getByLabelText(en.studioTools.title), {
      target: { value: "A title" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Create document" }));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Assemble" })).toBeEnabled(),
    );
    fireEvent.click(screen.getByRole("button", { name: "Assemble" }));
    await waitFor(() =>
      expect(screen.getByText(assembledLabel)).toBeInTheDocument(),
    );
  });

  it("renders transform schemas returned by the live registry", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            transforms: [
              {
                kind: "reading_level",
                parameter_schema: { target_grade: "number" },
              },
            ],
          }),
          { status: 200 },
        ),
      ),
    );
    renderWithProviders(<StylesPage />);
    await waitFor(() =>
      expect(screen.getByText(/reading_level/)).toBeInTheDocument(),
    );
  });

  it("shows operator-facing errors and keeps unavailable actions explained", async () => {
    vi.spyOn(globalThis, "fetch").mockRejectedValue(
      new Error("gateway unavailable"),
    );
    renderWithProviders(<VariationPage />);
    fireEvent.change(screen.getByLabelText(en.studioTools.subject), {
      target: { value: "subject" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Generate" }));
    await waitFor(() =>
      expect(screen.getByRole("alert")).toHaveTextContent(
        "gateway unavailable",
      ),
    );
    cleanup();
    renderWithProviders(<StylesPage />);
    await waitFor(() =>
      expect(screen.getByRole("alert")).toHaveTextContent(
        "gateway unavailable",
      ),
    );
  });

  it("keeps an empty generated set explicit", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({ session: { id: "s" }, round: {}, candidates: [] }),
          { status: 200 },
        ),
      ),
    );
    renderWithProviders(<VariationPage />);
    fireEvent.change(screen.getByLabelText(en.studioTools.subject), {
      target: { value: "subject" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Generate" }));
    await waitFor(() =>
      expect(
        screen.getByText(en.studioTools.noCandidateSetYet),
      ).toBeInTheDocument(),
    );
  });
});
