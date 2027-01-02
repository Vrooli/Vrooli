import { fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, it } from "vitest";
import { fieldValue } from "./collection";
import en from "../../i18n/locales/en.json";
import {
  open,
  corpus,
  sample,
  plan,
  run,
  enter,
  press,
  button,
  t,
} from "../../test-utils/training";

it("opens the selected set and keeps unreviewed material excluded", async () => {
  open("");
  fireEvent.click(await screen.findByText(corpus.name));
  expect(
    await screen.findByRole("heading", { name: sample.title }),
  ).toBeVisible();
  expect(screen.getByRole("button", { name: "Hold out" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "Train" })).toBeDisabled();
  expect(run).not.toHaveBeenCalled();
});
it("writes the current corpus revision and a request key when changing a reviewed sample", async () => {
  open("/private-id/samples", {
    "corpora/private-id/samples": {
      items: [
        {
          ...sample,
          localInference: true,
          authorId: "me",
          rights: "own",
          evidence: "authored",
        },
      ],
      total: 1,
    },
  });
  fireEvent.click(await screen.findByRole("button", { name: "Hold out" }));
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      "corpora/private-id/samples/s-1",
      { use: "holdout" },
      expect.objectContaining({
        "If-Match": "4",
        "Idempotency-Key": expect.any(String),
      }),
    ),
  );
});
it("does not offer authorization for a preview returned for another job", async () => {
  open("/private-id/train?job=alpha", {
    "jobs/run": { ...plan, job_id: "beta" },
  });
  expect(await screen.findByText(/preview did not match/)).toBeVisible();
  expect(screen.queryByRole("button", { name: "Start training" })).toBeNull();
  expect(run).toHaveBeenCalledWith(
    "jobs/run",
    { jobId: "alpha", dryRun: true },
    expect.anything(),
  );
});
it.each([true, false])(
  "requires fresh authorization for the reviewed plan and timing, startNow=%s",
  async (startNow) => {
    open("/private-id/train?job=alpha");
    const submit = await screen.findByRole("button", {
      name: "Start training",
    });
    expect(submit).toBeDisabled();
    fireEvent.change(screen.getByLabelText(/Estimated duration/), {
      target: { value: "42" },
    });
    fireEvent.click(screen.getByLabelText(/Allow idle servers/));
    expect(submit).toBeDisabled();
    fireEvent.click(screen.getByLabelText(/I reviewed the plan/));
    const timing = screen.getByLabelText(en.studioTraining.trainingTiming);
    expect(timing).toHaveValue("now");
    fireEvent.change(timing, { target: { value: "quiet" } });
    expect(submit).toBeDisabled();
    if (startNow) fireEvent.change(timing, { target: { value: "now" } });
    fireEvent.click(screen.getByLabelText(/I reviewed the plan/));
    fireEvent.click(submit);
    await waitFor(() =>
      expect(run).toHaveBeenCalledWith(
        "jobs/run",
        {
          jobId: "alpha",
          dryRun: false,
          confirmation: "I reviewed the plan and authorize training",
          planSha256: plan.plan_sha256,
          runEstimate: "42m",
          allowReclaim: true,
          startNow,
        },
        expect.anything(),
      ),
    );
  },
);
it("keeps a preference disabled until the facts check, while allowing rejection", async () => {
  open("/private-id/compare", {
    "jobs/alpha/comparison": {
      cases: [
        {
          id: "case-id",
          goal: "Keep the date",
          original: "In April.",
          a: "April.",
          b: "May.",
        },
      ],
    },
  });
  expect(
    await screen.findByRole("button", { name: "Prefer A" }),
  ).toBeDisabled();
  fireEvent.click(screen.getByRole("button", { name: "Reject both" }));
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      "jobs/alpha/votes",
      { caseId: "case-id", vote: "reject", facts: false, notes: "" },
      expect.anything(),
    ),
  );
});
it("shows identical readings once and offers only tie or reject", async () => {
  open("/private-id/compare", {
    "jobs/alpha/comparison": {
      cases: [
        {
          id: "same-id",
          goal: "Keep the date",
          original: "We left in April.",
          a: "  In April.\n",
          b: "In April. ",
        },
      ],
    },
  });
  await screen.findByText(/Keep the date/);
  expect(screen.getAllByText(/In April\./)).toHaveLength(1);
  expect(screen.getByText(t.bothReadings)).toBeVisible();
  expect(screen.getByText(t.identicalReadingsNote)).toBeVisible();
  expect(screen.queryByRole("button", { name: t.preferA })).toBeNull();
  expect(screen.queryByRole("button", { name: t.preferB })).toBeNull();
  expect(screen.queryByText(/Reading A/)).toBeNull();
  expect(screen.queryByText(/Reading B/)).toBeNull();
  expect(run).not.toHaveBeenCalled();
  await press(t.tie);
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      "jobs/alpha/votes",
      { caseId: "same-id", vote: "tie", facts: false, notes: "" },
      expect.anything(),
    ),
  );
});
it("keeps an existing vote for identical readings without resubmitting", async () => {
  open("/private-id/compare", {
    "jobs/alpha/comparison": {
      cases: [
        {
          id: "same-id",
          goal: "Keep the date",
          original: "We left in April.",
          a: "In April.",
          b: "In April.",
          vote: "reject",
        },
      ],
    },
  });
  await screen.findByText(/Keep the date/);
  expect(screen.getByText(t.bothReadings)).toBeVisible();
  expect(screen.getByText(new RegExp(t.decisionRecorded))).toHaveTextContent(
    "reject",
  );
  expect(screen.queryByRole("button", { name: t.tie })).toBeNull();
  expect(run).not.toHaveBeenCalled();
});
it("rotates new cover art and allows an explicit override", async () => {
  open("/new", { corpora: { items: [corpus], total: 3 } });
  const cover = screen.getByLabelText(en.studioTraining.cover);
  await waitFor(() => expect(cover).toHaveValue("3"));
  fireEvent.change(cover, { target: { value: "5" } });
  fireEvent.change(screen.getByLabelText(en.studioTraining.setName), {
    target: { value: "Letters" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Create set" }));
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      "corpora",
      expect.objectContaining({ art: 5, name: "Letters" }),
      expect.anything(),
    ),
  );
});
it("requires explicit destination selection and prevents a remote build", async () => {
  open("/private-id/train", {
    "/api/v1/settings/defaults": {
      trainingTarget: "ask",
      trainingReview: "manual",
    },
  });
  await screen.findByText(en.studioTraining.chooseAComputerBeforePlanning);
  const consent = screen.getByLabelText(/permission to train and test/);
  expect(consent).toBeDisabled();
  fireEvent.click(screen.getByRole("button", { name: "This machine" }));
  await waitFor(() => expect(consent).toBeEnabled());
  fireEvent.click(consent);
  fireEvent.click(screen.getByRole("button", { name: "Compute Manager" }));
  expect(consent).not.toBeChecked();
  expect(screen.getByRole("button", { name: "Build dataset" })).toBeDisabled();
});
const collection = {
  id: "collection-1",
  corpusId: corpus.id,
  corpusRevision: 4,
  revision: 7,
  origin: "https://example.substack.com",
  authorId: "writer",
  publication: "Evenings",
  status: "partial",
  from: "2025-01-01",
  through: "2025-02-01",
  limit: 2,
  pageLimit: 2,
  deadline: "2099-04-30T12:00:00Z",
  accepted: 1,
  excluded: 0,
  pages: 1,
};
function collector(
  id: string,
  available = true,
  extra: Record<string, unknown> = {},
) {
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: {
      value: function (this: HTMLDialogElement) {
        this.open = true;
      },
      configurable: true,
    },
    close: {
      value: function (this: HTMLDialogElement) {
        this.open = false;
      },
      configurable: true,
    },
  });
  open("/private-id/collect?agent=" + id, {
    "collections/capabilities": {
      available,
      reason: available ? "" : "No signed worker",
    },
    "corpora/private-id/collections": id ? collection : { items: [collection] },
    "collections/collection-1": collection,
    ...extra,
  });
}
const cc = en.studioCollector;
it("offers a local export without granting access when the browser worker is unavailable", async () => {
  collector("new", false);
  expect(await screen.findByText(cc.browserAccessUnavailable)).toBeVisible();
  await press(cc.checkAgain);
  expect(screen.getByRole("button", { name: cc.reviewAccess })).toBeDisabled();
  expect(screen.queryByLabelText(cc.sharedTabUUID)).toBeNull();
  expect(run).not.toHaveBeenCalled();
});
it("requires a fresh tab offer, an exact article under the approved origin and explicit consent", async () => {
  collector("new");
  await screen.findByLabelText(cc.publicationAddress);
  enter(cc.publicationAddress, collection.origin);

  enter(cc.authorHandle, "@writer");
  enter(cc.from, collection.from);
  enter(cc.through, collection.through);
  fireEvent.click(
    screen.getByLabelText(cc.iWroteThisWorkAndHaveTheRightToCollectIt),
  );
  await waitFor(() =>
    expect(screen.getByRole("button", { name: cc.reviewAccess })).toBeEnabled(),
  );
  fireEvent.click(screen.getByRole("button", { name: cc.reviewAccess }));
  await press(cc.back);
  await press(cc.reviewAccess);
  const button = await screen.findByRole("button", {
    name: cc.readThisArticle,
  });
  const sharedTab = "11111111-1111-4111-8111-111111111111";
  enter(cc.exactArticleURL, "https://other.substack.com/p/dispatch");
  enter(cc.sharedTabUUID, sharedTab);
  fireEvent.click(button);
  expect(run).not.toHaveBeenCalled();
  fireEvent.click(
    screen.getByLabelText(cc.iAuthorizeReadOnlyAccessToThisTabForOneArticle),
  );
  fireEvent.click(button);
  expect(await screen.findByText(/Choose a new article/)).toBeVisible();
  expect(run).not.toHaveBeenCalled();
  const articleUrl = collection.origin + "/p/dispatch";
  enter(cc.exactArticleURL, articleUrl);
  fireEvent.click(button);
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      "corpora/private-id/collections",
      expect.objectContaining({
        sharedTab,
        articleUrl,
        authorId: "writer",
        mode: "sharedTab",
        limit: 1,
        pageLimit: 1,
      }),
      expect.objectContaining({ "If-Match": "4" }),
    ),
  );
  expect(
    await screen.findByRole("button", { name: cc.finishAndReview }),
  ).toBeVisible();
  expect(JSON.stringify(localStorage)).not.toContain(sharedTab);
});
it("resumes a partial collection with the collection revision rather than the set revision", async () => {
  collector(collection.id);
  fireEvent.click(
    await screen.findByRole("button", { name: cc.shareAnArticle }),
  );
  const sharedTab = "11111111-1111-4111-8111-111111111112";
  const articleUrl = collection.origin + "/p/morning";
  enter(cc.exactArticleURL, articleUrl);
  enter(cc.sharedTabUUID, sharedTab);
  fireEvent.click(
    screen.getByLabelText(cc.iAuthorizeReadOnlyAccessToThisTabForOneArticle),
  );
  await waitFor(() =>
    expect(
      screen.getByRole("button", { name: cc.readThisArticle }),
    ).toBeEnabled(),
  );
  fireEvent.click(screen.getByRole("button", { name: cc.readThisArticle }));
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      "collections/collection-1/resume",
      { sharedTab, articleUrl },
      expect.objectContaining({ "If-Match": "7" }),
    ),
  );
});
it("reviews staged article text and commits only the reviewed import digest", async () => {
  collector(collection.id, true, {
    "collections/collection-1": {
      ...collection,
      status: "review",
      importId: "batch-1",
    },
    "corpora/private-id/imports/batch-1/preview": {
      digest: "digest-1",
      accepted: 1,
      issues: [],
      rows: [{ sourceId: "01", title: "Rain", text: "Rain fell at noon." }],
    },
  });
  fireEvent.click(
    await screen.findByRole("button", { name: cc.previewArticles }),
  );
  expect(await screen.findByText(/Rain fell at noon/)).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: cc.addReviewedArticles }));
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      "corpora/private-id/imports/batch-1/commit",
      { digest: "digest-1" },
      expect.objectContaining({ "If-Match": "4" }),
    ),
  );
});
const eligible = {
  cases: [
    {
      id: "case-id",
      goal: "Keep the date",
      original: "In April.",
      a: "April.",
      b: "May.",
      vote: "a",
    },
  ],
  eligible: true,
};
const voice = {
  jobId: "alpha",
  role: "prose.private.alpha",
  model: "private-example",
  verifiedAt: "2026-01-01T08:00:00Z",
  receipt: "r1",
};
it("requires separate human confirmation before checking an eligible private voice", async () => {
  open("/private-id/compare", {
    "jobs/alpha/comparison": eligible,
    "jobs/alpha/receipt": {},
    "jobs/alpha/promote": voice,
  });
  const submit = await screen.findByRole("button", {
    name: cc.verifyPrivateVoice,
  });
  expect(submit).toBeDisabled();
  fireEvent.click(
    screen.getByLabelText(cc.iReviewedThisVoiceAndAuthorizePrivateUse),
  );
  fireEvent.click(submit);
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      "jobs/alpha/promote",
      { confirmation: "I reviewed this voice and authorize private use" },
      expect.anything(),
    ),
  );
});
it("sends only the verified run and receipt to the selected draft", async () => {
  open("/private-id/compare", {
    "jobs/alpha/comparison": eligible,
    "jobs/alpha/receipt": { voice },
    "/api/v1/studio/projects": {
      projects: [
        { title: "Archive", pieces: [{ title: "Two letters", id: "piece-A" }] },
      ],
    },
    "drafts/piece-A/voice": { pieceId: "piece-A" },
  });
  await screen.findByRole("option", { name: /Two letters/ });
  fireEvent.change(screen.getByRole("combobox"), {
    target: { value: "piece-A" },
  });
  fireEvent.click(
    await screen.findByRole("button", { name: cc.useOnThisDraft }),
  );
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      "drafts/piece-A/voice",
      { jobId: "alpha", receipt: "r1" },
      expect.anything(),
    ),
  );
  expect(run).toHaveBeenCalledTimes(1);
});
it("rejects a receipt belonging to a different run", async () => {
  open("/private-id/compare", {
    "jobs/alpha/comparison": eligible,
    "jobs/alpha/receipt": { voice: { ...voice, jobId: "beta" } },
  });
  expect(
    await screen.findByText(
      cc.theReceiptDidNotMatchThisRunRefreshBeforeAttachin,
    ),
  ).toBeVisible();
  expect(screen.queryByRole("combobox")).toBeNull();
  expect(run).not.toHaveBeenCalled();
});

