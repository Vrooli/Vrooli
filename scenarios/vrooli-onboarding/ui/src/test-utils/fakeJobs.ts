import { create } from "@bufbuild/protobuf";
import { type Timestamp, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError, type ConnectRouter } from "@connectrpc/connect";
import { ChecksSchema, Decision, FirstJobService, type GetJobRunResponse, GetJobRunResponseSchema, JobState, type Repeat, RepeatSchema } from "@vrooli/proto-types/vrooli-onboarding/v1/firstjob/firstjob_pb";

export interface FakeJobsOptions {
  /** How the ready-made job goes: something to fix, nothing to fix, or the helper gives up. */
  job?: "fixes" | "nothing" | "fails" | "legacy" | "changed";
  /** Nothing on this computer to work on. */
  noProject?: boolean;
  /** Lines of work it shows before it is done. All at once unless told otherwise. */
  linesPerLook?: number;
  /** Every coding agent is signed out. */
  signedOut?: boolean;
  /** The first available helper bills by usage. */
  metered?: boolean;
  /** The app that did the work wants the yes on its own page. */
  yesElsewhere?: boolean;
  /** The job runs every night already. */
  nightly?: boolean;
}

const WORK = ["Copied acme-shop. Yours is untouched.", "Running its tests.", "3 of 214 tests fail.", "Claude Code is on it.", "Checking the result ourselves."];
const FILES = [
  { path: "cart/total.ts", linesAdded: 1, linesRemoved: 1, diff: "diff --git a/cart/total.ts b/cart/total.ts\n--- a/cart/total.ts\n+++ b/cart/total.ts\n@@ -12,3 +12,3 @@ export function total(cart: Cart) {\n   const pct = cart.discount;\n-  return sum * (1 - pct);\n+  return round2(sum * (1 - pct));\n }\n" },
  { path: "orders/date.ts", linesAdded: 1, linesRemoved: 1, diff: "diff --git a/orders/date.ts b/orders/date.ts\n--- a/orders/date.ts\n+++ b/orders/date.ts\n@@ -4,3 +4,3 @@\n export const dayOf = (order: Order) =>\n-  new Date(order.at).getDate();\n+  zonedDay(order.at, shop.zone);\n \n" },
  { path: "stock/check.ts", linesAdded: 3, linesRemoved: 0, diff: "diff --git a/stock/check.ts b/stock/check.ts\n--- a/stock/check.ts\n+++ b/stock/check.ts\n@@ -8,2 +8,5 @@ export function check(sku: string, quantity: number) {\n+  if (stock[sku] < quantity) {\n+    throw new SoldOut(sku);\n+  }\n   return true;\n }\n" },
];
const OUT = "You are signed out of it.";
const METERED = "You pay for each token used.";
const RULES = [
  { id: "project", question: "Which project?", value: "/home/me/acme-shop", label: "acme-shop", choices: [
    { value: "/home/me/acme-shop", label: "acme-shop", detail: "Changed today.", available: true },
    { value: "/home/me/letters", label: "letters", detail: "Changed yesterday.", available: true },
  ] },
  { id: "what", question: "What should it do?", value: "fix", label: "fix what fails", choices: [
    { value: "fix", label: "fix what fails", detail: "It works on a copy.", available: true },
    { value: "tell", label: "tell me what fails", detail: "Nothing is changed.", available: true },
  ] },
  { id: "who", question: "Who does the work?", value: "one", label: "Claude Code", choices: [
    { value: "one", label: "Claude Code", detail: "Uses the plan you already pay for.", available: true },
    { value: "two", label: "Codex", detail: OUT, available: false },
  ] },
  { id: "ask", question: "When should it ask you?", value: "show", label: "Show me before saving", choices: [
    { value: "show", label: "Show me before saving", detail: "You say yes to the changes.", available: true },
    { value: "save", label: "Save it, I will look later", detail: "Only when every test passes. You can undo it.", available: true },
  ] },
];

/** One app has a ready-made job. It works, shows what it did, and waits for a yes. */
export class FakeJobs {
  readonly runs = new Map<string, GetJobRunResponse>();
  readonly asked: Record<string, string>[] = [];
  readonly repeats: Repeat[] = [];
  readonly appId = "aquila";
  /** A prerequisite disappeared after a job finished. */
  repeatUnavailable = false;
  /** Somebody says yes on the other page. */
  answeredThere = (): void => undefined;

  constructor(private readonly options: FakeJobsOptions) {
    if (options.nightly) this.repeats.push(this.repeat("repeat-1", "02:00", []));
  }

  private repeat = (id: string, at: string, days: string[]): Repeat => create(RepeatSchema, {
    id, appId: this.appId, title: "Run the tests in acme-shop and fix what fails", at, days, on: true, lastAt: this.ago(8 * 60), lastResult: "It worked.", lastWorked: true,
  });
  private ago = (minutes: number): Timestamp => timestampFromDate(new Date(Date.now() - minutes * 60_000));

  private find(id: string): GetJobRunResponse {
    const run = this.runs.get(id);
    if (!run) throw new ConnectError("There is no such job", Code.NotFound);
    return run;
  }

