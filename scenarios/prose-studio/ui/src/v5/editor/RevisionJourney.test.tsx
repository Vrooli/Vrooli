import { expect, it } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import {
  launchEditor,
  button,
  enter,
  change,
  press,
  chapter,
  copy as c,
  unavailable,
} from "./editorFixture";
import type { Comparison, Feedback } from "./data";

const open = launchEditor(renderWithProviders);
const base = { ...chapter, text: "North pier. Gate two." };
const second = "Use the upper pier.";
const feedback: Feedback = {
  id: "r",
  pieceId: chapter.id,
  generation: 4,
  baseId: "v4",
  createdAt: chapter.updatedAt,
  message: "The ferry moved",
  count: 2,
  status: "available",
  candidates: ["South pier. Gate six.", second],
};
const firstPier = "North";
const diff: Comparison = {
  currentText: base.text,
  baseText: base.text,
  candidate: "South pier. Gate six.",
  preview: "South pier. Gate six.",
  stale: false,
  token: "review-4",
  hunks: [
    { id: "pier", start: 0, end: 5, before: firstPier, after: "South" },
    { id: "gate", start: 17, end: 20, before: "two", after: "six" },
  ],
};
const versions = {
  versions: [
    { ...base, id: "v4", createdAt: base.updatedAt, label: "Published" },
    {
      ...base,
      id: "v3",
      createdAt: base.updatedAt,
      text: diff.candidate,
      label: "Before storm",
    },
  ],
};
const post = "/pieces/port/requests",
  decisions = "/requests/r/decisions",
  review = "revise?request=r";
