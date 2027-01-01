import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup as rtlCleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { setLocale, i18n } from "../i18n";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { VariationPage, VariationBoard } from "./VariationPage";
import { StylesPage } from "./StylesPage";
import { DocumentPage } from "./DocumentPage";

const translate = i18n.t as unknown as (
  key: string,
  vars?: Record<string, unknown>,
) => string;
const copy = (key: string, vars?: Record<string, unknown>): string =>
  translate(key, vars);
const mounted: Array<{ unmount: () => void }> = [];
const render = (...args: Parameters<typeof renderWithProviders>) => {
  const view = renderWithProviders(...args);
  mounted.push(view);
  return view;
};
const cleanup = () => {
  for (const view of mounted.splice(0)) view.unmount();
  rtlCleanup();
};

beforeEach(async () => {
  await setLocale("en");
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("operator surfaces contract", () => {
  it("keeps candidates score-free in order and states set diversity with its basis [REQ:PS-P0-029]", async () => {
    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            session: { id: "session-1", status: "active" },
            round: {
              measurement_basis: "lexical mean",
              lexical_set_measurements: {
                candidate_count: 2,
                pair_count: 1,
                diversity: 0.812,
                diversity_available: true,
                basis: "lexical mean of word-frequency cosine similarity and word-set Jaccard similarity",
              },
            },
            candidates: [
              { id: "first", text: "First candidate text.", eligibility: { eligible: true } },
              { id: "second", text: "Second candidate text.", eligibility: { eligible: true } },
            ],
          }),
          { status: 200 },
        ),
      ),
    );
    render(<VariationPage />);
    expect(
      screen.getByRole("button", { name: copy(strings.studioTools.generate) }),
    ).toBeDisabled();
    expect(
      screen.getByText(copy(strings.studioTools.enterSubjectBeforeGenerating)),
    ).toBeVisible();
    fireEvent.change(
      screen.getByLabelText(copy(strings.studioTools.subject)),
      { target: { value: "A measured subject" } },
    );
    expect(
      screen.getByRole("button", { name: copy(strings.studioTools.generate) }),
    ).toBeEnabled();
    expect(
      screen.queryByText(
        copy(strings.studioTools.enterSubjectBeforeGenerating),
      ),
    ).not.toBeInTheDocument();
    fireEvent.click(
      screen.getByRole("button", { name: copy(strings.studioTools.generate) }),
    );

    const cards = await screen.findAllByLabelText(/Candidate \d/);
    expect(cards[0]).toHaveTextContent("First candidate text.");
    expect(cards[1]).toHaveTextContent("Second candidate text.");
    for (const card of cards) {
      expect(card).not.toHaveTextContent("0.81");
      expect(card).not.toHaveTextContent(/quality score/i);
    }
    expect(
      screen.getByLabelText(
        copy(strings.studioTools.setDiversityScore, { score: 0.812 }),
      ),
    ).toHaveTextContent("0.81");
    expect(
      screen.getByText(copy(strings.studioTools.lexicalComparison)),
    ).toBeVisible();
    expect(
      screen.getByText(
        copy(strings.studioTools.pairsCompared, { pairs: 1 }),
      ),
    ).toBeVisible();

    fireEvent.click(
      screen.getByRole("button", {
        name: copy(strings.studioTools.noneOfTheseReroll),
      }),
    );
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(4));
    const urlOf = (input: RequestInfo | URL | undefined) =>
      typeof input === "string"
        ? input
        : input instanceof URL
          ? input.href
          : (input?.url ?? "");
    const calls = fetchMock.mock.calls;
    const parseBody = (call: (typeof calls)[number] | undefined) => {
      const body = call?.[1]?.body;
      if (typeof body !== "string") {
        throw new Error(`Expected string request body, got ${typeof body}`);
      }
      return JSON.parse(body);
    };
    const rejects = calls.slice(1, 3).map((call) => {
      expect(urlOf(call[0])).toContain("/sessions/action");
      return parseBody(call);
    });
    expect(rejects).toEqual([
      { action: "reject", session_id: "session-1", candidate_id: "first" },
      { action: "reject", session_id: "session-1", candidate_id: "second" },
    ]);
    expect(urlOf(calls[3]?.[0])).toContain("/sessions/reroll");
    expect(parseBody(calls[3])).toEqual({
      session_id: "session-1",
      include_candidates: true,
    });
  });

  it("states the reason inline on disabled controls and renders error and empty states [REQ:PS-P0-029]", async () => {
    const single = render(
      <VariationBoard candidates={["One draft"]} />,
    );
    expect(
      screen.getByRole("button", {
        name: copy(strings.studioTools.noneOfTheseReroll),
      }),
    ).toBeEnabled();
    single.unmount();

    const empty = render(<VariationBoard />);
    const emptyReroll = screen.getByRole("button", {
      name: copy(strings.studioTools.noneOfTheseReroll),
    });
    expect(emptyReroll).toBeDisabled();
    expect(emptyReroll).toHaveAttribute(
      "title",
      copy(strings.studioTools.generateRoundBeforeRerolling),
    );
    expect(
      screen.getByText(
        copy(strings.studioTools.disabledUntilACandidateSetExists),
      ),
    ).toBeVisible();
    empty.unmount();

    const committed = render(
      <VariationBoard
        candidates={[{ id: "c1", text: "Committed draft" }]}
        session={{ id: "s1", status: "committed" }}
      />,
    );
    expect(
      screen.getByRole("button", { name: "Choice saved" }),
    ).toBeDisabled();
    expect(
      screen.getByText(copy(strings.studioTools.choiceSavedToThisSession)),
    ).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Choice saved" }),
    ).toHaveAttribute(
      "title",
      copy(strings.studioTools.choiceSavedToThisSession),
    );
    committed.unmount();

    const rejected = render(
      <VariationBoard
        candidates={[{ id: "c1", text: "Rejected draft" }]}
        session={{ id: "s1", status: "active", rejected: ["c1"] }}
      />,
    );
    const rejectedButton = screen.getByRole("button", { name: "Rejected" });
    expect(rejectedButton).toBeDisabled();
    expect(rejectedButton).toHaveAttribute(
      "title",
      copy(strings.studioTools.rejectedForThisSession),
    );
    expect(
      screen.getAllByText(copy(strings.studioTools.rejectedForThisSession)),
    ).not.toHaveLength(0);
    rejected.unmount();

    const pinned = render(
      <VariationBoard
        candidates={[{ id: "c1", text: "Pinned draft" }]}
        session={{ id: "s1", status: "active", pinned: ["c1"] }}
      />,
    );
    expect(screen.getByRole("button", { name: "Unkeep" })).toBeEnabled();
    expect(
      screen.getByText(copy(strings.studioTools.keptForRerolls)),
    ).toBeVisible();
    pinned.unmount();

    const busy = render(
      <VariationBoard
        candidates={[{ id: "c1", text: "Busy draft" }]}
        session={{ id: "s1", status: "active" }}
        loading
      />,
    );
    expect(
      screen.getByRole("button", { name: "Save this choice" }),
    ).toBeDisabled();
    expect(
      screen.getByRole("button", { name: "Save this choice" }),
    ).toHaveAttribute("title", copy(strings.studioTools.actionInProgress));
    expect(
      screen.getByText(copy(strings.studioTools.actionInProgress)),
    ).toBeVisible();
    busy.unmount();

    const loading = render(<VariationBoard loading />);
    expect(screen.getByRole("status")).toHaveTextContent(
      copy(strings.studioTools.generatingAMeasuredCandidateSet),
    );
    loading.unmount();

    const errored = render(
      <VariationBoard error="Gateway unavailable" />,
    );
    expect(screen.getByRole("alert")).toHaveTextContent("Gateway unavailable");
    errored.unmount();

    const document = render(<DocumentPage />);
    const createDocument = screen.getByRole("button", {
      name: copy(strings.studioTools.createDocument),
    });
    expect(createDocument).toBeDisabled();
    expect(createDocument).toHaveAttribute(
      "title",
      copy(strings.studioTools.enterTitleBeforeCreatingDocument),
    );
    expect(
      screen.getByText(
        copy(strings.studioTools.enterTitleBeforeCreatingDocument),
      ),
    ).toBeVisible();
    expect(
      screen.getByText(copy(strings.studioTools.noDocumentSelected)),
    ).toBeVisible();
    document.unmount();

    vi.spyOn(globalThis, "fetch").mockRejectedValueOnce(
      new Error("registry down"),
    );
    const failedStyles = render(<StylesPage />);
    expect(await screen.findByRole("alert")).toHaveTextContent("registry down");
    failedStyles.unmount();
  });

  it("renders the style library empty state [REQ:PS-P0-029]", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation(() =>
      Promise.resolve(new Response("[]", { status: 200 })),
    );
    const styles = render(<StylesPage />);
    expect(
      await screen.findByText(copy(strings.workspace.noVoices)),
    ).toBeVisible();
    styles.unmount();
  });
});
