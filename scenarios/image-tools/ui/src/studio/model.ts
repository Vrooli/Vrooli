import type { Step } from "../api/steps";
import { tools, toolById, type Tool, type ToolSetting } from "../api/tools.generated";

export type Values = Record<string, unknown>;
export type Size = { width: number; height: number };
export type Idea = { name: string; tool: Tool; settings: Values; when?:string };

export const cardTools = tools.filter(t => t.where === "card" || t.where === "preset" || t.where === "own-install");
export const wordTool = toolById.text_to_image;
export const light = toolById.adjust;
export const crop = toolById.crop;
export const pose = toolById.pose_generate;
export const edit = toolById.edit_instruct;
export const sketch = toolById.image_to_image;
export const clipTools = [toolById.video_edit, toolById.video_stills, toolById.video_export_animation].filter((t): t is Tool => !!t);
export const ideas: Idea[] = tools.flatMap(tool => (tool.ideas ?? []).map(idea => ({ ...idea, tool })));

export const uid = () => Array.from(crypto.getRandomValues(new Uint32Array(4)),n=>n.toString(16).padStart(8,"0")).join("");
export const isModel = (tool: Tool) => tool.engine === "ai";
export const asksFor = (tool: Tool, name: string) => tool.takes.some(p => p.name === name);
export const toolName = (step: Step) => toolById[step.tool]?.name ?? step.tool;
export const promptOf = (step: Step) => typeof step.params?.prompt === "string" ? step.params.prompt : "";
export const stillWaiting = (s: Step) => !s.off && !s.use_ref && (s.state === "waiting" || s.state === "old");
export const errorText = (reason: unknown) => reason instanceof Error ? reason.message : String(reason);

export function newStep(tool: Tool, values: Values = {}, size?: Size, id=uid()): Step {
  const params: Values = {};
  for (const item of tool.settings) {
    if (item.id === "frame_operations" || item.id === "variations" || item.id === "seed" || item.more || item.default === "") continue;
    params[item.id] = item.id==="timestamps_ms" ? [0] : item.default;
  }
  if (tool === crop && size) Object.assign(params, { x: 0, y: 0 }, size);
  const {seed, ...rest} = values;
  return { id, tool: tool.id, params: {...params, ...rest}, seed: typeof seed === "number" ? seed : undefined };
}

export function updateSetting(step: Step, key: string, value: unknown): Step {
  const change = key === "seed" ? { seed: Number(value) } : { params: { ...step.params, [key]: value } };
  return { ...step, ...change, use_ref: undefined };
}

export function before(steps: Step[], index: number, source: string) {
  const step = steps[index];
  if (step?.input_ref) return step.input_ref;
  const parent = step?.from;
  return parent === "original" ? source : previewRef(steps, parent ? steps.findIndex(s => s.id === parent) : index - 1, source);
}

export function previewRef(steps: Step[], index: number, source: string) {
  for (let i = index; i >= 0; i--) {
    const step = steps[i];
    if (!step || step.off) continue;
    const ref = step.use_ref || step.result_ref;
    if (ref) return ref;
    if (step.from === "original") return source;
    if (step.from) i = Math.min(i, steps.findIndex(s => s.id === step.from) + 1);
  }
  return source;
}

export function editable(step: Step): Step {
  const {id, tool, params, seed, off, model, from, mask_ref, reference_ref, reference_step, input_ref, plates, generation_only} = step;
  return {id, tool, params, seed, off, model, from, mask_ref, reference_ref, reference_step, input_ref, plates, generation_only};
}

export function prepareCopy(steps: Step[]) {
  const ids = new Map(steps.map(s => [s.id, uid()]));
  return steps.map(s => ({
    ...editable(s), id: ids.get(s.id) ?? uid(),
    from: s.from && (ids.get(s.from) ?? s.from),
    reference_step: s.reference_step && (ids.get(s.reference_step) ?? s.reference_step),
  }));
}

export function duplicate(steps: Step[], index: number) {
  const step = steps[index];
  return step ? [...steps.slice(0, index + 1), {...editable(step), id: uid()}, ...steps.slice(index + 1)] : steps;
}

export function remove(steps: Step[], index: number) {
  const step = steps[index];
  if (!step) return steps;
  return steps.filter(s => s !== step).map(s => ({
    ...s,
    from: s.from === step.id ? step.from ?? steps[index - 1]?.id ?? "original" : s.from,
    reference_step: s.reference_step === step.id ? undefined : s.reference_step,
  }));
}

function validOrder(steps: Step[]) {
  const seen = new Set(["original"]);
  return steps.every(s => {
    const valid = (!s.from || seen.has(s.from)) && (!s.reference_step || seen.has(s.reference_step));
    seen.add(s.id);
    return valid;
  });
}

export function reorder(steps: Step[], index: number, to: number) {
  const moved = steps.slice();
  const step = moved.splice(index, 1)[0];
  if (!step || to < 0 || to >= steps.length) return steps;
  moved.splice(to, 0, step);
  return validOrder(moved) ? moved : steps;
}