it("opens a past collection and stops it only after confirmation", async () => {
  collector("");
  fireEvent.click(await screen.findByText(cc.previousCollections));
  fireEvent.click(await screen.findByText(collection.publication));
  await press(cc.shareAnArticle);
  await press(cc.back);
  await press(cc.stopCollection);
  await press(cc.keepCollecting);
  expect(run).not.toHaveBeenCalled();
  await press(cc.stopCollection);
  await press(cc.discardStagedArticlesAndStop);
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      "collections/collection-1/cancel",
      {},
      expect.objectContaining({ "If-Match": "7" }),
    ),
  );
});

it("keeps already-read articles reviewable when access expires", async () => {
  collector(collection.id, true, {
    "collections/collection-1": {
      ...collection,
      status: "paused",
      deadline: "2025-01-01",
      gaps: ["Missing page"],
      lastSourceId: "page",
      reason: "Expired",
    },
  });
  expect(await button(cc.shareAnArticle)).toBeDisabled();
  expect(screen.getByText(/Missing page/)).toBeVisible();
  await press(cc.finishAndReview);
  await waitFor(() =>
    expect(run).toHaveBeenCalledWith(
      "collections/collection-1/finish",
      {},
      expect.objectContaining({ "If-Match": "7" }),
    ),
  );
});

