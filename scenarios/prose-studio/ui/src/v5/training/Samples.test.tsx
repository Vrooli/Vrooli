import { fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import {
  base,
  button,
  corpus,
  enter,
  open,
  press,
  run,
  sample,
  samples,
  t,
} from "../../test-utils/training";

const approved = {
  ...sample,
  id: "approved",
  title: "The crossing",
  rights: "permission",
  authorId: "editor",
  evidence: "Signed scope",
  localInference: true,
};
const withdrawn = {
  ...approved,
  id: "closed",
  title: "Tide chart",
  withdrawn: true,
  text: "",
};
const revision = expect.objectContaining({ "If-Match": "4" });

it("uses the library filters to find eligible destinations without offering archived sets for collection", async () => {
  const archived = { ...corpus, id: "old", archived: true, name: "Winter" };
  const ready = { ...corpus, id: "ready", jobs: [], name: "Ready essays" };
  const review = {
    ...corpus,
    id: "new",
    total: 1,
    kind: "",
    name: "Notes",
    train: 0,
    jobs: [],
  };
  open("", {
    corpora: (q: URLSearchParams) => ({
      items: q.get("offset") === "0" ? [corpus, archived] : [review, ready],
      total: 4,
    }),
  });
  await screen.findByText(review.name);
  expect(screen.queryByText(archived.name)).toBeNull();
  enter(t.filterTrainingSets, "history");
  await waitFor(() => expect(screen.queryByText(review.name)).toBeNull());
  expect(screen.getByText(corpus.name)).toBeVisible();
  enter(t.filterTrainingSets, "review");
  await screen.findByText(review.name);
  expect(screen.queryByText(corpus.name)).toBeNull();
  enter(t.findATrainingSet, "winter");
  await screen.findByText(t.clearFilters);
  enter(t.filterTrainingSets, "archived");
  expect((await screen.findByText(archived.name)).closest("a")).toHaveAttribute(
    "href",
    "/training/old/details",
  );
  enter(t.findATrainingSet, "");
  await press(t.collectData);
  expect((await screen.findByText(ready.name)).closest("a")).toHaveAttribute(
    "href",
    "/training/ready/collect",
  );
  await press(t.cancel);
  await waitFor(() =>
    expect(screen.getByText(ready.name).closest("a")).toHaveAttribute(
      "href",
      "/training/ready/samples",
    ),
  );
});

it("creates the first set with an explicit cover and opens its empty sample list", async () => {
  open("", {
    corpora: (_q: URLSearchParams, method: string) =>
      method === "POST" ? corpus : { items: [], total: 0 },
    [base]: { ...corpus, train: 0, total: 0, jobs: [] },
    [samples]: { items: [], total: 0 },
  });
  fireEvent.click(await screen.findByText(t.createYourFirstSet));
  await screen.findByLabelText(t.setName);
  enter(t.setName, corpus.name);
  enter(/Cover/, "1");
  await press(t.createSet);
  await screen.findByText(t.emptySamples);
  expect(run).toHaveBeenCalledWith(
    "corpora",
    expect.objectContaining({ name: corpus.name, art: 1 }),
    expect.anything(),
  );
});

it("reuses an interrupted save key and keeps edits after a conflict", async () => {
  open("/private-id/details", {
    [base]: (_q: URLSearchParams, method: string) =>
      method === "GET"
        ? corpus
        : Response.json({ error: "Newer revision" }, { status: 412 }),
  });
  await screen.findByLabelText(t.setName);
  enter(t.setName, "On tides");
  await press(t.saveDetails);
  expect(await screen.findByRole("alert")).toHaveTextContent(/Newer revision/);
  expect(screen.getByLabelText(t.setName)).toHaveValue("On tides");
  await press(t.saveDetails);
  await waitFor(() => expect(run).toHaveBeenCalledTimes(2));
  expect(run.mock.calls[0]?.[2]["Idempotency-Key"]).toMatch(/^[a-f0-9]{32}$/);
  expect(run.mock.calls[1]).toEqual(run.mock.calls[0]);
});

it.each([true, false])(
  "uses the correct set lifecycle operation, archived=%s",
  async (archived) => {
    open("/private-id/details", { [base]: { ...corpus, archived } });
    if (archived) expect(await button(t.saveDetails)).toBeDisabled();
    await press(archived ? t.restoreSet : t.archiveSet);
    await waitFor(() =>
      expect(run).toHaveBeenCalledWith(
        base + (archived ? "/restore" : ""),
        {},
        revision,
      ),
    );
    expect(fetch).toHaveBeenCalledWith(
      expect.stringContaining(base),
      expect.objectContaining({ method: archived ? "POST" : "DELETE" }),
    );
  },
);

it("disallows sensitive pasted text and requires evidence when moving into training", async () => {
  open("/private-id/add");
  await press(t.pasteAPassage);
  enter(t.sampleName, sample.title);
  enter(t.textToKeep, "password=not-a-password");
  expect(await button(t.addSample)).toBeDisabled();
  enter(t.textToKeep, sample.text);
  enter(/Use this sample/, "train");
  expect(screen.getByLabelText(t.permissionNote)).toBeRequired();
  enter(t.authorID, "writer");
  enter(/Authorship/, "own");
  enter(t.permissionNote, "Original notes, local use");
  fireEvent.click(screen.getByRole("checkbox"));
  await press(t.addSample);
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      samples,
      expect.objectContaining({
        text: sample.text,
        localInference: true,
        use: "train",
        rights: "own",
        authorId: "writer",
      }),
      revision,
    ),
  );
});

