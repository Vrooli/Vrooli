import { stepsApi, type Picture, type Step, type StepInput } from "../api/steps";
import { editable, errorText, held, isModel, localStep, missing, prepareCopy, stillWaiting } from "./model";
import { toolById } from "../api/tools.generated";
import { explainError } from "../app/problems";

interface ViewState {
  picture?: Picture;
  steps: Step[];
  dirty: boolean;
  saving: boolean;
  attempt: number;
  affirmed?: string;
  remaining: number;
  error: string;
  problem?: ReturnType<typeof explainError>["kind"];
  canUndo: boolean;
  canRedo: boolean;
}

const quick = (step: Step) => {
  const tool = toolById[step.tool];
  if (!tool || step.off || step.use_ref) return true;
  if (step.state === "waiting") return false;
  // A non-remake play updates the changed fast steps and parks stale branches.
  if (step.state === "old") return true;
  if (step.state === "good") return true;
  return !isModel(tool) && tool.engine === "compute" && !missing(step, true);
};

function canPlayNow(picture: Picture) {
  return picture.status === "draft" && picture.steps.length > 0 && picture.steps.every(quick);
}

// A picture has exactly one writer. A newer gesture can arrive while its predecessor
// is being stored. Keep the gesture on screen and use the returned revision for the next PUT.
export class EditSession {
  private readonly listeners = new Set<() => void>();
  private state: ViewState;
  private past: string[] = [];
  private future: string[] = [];
  private timer?: number;
  private work?: Promise<void>;
  private making = false;
  private edits = 0;

