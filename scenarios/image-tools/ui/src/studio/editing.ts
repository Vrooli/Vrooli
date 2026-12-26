import { stepsApi, type Picture, type Step, type StepInput } from "../api/steps";
import { editable, errorText, isModel, missing, prepareCopy, stillWaiting } from "./model";
import { toolById } from "../api/tools.generated";

interface ViewState {
  picture?: Picture;
  steps: Step[];
  dirty: boolean;
  saving: boolean;
  remaining: number;
  error: string;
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

  constructor(private readonly source: StepInput, picture?: Picture) {
    if (picture) {
      const revisions = picture.versions.map(v => v.revision);
      const current = revisions.indexOf(picture.revision);
      this.past = current > 0 ? revisions.slice(0, current) : [];
    }
    this.state = { picture, steps: picture?.steps ?? source.steps, dirty: false, saving: false, remaining: 0, error: "", canUndo: !!this.past.length, canRedo: false };
  }
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };
  snapshot = () => this.state;
  private set(patch: Partial<ViewState>) {
    this.state = { ...this.state, ...patch, canUndo: !!this.past.length || (patch.dirty ?? this.state.dirty), canRedo: !!this.future.length };
    this.listeners.forEach(fn => fn());
  }
  change(steps: Step[]) {
    this.stopAfterCurrent();
    this.future = [];
    this.set({ steps, dirty: true, error: "" });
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
        this.refresh(await stepsApi.render(picture.id, picture.revision));
      }
    } catch (error) {
      this.set({ error: errorText(error) });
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
  // One explicit request, one seed and revision per result. A new edit or
  // departure from this picture stops the next take from being submitted.
  async make(id:string, count:number) {
    if (this.state.remaining || this.state.picture?.status==="running") return;
    const total=Math.max(1,Math.min(4,Math.floor(count)));
    try {
      for (let i=0;i<total;i++) {
        const step=this.state.steps.find(s=>s.id===id);
        if (!step || step.off) return;
        const repeat=i>0 || (!this.state.dirty && step.state==="good");
        if (repeat || step.params?.variations) {
          const params={...step.params};
          delete params.variations;
          const seed=repeat?crypto.getRandomValues(new Uint32Array(1))[0]:step.seed;
          this.change(this.state.steps.map(s=>s===step?{...step,params,seed,use_ref:undefined}:s));
        }
        this.set({remaining:total-i-1});
        await this.play(true);
        const {picture,remaining,error}=this.state;
        if (!picture || !remaining || error) return;
        const rendered=await waitForRender(picture);
        if (!this.state.remaining || this.state.dirty || rendered.revision!==this.state.picture?.revision) return;
        this.refresh(rendered);
        if (rendered.status!=="completed") return;
      }
    } catch(error) {
      this.set({error:errorText(error)});
    } finally {
      this.stopAfterCurrent();
    }
  }
  async finishQuick() {
    const candidate = await this.flush();
    if (!candidate || candidate.status !== "running" || candidate.steps.some(s=>s.slow && !s.off)) return candidate;
    try {
      const rendered=await waitForRender(candidate);
      this.refresh(rendered);
      return rendered;
    } catch(reason) {
      this.set({error:errorText(reason)});
    }
  }
  async play(remake = false) {
    const picture = await this.flush(false);
    if (!picture || this.state.dirty || picture.status === "running") return;
    this.set({ saving: true, error: "" });
    try {
      const next = await stepsApi.render(picture.id, picture.revision, remake);
      this.refresh(next);
    } catch (error) {
      this.set({ error: errorText(error) });
    } finally {
      this.set({ saving: false });
    }
  }
  refresh(picture: Picture) {
    if (picture.revision === this.state.picture?.revision && !this.state.dirty) {
      this.set({ picture, steps: picture.steps, error: "" });
    }
  }
  async restore(revision: string, redo = false) {
    this.stopAfterCurrent();
    const current = await this.flush();
    if (!current || this.state.dirty) return;
    this.set({ saving: true });
    try {
      const picture = await stepsApi.restore(current.id, revision);
      (redo ? this.future : this.past).pop();
      (redo ? this.past : this.future).push(current.revision);
      this.set({ picture, steps: picture.steps, error: "" });
      // A second gesture can arrive while the earlier revision is being
      // stored. If that quick revision never rendered, finish it on undo.
      if (canPlayNow(picture)) this.refresh(await stepsApi.render(picture.id,picture.revision));
    } catch (error) {
      this.set({ error: errorText(error) });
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

async function waitForRender(start:Picture) {
  let result=start;
  let delay=start.steps.some(s=>s.slow) ? 1000 : 80;
  while (result.status === "running") {
    await new Promise(resolve => window.setTimeout(resolve, delay));
    result = await stepsApi.load(start.id, start.revision);
    delay=Math.min(delay*2,1200);
  }
  return result;
}

export function saveAsTool(title: string, steps: Step[], asks: string[]) {
  return stepsApi.create({ kind: "tool", title, steps: steps.map(editable), asks });
}

export interface BatchRow {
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
  let paused=false;
  const workers=steps.some(step=>step.slow || toolById[step.tool]?.engine==="ai") ? 1 : 3;
  async function run(limit: number) {
    paused = false;
    const worker=async()=>{
      while(!paused && rows.length<limit) {
        const id=ids[rows.length];
        if (!id) return;
        await processPhoto(id);
      }
    };
    await Promise.all(Array.from({length:workers},worker));
  }
  async function processPhoto(id:string) {
      const row: BatchRow = { id };
      rows.push(row);
      update();
      try {
        const { before, picture } = await stepsApi.batch(id, prepareCopy(steps));
        row.pictureId = picture.id;
        row.before = before;
        row.after = picture.revision;
        const result = await waitForRender(picture);
        if (result.status !== "completed" || result.steps.some(stillWaiting)) {
          throw new Error(result.error || "Review the steps on this photo.");
        }
        row.ref = result.result_ref;
        row.cover = result.cover;
      } catch (error) {
        row.error = errorText(error);
      }
      update();
  }
  return {
    rows,
    tryThree: () => run(3),
    rest: () => run(ids.length),
    pause() { paused = true; },
    async undo() {
      let index=0;
      async function worker() {
        while (index<rows.length) {
          const row=rows[index++];
          if (!row || row.undone || !row.before || !row.after || !row.pictureId) continue;
        try {
          const current = await stepsApi.load(row.pictureId);
          if (current.revision !== row.after) throw new Error("Changed again since this batch. Kept the newer edits.");
          await stepsApi.restore(row.pictureId, row.before);
          row.undone = true;
        } catch (error) {
          row.error = errorText(error);
        }
        update();
        }
      }
      await Promise.all(Array.from({length:3},worker));
    },
  };
}