it("will not review an import when the set changes", async () => {
  collector(collection.id, true, {
    "collections/collection-1": {
      ...collection,
      status: "review",
      importId: "batch",
      corpusRevision: 1,
    },
  });
  expect(await button(cc.previewArticles)).toBeDisabled();
  expect(run).not.toHaveBeenCalled();
});

it("isolates another set's collection", async () => {
  collector(collection.id, true, {
    "collections/collection-1": { ...collection, corpusId: "another" },
  });
  await screen.findByText(cc.thisCollectionBelongsToADifferentSet);
  expect(screen.queryByText(collection.publication)).toBeNull();
  await press(t.close);
  await screen.findByText(t.writingSamples);
});

it("opens an archive checkpoint only after retry eligibility", async () => {
  collector(collection.id, true, {
    "collections/collection-1": {
      ...collection,
      mode: "xArchive",
      sourceKind: "x_reply",
      retryAfter: "2098-02-01",
      lastSourceId: "42",
    },
  });
  expect(await button(en.studioX.resume)).toBeDisabled();
  expect(run).not.toHaveBeenCalled();
});

it("shows progress for an active read", async () => {
  collector(collection.id, true, {
    "collections/collection-1": { ...collection, status: "reading" },
  });
  expect(await screen.findByLabelText(cc.readingArticle)).toBeVisible();
  expect(screen.queryByRole("button", { name: cc.shareAnArticle })).toBeNull();
});