  constructor(private readonly source: StepInput, picture?: Picture) {
    if (picture) {
      const revisions = picture.versions.map(v => v.revision);
      const current = revisions.indexOf(picture.revision);
      this.past = current > 0 ? revisions.slice(0, current) : [];
    }
    this.state = { picture, steps: picture?.steps ?? source.steps, dirty: false, saving: false, remaining: 0, attempt: 0, error: "", canUndo: !!this.past.length, canRedo: false };
  }
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };
  snapshot = () => this.state;
  private set(patch: Partial<ViewState>) {
    this.state = { ...this.state, ...patch, canUndo: !!this.past.length || (patch.dirty ?? this.state.dirty), canRedo: !!this.future.length };
    if (patch.error === "") this.state.problem = undefined;
    this.listeners.forEach(fn => fn());
  }
  private failed(reason:unknown) {
    const problem = explainError(reason);
    this.set({error:problem.kind==="unknown" ? errorText(reason) : problem.message, problem:problem.kind});
  }
  change(steps: Step[], affirmed?:string) {
    this.edits++;
    this.stopAfterCurrent();
    this.future = [];
    const local=steps.map(step=>{
      const copy=localStep(step,affirmed);
      // A new edit after a previously authorized result may use its
      // pixels. It never gets to re-run the original job implicitly.
      return copy!==step && step.state==="good" && step.result_ref && this.state.steps.includes(step) ?
        {...copy,use_ref:step.result_ref} : copy;
    });
    this.set({ steps:local, affirmed, dirty: true, error: "" });
    window.clearTimeout(this.timer);
    this.timer = window.setTimeout(() => { void this.flush(); }, 280);
  }
  private async save(autoRender:boolean) {
    const steps = this.state.steps;
    this.set({ saving: true, error: "" });
    try {
      let original = this.state.picture;
      if (!original) {
        original = await stepsApi.create({ ...this.source, steps: [] });
        this.set({ picture: original });
      }
      const picture = await stepsApi.update(original.id, {
        title:this.source.title, base_revision: original.revision, steps,
      });
      if (picture.revision !== original.revision) this.past.push(original.revision);
      if (this.state.steps !== steps) {
        this.set({ picture });
        return;
      }
      this.set({ picture, steps: picture.steps, dirty: false });
      // Quick work can be played immediately. Starting AI requires a separate gesture.
      if (autoRender && canPlayNow(picture)) {
        this.refresh(await stepsApi.render(picture.id, picture.revision),true);
      }
    } catch (error) {
      this.failed(error);
    } finally {
      this.set({ saving: false });
    }
  }
  async flush(autoRender=true) {
    window.clearTimeout(this.timer);
    if (this.work) await this.work;
    while (this.state.dirty) {
      this.work ??= this.save(autoRender).finally(() => { this.work = undefined; });
      await this.work;
      if (this.state.error) break;
    }
    return this.state.picture;
  }
  stopAfterCurrent() {
    if (this.state.remaining) this.set({remaining:0});
  }
  // The person has explicitly chosen to keep the other editor's changes as a
  // version too. A third writer can still win, so the next PUT is conditional.
  async resolveConflict() {
    const {picture,problem,saving}=this.state;
    if (!picture || problem!=="conflict" || saving) return;
    this.set({saving:true});
    try {
      const latest=await stepsApi.load(picture.id);
      this.future=[];
      const revisions=latest.versions.map(v=>v.revision);
      this.past=revisions.slice(0,Math.max(0,revisions.indexOf(latest.revision)));
      this.set({picture:latest,steps:this.state.dirty ? this.state.steps : latest.steps,error:""});
      await this.flush();
    } catch(reason) {
      this.failed(reason);
    } finally {
      this.set({saving:false});
    }
  }
  // One explicit request, one seed and revision per result. A new edit or
  // departure from this picture stops the next take from being submitted.
  async make(id:string, count:number, model?:string, consent=false) {
    if (this.making || this.state.picture?.status==="running") return;
    this.making=true;
    const total=Math.max(1,Math.min(4,Math.floor(count)));
    try {
      for (let i=0;i<total;i++) {
        const step=this.state.steps.find(s=>s.id===id);
        if (!step || step.off) return;
        const repeat=i>0 || (!this.state.dirty && step.state==="good");
        if (repeat || step.params?.variations || (model && model!==step.model)) {
          const params={...step.params};
          delete params.variations;
          const seed=repeat?(crypto.getRandomValues(new Uint32Array(1))[0] ?? 0) >>> 1:step.seed;
          this.change(this.state.steps.map(s=>s===step?{...step,params,seed,model:model || step.model,use_ref:undefined}:s));
        }
        this.set({remaining:total-i-1});
        await this.play(true,consent && i===0 ? id : undefined);
        const {picture,remaining,error}=this.state;
        if (!picture || !remaining || error || held(picture.active_job)) return;
        const rendered=await waitForRender(picture,p=>{
          if (!this.state.remaining || this.state.dirty || p.revision!==this.state.picture?.revision) return false;
          this.refresh(p);
          return !held(p.active_job);
        });
        if (!this.state.remaining || this.state.dirty || rendered.revision!==this.state.picture?.revision) return;
        this.refresh(rendered);
        if (rendered.status!=="completed") return;
      }
    } catch(error) {
      this.failed(error);
    } finally {
      this.making=false;
      this.stopAfterCurrent();
    }
  }
  async finishQuick() {
    const candidate = await this.flush();
    if (!candidate || candidate.status !== "running" || candidate.active_job || candidate.steps.some(s=>s.slow && !s.off)) return candidate;
    try {
      const until=Date.now()+5000;
      const rendered=await waitForRender(candidate,p=>!p.active_job && Date.now()<until);
      this.refresh(rendered);
      return rendered;
    } catch(reason) {
      this.failed(reason);
    }
  }
  async play(remake = false, consentStep?:string) {
    if (this.state.steps.some(step=>localStep(step,this.state.affirmed)!==step)) this.change(this.state.steps,this.state.affirmed);
    const edits=this.edits;
    const picture = await this.flush(false);
    if (consentStep && this.edits!==edits) return;
    if (!picture || this.state.dirty || this.state.saving || picture.status === "running") return;
    this.set({ saving: true, error: "", affirmed:undefined });
    try {
      const next = consentStep ? await stepsApi.render(picture.id,picture.revision,remake,consentStep) :
        await stepsApi.render(picture.id, picture.revision, remake);
      this.refresh(next,true);
    } catch (error) {
      this.failed(error);
    } finally {
      this.set({ saving: false });
    }
  }
  refresh(picture: Picture, submitted=false) {
    if (picture.revision === this.state.picture?.revision && !this.state.dirty) {
      // Retrying a failed revision reuses its revision ID. A cached failed
      // poll from the previous submission must not stop the new watcher.
      this.set({ picture, steps: picture.steps, error: "", attempt:this.state.attempt + Number(submitted) });
    }
  }
  async restore(revision: string, redo = false) {
    this.stopAfterCurrent();
    const current = await this.flush();
    if (!current || this.state.dirty || this.state.saving) return;
    this.set({ saving: true });
    try {
      const picture = await stepsApi.restore(current.id, revision, current.revision);
      (redo ? this.future : this.past).pop();
      (redo ? this.past : this.future).push(current.revision);
      if (this.snapshot().dirty) {
        this.set({picture});
        return;
      }
      this.set({ picture, steps: picture.steps, error: "", affirmed:undefined });
      // A second gesture can arrive while the earlier revision is being
      // stored. If that quick revision never rendered, finish it on undo.
      if (canPlayNow(picture)) this.refresh(await stepsApi.render(picture.id,picture.revision),true);
    } catch (error) {
      this.failed(error);
    } finally {
      this.set({ saving: false });
    }
  }
  async undo() {
    await this.flush();
    const revision = this.past[this.past.length - 1];
    if (revision) await this.restore(revision);
  }
  async redo() {
    const revision = this.future[this.future.length - 1];
    if (revision) await this.restore(revision, true);
  }
}

async function waitForRender(start:Picture, follow?: (picture:Picture)=>boolean, signal?: AbortSignal) {
  let result=start;
  let delay=start.steps.some(s=>s.slow) ? 1000 : 80;
  while (result.status === "running") {
    await new Promise<void>(resolve => {
      const timer = window.setTimeout(finish, delay);
      function finish() {
        window.clearTimeout(timer);
        signal?.removeEventListener("abort", finish);
        resolve();
      }
      signal?.addEventListener("abort", finish, {once:true});
    });
    if (signal?.aborted) return result;
    result = signal ? await stepsApi.load(start.id, start.revision, signal) : await stepsApi.load(start.id, start.revision);
    if (follow && !follow(result)) return result;
    delay=Math.min(delay*2,1200);
  }
  return result;
}