const openMore = () => fireEvent.click(screen.getByText(c.moreOptions));
it("previews a partial edit and persists exactly the chosen hunk before accepting", async () => {
  let saved = base;
  const { calls, router } = open(
    review,
    ({ path, body }) => {
      if (path === "/requests/r") return feedback;
      if (path.endsWith("/compare")) return diff;
      if (path === "/pieces/port") return saved;
      if (path === decisions) {
        if (body.action === "apply")
          saved = { ...base, generation: 5, text: "North pier. Gate six." };
        return { ...feedback, ...body };
      }
    },
    base,
  );
  fireEvent.click(
    await screen.findByRole("button", { name: c.clearAll }, { timeout: 3500 }),
  );
  expect(button(c.acceptChanges)).toBeDisabled();
  await press(c.selectAll);
  fireEvent.click(screen.getByText(firstPier));
  await press(c.preview);
  const partial = "North pier. Gate six.";
  expect(screen.getByText(partial)).toBeVisible();
  await press(c.proposal);
  expect(screen.getByText(diff.candidate)).toBeVisible();
  await press(c.changes);
  fireEvent.click(screen.getByText(firstPier));
  fireEvent.click(screen.getByText(firstPier));
  await press(c.acceptChanges);
  expect(
    await screen.findByRole("textbox", { name: c.manuscript }),
  ).toHaveValue(partial);
  const changes = calls.filter((call) => call.path === decisions);
  expect(changes.map((call) => call.body.action)).toEqual([
    "select",
    "select",
    "select",
    "select",
    "select",
    "apply",
  ]);
  expect(changes.at(-1)).toMatchObject({
    tag: '"4"',
    body: { version: 1, selected: ["gate"], token: diff.token },
  });
  expect(router.state.location.state).toMatchObject({
    revision: "v4",
    receipt: 1,
  });
  await press(c.dismissReceipt);
  await waitFor(() => expect(router.state.location.state).toBeNull());
}, 10000);
it("requires a fresh preview of stale suggestions and preserves a failed selection warning", async () => {
  const { requests } = open(
    review,
    ({ path }) => {
      if (path === "/requests/r") return feedback;
      if (path.endsWith("/compare")) return { ...diff, stale: true };
      if (path === decisions) return unavailable();
    },
    base,
  );
  await screen.findByText(c.thisDraftHasChanged);
  expect(button(c.previewChanges)).toBeDisabled();
  await press(c.selectAll);
  await screen.findByRole("alert");
  await press(c.previewChanges);
  expect(button(c.acceptChanges)).toBeVisible();
  expect(requests(decisions).map((r) => r.body.action)).toEqual(["select"]);
});
it("compares takes and turns the second take into an editable manual proposal", async () => {
  const { requests, router } = open(
    review,
    ({ path, method, body }) => {
      if (path === "/requests/r") return feedback;
      if (path.endsWith("/compare"))
        return body.version === 1
          ? diff
          : {
              ...diff,
              candidate: second,
              preview: second,
              token: "second",
              hunks: [
                {
                  id: "whole",
                  start: 0,
                  end: base.text.length,
                  before: base.text,
                  after: second,
                },
              ],
            };
      if (path === "/requests/next" || (path === post && method === "POST"))
        return { ...feedback, id: "next" };
    },
    base,
  );
  await press(c.take + " 2");
  await screen.findByText(second);
  await press(c.editProposal);
  expect(screen.getByRole("textbox", { name: c.editByHand })).toHaveValue(
    feedback.candidates?.[1],
  );
  enter(c.editByHand, "Use the ramp by the upper pier.");
  await press(c.reviewChanges);
  await waitFor(() =>
    expect(requests(post)[0]?.body).toMatchObject({
      candidate: "Use the ramp by the upper pier.",
      count: 1,
      saveOnly: false,
    }),
  );
  await waitFor(() =>
    expect(router.state.location.search).toBe("?request=next"),
  );
});
it("retains the retry key after a failed generation and cancels the queued request", async () => {
  let interrupted = true;
  const { requests, router } = open("takes", ({ path, method }) => {
    if (path === post && method === "POST")
      return interrupted
        ? unavailable()
        : { ...feedback, status: "queued", candidates: [] };
    if (path === "/requests/r")
      return { ...feedback, status: "queued", candidates: [] };
    if (path === decisions) return { ...feedback, status: "cancelled" };
  });
  await screen.findByRole("textbox", { name: c.whatShouldChangeAndWhy });
  enter(c.whatShouldChangeAndWhy, "Start at the dock");
  await press(c.tighten);
  openMore();
  const toggle = screen.getByRole("checkbox", { name: c.requestTwoTakes });
  expect(toggle).toBeChecked();
  fireEvent.click(toggle);
  fireEvent.click(toggle);
  fireEvent.click(
    screen.getByRole("checkbox", {
      name: c.useTheCurrentBriefVoiceAndPrivateSourcesForANewLo,
    }),
  );
  await press(c.suggestChanges);
  await screen.findByRole("alert");
  interrupted = false;
  await press(c.suggestChanges);
  await press(c.cancelRequest);
  expect(requests(post)[0]?.body).toMatchObject({
    count: 2,
    newBrief: true,
    saveOnly: false,
  });
  expect(requests(post)[0]?.body).not.toHaveProperty("route");
  expect(requests(post)[1]?.key).toEqual(requests(post)[0]?.key);
  await waitFor(() =>
    expect(requests(decisions)[0]?.body).toEqual({ action: "cancel" }),
  );
  await waitFor(() =>
    expect(router.state.location).toMatchObject({
      pathname: "/pieces/port/revise",
      search: "",
    }),
  );
});
it("saves feedback without invoking generation, and clears an ambiguous passage", async () => {
  const draft = {
    ...feedback,
    status: "saved",
    candidates: [],
    passage: "Take",
  };
  const { requests, router } = open(review, ({ path, method }) => {
    if (path === post && method === "GET") return [draft];
    if (path === post || path === "/requests/saved")
      return { ...draft, id: "saved", passage: "" };
    if (path === "/requests/r") return draft;
  });
  await screen.findByText(c.feedbackSaved);
  expect(button(c.suggestChanges)).toBeDisabled();
  await press(c.useFullDraft);
  await press(c.saveFeedback);
  await waitFor(() =>
    expect(requests(post)[0]?.body).toEqual({
      saveOnly: true,
      message: feedback.message,
      count: 2,
    }),
  );
  await waitFor(() =>
    expect(router.state.location.search).toBe("?request=saved"),
  );
});
it("opts into a whole-piece instructional rewrite and clears the passage scope", async () => {
  const saved = {
    ...feedback,
    status: "saved",
    candidates: [],
    passage: "North pier",
  };
  const queued = {
    ...feedback,
    id: "rewrite",
    route: "instructional",
    status: "queued",
    candidates: [],
  };
  const { requests } = open("revise?request=r", ({ path, method }) => {
    if (path === "/requests/r") return saved;
    if (path === "/requests/rewrite") return queued;
    if (path === post && method === "POST") return queued;
  });
  await screen.findByRole("textbox", { name: c.whatShouldChangeAndWhy });
  expect(button(c.useFullDraft)).toBeVisible();
  openMore();
  const option = screen.getByRole("checkbox", { name: c.instructionalRewrite });
  expect(option).not.toBeChecked();
  fireEvent.click(option);
  expect(option).toBeChecked();
  await screen.findByText(c.instructionalRewriteConstraints);
  expect(screen.queryByRole("button", { name: c.useFullDraft })).toBeNull();
  expect(button(c.saveFeedback)).toBeDisabled();
  expect(button(c.reviewChanges)).toBeDisabled();
  enter(c.whatShouldChangeAndWhy, "Rewrite for a new reader");
  await press(c.suggestChanges);
  await waitFor(() => {
    const body = requests(post)[0]?.body;
    expect(body).toMatchObject({
      message: "Rewrite for a new reader",
      route: "instructional",
      saveOnly: false,
    });
    expect(body).not.toHaveProperty("passage");
  });
});
it("shows a rejected instructional rewrite as an alert without offering acceptance", async () => {
  const error =
    "the instructional rewrite could not be accepted without a material change: number changed. No proposal was saved; the original draft is unchanged";
  open("revise?request=bad", ({ path }) =>
    path === "/requests/bad"
      ? {
          ...feedback,
          id: "bad",
          route: "instructional",
          status: "failed",
          candidates: [],
          error,
        }
      : undefined,
  );
  const alert = await screen.findByRole("alert");
  expect(alert).toHaveTextContent(c.instructionalRewriteRejected);
  expect(alert).toHaveTextContent(error);
  openMore();
  expect(
    screen.getByRole("checkbox", { name: c.instructionalRewrite }),
  ).toBeChecked();
  expect(screen.queryByRole("button", { name: c.acceptChanges })).toBeNull();
});
it("reviews an instructional proposal before any change is accepted", async () => {
  const { requests } = open(
    review,
    ({ path }) => {
      if (path === "/requests/r")
        return { ...feedback, route: "instructional" };
      if (path.endsWith("/compare")) return diff;
    },
    base,
  );
  await screen.findByText(c.instructionalRewriteReview);
  expect(
    await screen.findByRole("button", { name: c.acceptChanges }),
  ).toBeVisible();
  expect(requests(decisions)).toHaveLength(0);
});
it("prevents cross-piece access to proposals", async () => {
  open(review, ({ path }) =>
    path === "/requests/r" ? { ...feedback, pieceId: "hill" } : undefined,
  );
  await screen.findByText(c.thisRequestBelongsToAnotherPiece);
  expect(screen.queryByRole("button", { name: c.acceptChanges })).toBeNull();
});
it("discards an unneeded suggestion without changing the manuscript", async () => {
  const { requests, router } = open(
    review,
    ({ path }) => {
      if (path === "/requests/r") return feedback;
      if (path.endsWith("/compare")) return diff;
      if (path === decisions) return { ...feedback, status: "discarded" };
    },
    base,
  );
  await press(c.setAside);
  await waitFor(() => expect(router.state.location.search).toBe(""));
  expect(requests(decisions)[0]?.body).toEqual({ action: "discard" });
});
it("names a checkpoint, compares an earlier version and restores the full version", async () => {
  const { requests, router } = open(
    "versions",
    ({ path, method }) => {
      if (path.endsWith("/versions")) return method === "GET" ? versions : base;
      if (path.endsWith("/compare")) return diff;
      if (path.endsWith("/restore")) return { ...base, text: diff.candidate };
      if (path === post) return [{ ...feedback, resultId: "v3" }];
    },
    base,
  );
  await screen.findByRole("combobox", { name: c.savedVersion });
  enter(c.versionName, "  North crossing  ");
  await press(c.saveVersion);
  await waitFor(() => expect(router.state.location.search).toContain("v4"));
  expect(requests("/pieces/port/versions")[0]?.body).toEqual({
    label: "North crossing",
  });
  change(screen.getByRole("combobox", { name: c.savedVersion }), "v3");
  await screen.findByText(feedback.message);
  fireEvent.click(screen.getByText(c.versionDetailsRestore));
  await press(c.restoreFullVersion);
  await waitFor(() =>
    expect(requests("/pieces/port/restore")[0]?.body).toEqual({
      revisionId: "v3",
    }),
  );
  expect(
    await screen.findByRole("textbox", { name: c.manuscript }),
  ).toHaveValue(diff.candidate);
});
it.each(["ok", "changed", "stale"])(
  "rechecks the exact selective restore before applying (%s)",
  async (scenario) => {
    const { requests } = open(
      "versions",
      ({ path, body, method }) => {
        if (path.endsWith("/versions")) return versions;
        if (path.endsWith("/compare"))
          return body.requestId
            ? { ...diff, token: "frozen", stale: scenario === "stale" }
            : diff;
        if (path === post && method === "POST")
          return { ...feedback, generation: scenario === "changed" ? 3 : 4 };
        if (path === decisions) return { ...feedback, status: "applied" };
      },
      base,
    );
    await press(c.selectAll);
    await press(c.applyToDraft);
    if (scenario === "ok") {
      await waitFor(() =>
        expect(requests(decisions)[0]?.body).toMatchObject({
          action: "apply",
          token: "frozen",
          selected: ["pier", "gate"],
        }),
      );
      await screen.findByRole("textbox", { name: c.manuscript });
    } else {
      expect(await screen.findByRole("alert")).toHaveTextContent(
        scenario === "changed"
          ? c.theWorkingCopyChangedCompareAgain
          : c.thePreviewChangedCompareAgain,
      );
      expect(requests(decisions)).toHaveLength(0);
    }
    expect(requests(post)[0]?.body.candidate).toBe(diff.candidate);
  },
);
it("recovers from an outdated version link without silently restoring another checkpoint", async () => {
  const { requests } = open(
    "versions?revision=gone",
    ({ path }) => {
      if (path.endsWith("/versions"))
        return {
          versions: [
            { ...base, id: "old", label: "", createdAt: base.updatedAt },
          ],
        };
      if (path.endsWith("/compare"))
        return { ...diff, preview: base.text, candidate: base.text, hunks: [] };
    },
    base,
  );
  fireEvent.click(
    await screen.findByRole("link", {
      name: c.versionUnavailableShowAllVersions,
    }),
  );
  await screen.findByText(c.theTextMatchesYourWorkingDraft);
  expect(screen.getByRole("option")).toHaveTextContent(base.title);
  expect(requests("/pieces/port/restore")).toHaveLength(0);
});