it("returns a completed archive to samples without offering another commit", async () => {
  collector(collection.id, true, {
    "collections/collection-1": {
      ...collection,
      status: "review",
      committed: true,
      mode: "xArchive",
    },
  });
  await screen.findByText(t.alreadyImported);
  expect(screen.getByText(cc.done)).toHaveAttribute(
    "href",
    "/training/private-id/samples",
  );
  expect(screen.queryByText(cc.stopCollection)).toBeNull();
});

it("checks export format and scope before offering collected articles for excluded review", async () => {
  collector("", true, {
    "corpora/private-id/collections": (_q: URLSearchParams, method: string) =>
      method === "GET" ? { items: [] } : { id: "saved" },
    "collections/saved": {
      accepted: 1,
      excluded: 1,
      status: "done",
      gaps: ["One duplicate"],
    },
  });
  await press(/Substack/);
  enter(t.authorID, "writer");
  enter(t.publication, "Daybook");
  enter(t.maximumItems, "1");
  fireEvent.click(screen.getByRole("checkbox"));
  const input = screen.getByLabelText(t.chooseAJSONLExport);
  function submit(name: string, rows: object[]) {
    const data = rows.map((x) => JSON.stringify(x)).join("\n");
    const file = Object.assign(new File([data], name), {
      arrayBuffer: () => Promise.resolve(new TextEncoder().encode(data).buffer),
    });
    fireEvent.change(input, { target: { files: [file] } });
    const form = input.closest("form");
    if (!form) throw new Error("Missing collector form");
    fireEvent.submit(form);
  }
  const row = {
    sourceKind: "substack",
    sourceId: "entry",
    text: "Cloud cover",
    publication: "Daybook",
    authorId: "writer",
  };
  submit("notes.txt", [row]);
  await screen.findByText(t.smallJSON);
  submit("posts.jsonl", [row, row]);
  await screen.findByText(t.collectLimit);
  submit("posts.jsonl", [{ ...row, sourceKind: "private" }]);
  await screen.findByText(t.removePrivate);
  expect(run).not.toHaveBeenCalled();
  submit("posts.jsonl", [row]);
  await screen.findByText(/One duplicate/);
  expect(run).toHaveBeenCalledWith(
    "corpora/private-id/collections",
    expect.objectContaining({
      sourceKind: "substack",
      limit: 1,
      rows: [
        expect.objectContaining({ use: "exclude", localInference: false }),
      ],
    }),
    expect.objectContaining({ "If-Match": "4" }),
  );
  expect(screen.getByText(t.reviewSamples)).toHaveAttribute(
    "href",
    "/training/private-id/samples?use=exclude",
  );
});