export function saveAsTool(title: string, steps: Step[], asks: string[]) {
  return stepsApi.create({ kind: "tool", title, steps: steps.map(editable), asks });
}

export interface BatchRow {
  needsLicense?: boolean;
  pending?: boolean;
  job?: Picture["active_job"];
  changedAgain?: boolean;
  id: string;
  pictureId?: string;
  before?: string;
  after?: string;
  ref?: string;
  error?: string;
  undone?: boolean;
  cover?: boolean;
}

// Every row has an independent revision and error. Pausing never cancels a job
// that was already accepted. Undo skips photos edited again on another device.
export function replayBatch(ids: string[], steps: Step[], update: () => void = () => undefined) {
  const rows: BatchRow[] = [];
  const sample = Math.min(3,ids.length);
  let target = sample;
  let observer: AbortController | undefined;
  let current: Promise<void> | undefined;
  const workers = steps.some(step => step.slow || toolById[step.tool]?.engine === "ai") ? 1 : 3;
  const advance = () => rows.length >= target && !rows.some(row => row.pending || row.needsLicense);

  // Abort status reads only. A submitted edit must return its revision even
  // if the owner leaves before the receipt arrives, so it can still be undone.
  function pause() { observer?.abort(); }
  async function run(signal: AbortSignal, checkOnly:boolean) {
    async function process(row: BatchRow) {
      row.error = undefined;
      row.needsLicense = false;
      update();
      function follow(picture: Picture) {
        row.pending = picture.status === "running";
        row.job = row.pending ? picture.active_job : undefined;
        if (held(row.job)) pause();
        update();
        return !signal.aborted;
      }
      try {
        let picture: Picture;
        if (row.after && row.pictureId) {
          picture = await stepsApi.load(row.pictureId, row.after, signal);
        } else {
          const receipt = await stepsApi.batch(row.id, prepareCopy(steps));
          picture = receipt.picture;
          row.pictureId = picture.id;
          row.before = receipt.before;
          row.after = picture.revision;
        }
        const result = follow(picture) && !checkOnly ? await waitForRender(picture, follow, signal) : picture;
        if (result.status === "running") return;
        if (result.status !== "completed" || result.steps.some(stillWaiting)) {
          throw new Error(result.error || "Review the steps on this photo.");
        }
        row.ref = result.result_ref;
        row.cover = result.cover;
      } catch (error) {
        if (row.pending && signal.aborted) return;
        const problem = explainError(error);
        if (!row.after && problem.kind === "household") {
          row.needsLicense = true;
          pause();
        } else {
          row.error = problem.message;
          if (row.pending) pause();
        }
      }
      update();
    }

    // Resolve the original job before issuing another write. Only a specific
    // refusal before an edit was accepted is eligible for resubmission.
    const pending = rows.filter(row=>row.pending);
    if (pending.length) await Promise.all(pending.map(process));
    if (checkOnly) return;
    const denied = rows.filter(row => row.needsLicense);
    async function worker() {
      while (!signal.aborted) {
        let row = denied.shift();
        if (!row) {
          const id = ids[rows.length];
          if (rows.length >= target || !id) return;
          row = {id};
          rows.push(row);
        }
        await process(row);
      }
    }
    await Promise.all(Array.from({length:workers},worker));
  }
  function start(action:"sample"|"all"|"check"|"resume") {
    if (current) return current;
    // A pause during the first three must never bypass their review.
    if (action==="all" && advance()) target = ids.length;
    observer = new AbortController();
    current = run(observer.signal,action==="check").finally(()=>{ current = undefined; });
    return current;
  }
  return {
    rows,
    get blocked() { return rows.some(row => row.needsLicense); },
    get paused() { return !advance(); },
    tryThree: () => start("sample"),
    rest: () => start("all"),
    check: () => start("check"),
    resume: () => start("resume"),
    pause,
    dispose() {
      pause();
      update = () => undefined;
      return current;
    },
    async undo() {
      let index = 0;
      async function worker() {
        while (index < rows.length) {
          const row = rows[index++];
          if (!row || row.undone || row.changedAgain || !row.before || !row.after || !row.pictureId) continue;
          try {
            await stepsApi.restore(row.pictureId, row.before, row.after);
            row.undone = true;
            row.pending = false;
            row.job = undefined;
          } catch (error) {
            const problem = explainError(error);
            row.changedAgain = problem.kind === "conflict";
            if (row.changedAgain) {
              row.ref = undefined;
              row.pending = false;
              row.job = undefined;
            }
            row.error = row.changedAgain ? "Changed again since this batch. Kept the newer edits." : problem.message;
          }
          update();
        }
      }
      await Promise.all(Array.from({length:3}, worker));
    },
  };
}