// Keep explicit branches intact. Do not move across a step with a painted mask.
export function bestOrder(steps: Step[]) {
  if (steps.some(s => s.mask_ref || s.reference_step || s.from || s.input_ref)) return steps;
  const order = ["make", "fix", "change", "cut", "light", "add", "effect"];
  const rank = (s: Step) => order.indexOf(toolById[s.tool]?.group ?? "");
  return [...steps].sort((a,b) => rank(a) - rank(b));
}

export function bandValues(setting: ToolSetting, count: number) {
  const { min = 0, max = 100, step = 1 } = setting;
  return Array.from({length: count}, (_, index) =>
    Number(Math.min(max, min + Math.round(index * (max - min) / (count - 1) / step) * step).toFixed(5)));
}

export function planWords(request: string) {
  const normal = (text: string) => text.toLowerCase().replace(/_/g, " ");
  const parts = request.split(/\s*(?:,|;|\bthen\b|\n)\s*/i).filter(part => part.trim());
  return parts.flatMap(part => {
    const text = normal(part).trim();
    const idea = ideas.find(i => text.includes(normal(i.name))) ??
      ideas.find(i => /warm|warmer/.test(text) && /warm/.test(normal(i.name))) ??
      ideas.find(i => /lighten|bright/.test(text) && /light/.test(normal(i.name)));
    if (idea) return [newStep(idea.tool, idea.settings)];
    const tool = cardTools.find(t => text.includes(normal(t.name)) || text === normal(t.id));
    const candidate = tool ?? edit;
    return candidate ? [newStep(candidate, asksFor(candidate, "prompt") ? {prompt: part.trim()} : {})] : [];
  });
}

export function missing(step: Step, hasInput: boolean) {
  const tool = toolById[step.tool];
  if (!tool) return "Unavailable tool";
  if (tool.takes.some(p=>p.name==="prompt" && p.required) && !promptOf(step).trim()) return "Describe the picture first.";
  if (tool.takes.some(p => p.kind === "mask" && p.required) && !step.mask_ref) return "Choose an area first.";
  if (tool.takes.some(p => p.name === "reference" && p.required) && !step.reference_ref && !step.reference_step) return "Choose a second photo.";
  if (tool.takes.some(p => p.name === "image" && p.required) && !hasInput && !step.input_ref) return "Choose a photo first.";
  if (tool === toolById.overlay && !step.params?.text && !step.reference_ref && !step.reference_step) return "Add words or a picture.";
  return "";
}

export function collageStep(images:(Size & {id:string})[], columns:number, gap:number):Step {
  const rows=Math.ceil(images.length/columns);
  const tile=Math.floor(3072/Math.max(columns,rows));
  const plates=images.map((photo,i)=>{
    const scale=(tile-gap)/Math.max(photo.width,photo.height);
    const width=Math.max(1,Math.round(photo.width*scale));
    const height=Math.max(1,Math.round(photo.height*scale));
    return {ref:"library:"+photo.id,width,height,
      x:(i%columns)*tile+Math.round((tile-width)/2),
      y:Math.floor(i/columns)*tile+Math.round((tile-height)/2)};
  });
  if (!toolById.composite) throw new Error("A collage needs the composite tool.");
  return {id:uid(),tool:toolById.composite.id,params:{width:tile*columns,height:tile*rows,background:"#ffffff"},plates};
}

// Do not pass dependency traces or local paths through to a photo caption.
export const isCheckerMissing = (message:string) =>
  /reviewer_unavailable|reviewer failed|checker unavailable|needed for safety review|safety review.*not installed/i.test(message);

export function explainFailure(error:string) {
  if (isCheckerMissing(error)) return "This computer needs the safety checker before it can finish the picture.";
  if (/refused|review blocked/i.test(error)) return "The required safety check refused this result. It cannot be released.";
  if (/permission|forbidden|denied|not allowed/i.test(error)) return "This change is not allowed under your rules.";
  if (/crop.*(?:larger|outside|bounds)/i.test(error)) return "The crop is larger than this photo. Choose a smaller area.";
  if (/disk|no space|ENOSPC/i.test(error)) return "There is not enough space to finish the picture.";
  if (/memory|capacity|cuda|gpu/i.test(error)) return "This model needs more memory. Pick a smaller one.";
  if (/remote|other computer/i.test(error)) return "The other computer is offline.";
  if (/fetch|network|connect|offline|timeout/i.test(error)) return "Check the connection. Keep this tab open until your changes are stored.";
  if (/base revision|changed since|conflict|stale revision/i.test(error)) return "The picture changed in another tab. Open it again before editing.";
  if (/\/home\/|\/var\/|\/tmp\/|Traceback|[a-z]:\\/i.test(error)) return "Review in Activity";
  return error;
}