it("keeps a revoked voice out of the draft picker even after passing evaluation", async () => {
  open("/private-id/compare", {
    "jobs/alpha/comparison": eligible,
    "jobs/alpha/receipt": { voice, revoked: true },
  });
  await screen.findByText(cc.permissionWasWithdrawnThisVoiceIsUnavailable);
  expect(screen.queryByRole("combobox")).toBeNull();
  expect(run).not.toHaveBeenCalled();
});

it("allows a paused archive to be inspected and backed out of without resubmitting", async () => {
  collector(collection.id, true, {
    "collections/collection-1": {
      ...collection,
      mode: "xArchive",
      sourceKind: "x_post",
    },
  });
  await press(en.studioX.resume);
  expect(await screen.findByLabelText(en.studioX.choose)).toBeVisible();
  await press(cc.back);
  expect(await button(en.studioX.resume)).toBeEnabled();
  expect(run).not.toHaveBeenCalled();
});

it("accepts only text fields for a collection identity", () => {
  const data = new FormData();
  data.set("author", new File(["writer"], "unexpected.txt"));
  expect(fieldValue(data, "author")).toBe("");
  expect(fieldValue(data, "missing")).toBe("");
  data.set("author", "  writer  ");
  expect(fieldValue(data, "author")).toBe("writer");
});

it("distinguishes an excluded reference set from a voice with a holdout", async () => {
  const reference = { ...corpus, train: 0, holdout: 0, exclude: 3 };
  open("", { corpora: { items: [reference], total: 1 } });
  expect(await screen.findByText(/3 samples · 3 excluded/)).toBeVisible();
  expect(screen.queryByText(/0 held out/)).toBeNull();
});