  private advance(run: GetJobRunResponse): void {
    if (run.state !== JobState.WORKING) return;
    const { job = "fixes", linesPerLook = Infinity } = this.options;
    const shown = run.work.length;
    if (shown < WORK.length && Number.isFinite(linesPerLook)) {
      run.work.push(...this.lines(shown, shown + linesPerLook));
      return;
    }
    run.work = this.lines(0, WORK.length);
    run.startedAt = this.ago(4);
    run.finishedAt = this.ago(0);
    if (job === "fails") {
      Object.assign(run, { state: JobState.FAILED, error: "The coding agent found no fix, so nothing was changed.", nextAction: "Try another coding agent, or look at the failing tests yourself." });
      return;
    }
    run.state = JobState.READY;
    if (job === "nothing") {
      run.before = create(ChecksSchema, { passed: 214 });
      run.summary = "All 214 tests pass. There is nothing to fix.";
      return;
    }
    const { files } = create(GetJobRunResponseSchema, { files: FILES });
    Object.assign(run, { files, canKeep: true, before: create(ChecksSchema, { passed: 211, failed: 3 }), after: create(ChecksSchema, { passed: 214 }), summary: "Before: 3 of 214 tests fail. Now: All 214 tests pass." });
    if (job === "legacy") {
      run.canKeep = false;
      run.nextAction = "This older review cannot confirm the exact changes.";
    }
  }

  private lines = (from: number, to: number) => create(GetJobRunResponseSchema, { work: WORK.slice(from, to).map((text) => ({ text, at: this.ago(0) })) }).work;

  routes = (router: ConnectRouter): void => {
    router.service(FirstJobService, {
      getJobForm: ({ appId }) => (appId !== this.appId ? {} : {
        jobId: "fix-tests",
        rules: RULES.map((rule) => {
          if (this.options.noProject && rule.id === "project") return { ...rule, value: "", label: "a project", choices: [] };
          if ((this.options.noProject || this.repeatUnavailable) && rule.id === "what") return { ...rule, choices: rule.choices.map((choice) => ({ ...choice, available: false, detail: this.options.noProject ? "We found no project with tests in your home folder." : "The app that makes safe copies does not answer. Start it, then try again." })) };
          if (this.options.signedOut && rule.id === "who") return { ...rule, choices: rule.choices.map((choice) => ({ ...choice, detail: OUT, available: false })) };
          if (this.options.metered && rule.id === "who") return { ...rule, choices: rule.choices.map((choice) => (choice.available ? { ...choice, detail: METERED } : choice)) };
          return rule;
        }),
        helpers: [
          { id: "one", name: "Claude Code", cost: this.options.metered ? METERED : "Uses the plan you already pay for.", costsExtra: this.options.metered, ...(this.options.signedOut ? { missing: OUT, mendUrl: "https://maker.example/sign-in" } : {}) },
          { id: "two", name: "Codex", missing: "It needs a key from OpenAI.", mendUrl: "/keys/openai/api_key" },
          { id: "local", name: "A model on this computer", cost: "The first time it downloads 7 GB.", missing: "It needs 8 GB more memory." },
        ],
        blockers: [...(this.options.noProject ? ["We found no project with tests in your home folder."] : []), ...(this.repeatUnavailable ? ["The app that makes safe copies does not answer. Start it, then try again."] : []), ...(this.options.signedOut ? ["You are signed out of Claude Code. Choose \"tell me what fails\" to go on without one. That is free."] : [])],
        paragraph: ["Run the tests in ", "project", " and ", "what", ". ", "who", " does the work. ", "ask", "."].map((value) => ({ piece: RULES.some((rule) => rule.id === value) ? { case: "ruleId" as const, value } : { case: "text" as const, value } })),
      }),
      startJob: ({ choices, idempotencyKey }) => {
        const runId = `job-${idempotencyKey.slice(0, 8)}`;
        if (!this.runs.has(runId)) {
          this.asked.push(choices);
          this.runs.set(runId, create(GetJobRunResponseSchema, { runId, state: JobState.WORKING, startedAt: this.ago(0), work: this.lines(0, 1) }));
        }
        return { runId };
      },
      getJobRun: ({ runId }) => {
        const run = this.find(runId);
        this.advance(run);
        return run;
      },
      decideJob: ({ runId, decision }) => {
        const run = this.find(runId);
        if (this.options.job === "changed") throw new ConnectError("The copy changed since the tests ran.", Code.Aborted);
        if (this.options.yesElsewhere && (decision === Decision.KEEP || decision === Decision.DISCARD)) {
          this.answeredThere = () => { run.state = decision === Decision.KEEP ? JobState.KEPT : JobState.DISCARDED; };
          throw new ConnectError("The app that did the work wants your answer on its own page. Open http://localhost:9/runs/7", Code.FailedPrecondition);
        }
        run.state = { [Decision.UNSPECIFIED]: run.state, [Decision.KEEP]: JobState.KEPT, [Decision.DISCARD]: JobState.DISCARDED, [Decision.UNDO]: JobState.UNDONE }[decision];
        run.canKeep = false;
        run.canUndo = decision === Decision.KEEP;
        return { run };
      },
      stopJob: ({ runId }) => {
        const run = this.find(runId);
        Object.assign(run, { state: JobState.STOPPED, summary: "You stopped it. Your project was not touched." });
        return { run };
      },
      listRepeats: ({ appId }) => ({ repeats: this.repeats.filter((one) => !appId || one.appId === appId) }),
      saveRepeat: ({ at, days }) => {
        const repeat = this.repeat(`repeat-${this.repeats.length + 2}`, at, days);
        repeat.lastAt = undefined;
        repeat.lastResult = "";
        this.repeats.push(repeat);
        return { repeat };
      },
      removeRepeat: ({ id }) => {
        this.repeats.splice(this.repeats.findIndex((one) => one.id === id), 1);
        return {};
      },
    });
  };
}