it("copies the selected visible generation and leaves private notes, cuts and grants behind", async () => {
  const piece = {
    id: "draft",
    generation: 8,
    title: "Rain",
    text: sample.text,
    notes: "private",
  };
  open("/private-id/add", {
    "/api/v1/studio/projects": {
      projects: [
        {
          title: "Diary",
          pieces: [piece, { ...piece, id: "cut", title: "Deleted", cut: true }],
        },
      ],
    },
    "/api/v1/studio/pieces/draft": piece,
  });
  await screen.findByRole("option", { name: /Rain/ });
  expect(screen.queryByRole("option", { name: /Deleted/ })).toBeNull();
  enter(/Choose from/, piece.id);
  enter(t.findAProject, "Diary");
  expect(await button(t.reviewACopy)).toBeDisabled();
  await screen.findByRole("option", { name: /Rain/ });
  enter(/Choose from/, piece.id);
  await press(t.reviewACopy);
  await press(t.addSample);
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      samples,
      expect.objectContaining({
        sourceKind: "draft",
        sourceId: "draft-8",
        threadId: "draft",
        use: "exclude",
        localInference: false,
        text: sample.text,
      }),
      revision,
    ),
  );
  expect(run.mock.calls[0]?.[1]).not.toHaveProperty("notes");
});

it.each(["withdraw", "save", "archive"])(
  "requires an explicit edit action to %s a sample",
  async (mode) => {
    open("/private-id", { [samples]: { items: [approved], total: 1 } });
    await press(t.editCopy);
    if (mode === "withdraw") {
      await press(t.withdrawPermission2);
      await press(t.cancel);
      expect(run).not.toHaveBeenCalled();
      await press(t.withdrawPermission2);
      await press(t.confirmWithdrawal);
    } else if (mode === "save") {
      enter(t.sampleName, "Revised");
      await press(t.saveCopy);
    } else await press(t.archive);
    await waitFor(() =>
      expect(run).toHaveBeenCalledWith(
        samples + "/approved" + (mode === "withdraw" ? "/withdraw" : ""),
        mode === "save" ? expect.objectContaining({ title: "Revised" }) : {},
        revision,
      ),
    );
    expect(fetch).toHaveBeenCalledWith(
      expect.stringContaining("samples/approved"),
      expect.objectContaining({
        method:
          mode === "archive" ? "DELETE" : mode === "save" ? "PATCH" : "POST",
      }),
    );
  },
);

it("keeps withdrawn writing locked and blocks bulk training until every selection is approved", async () => {
  open("/private-id/samples", {
    [base]: { ...corpus, manifest: "verified" },
    [samples]: { items: [approved, sample, withdrawn], total: 3 },
  });
  fireEvent.click(await screen.findByText(withdrawn.title));
  await screen.findByText(t.permissionWithdrawn);
  expect(screen.queryByRole("button", { name: t.editCopy })).toBeNull();
  await press(t.allSamples);
  await press(t.reviewInBulk);
  await press(t.selectAll);
  expect(screen.getByLabelText(/Tide chart/)).toBeDisabled();
  enter(/Move to/, "train");
  expect(await button(/Apply to 2/)).toBeDisabled();
  await press(t.clear);
  const target = screen.getByLabelText(/The crossing/);
  fireEvent.click(target);
  fireEvent.click(target);
  expect(await button(/Apply to 0/)).toBeDisabled();
  fireEvent.click(target);
  await press(/Apply to 1/);
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      base + "/bulk",
      { ids: [approved.id], use: "train" },
      revision,
    ),
  );
});

it("retries sample lookup, pages, and restricts restoration to archived copies", async () => {
  const lookup = vi.fn((q: URLSearchParams) => ({
    items:
      q.get("archived") === "only"
        ? [{ ...sample, archived: true }]
        : q.get("q")
          ? []
          : [q.get("offset") === "40" ? approved : sample],
    total: 41,
  }));
  let first = true;
  open("/private-id", {
    [samples]: (q: URLSearchParams) => {
      if (first) {
        first = false;
        return Response.json({ message: "Offline" }, { status: 503 });
      }
      return lookup(q);
    },
  });
  await press(t.retry);
  await press(t.next);
  await screen.findByText(approved.title, { selector: "b" });
  await press(t.previous);
  await screen.findByText(sample.title, { selector: "b" });
  enter(t.findASample, "snow");
  await screen.findByText(t.noResults);
  enter(t.filterSamples, "archived");
  await press(t.restoreSample);
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(samples + "/s-1/restore", {}, revision),
  );
  expect(
    lookup.mock.calls.some(
      ([q]) =>
        q.get("archived") === "only" &&
        q.get("offset") === "0" &&
        q.get("q") === "snow",
    ),
  ).toBe(true);
});
