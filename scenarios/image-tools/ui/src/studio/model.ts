import type { Picture, Step } from "../api/steps";
import { tools, toolById, type Tool, type ToolSetting } from "../api/tools.generated";
import { explainError } from "../app/problems";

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
export function held(job:Picture["active_job"]) {
  const time=job?.start_after;
  if (!time || job.state==="canceling") return;
  const at=Date.parse(time);
  if (!Number.isFinite(at)) return "paused";
  return at>Date.now() ? time:undefined;
}
export const errorText = (reason: unknown) => reason instanceof Error ? reason.message : String(reason);

// Number fields may temporarily contain invalid values. Never use one to
// allocate a canvas. The upload guard checks the full decoded area as well.
export function canvasSize(step?:Step):Size|undefined {
  const setting=(axis:"width"|"height")=>{
    const field=wordTool?.settings.find(s=>s.id===axis);
    const value=Number(step?.params?.[axis] || field?.default);
    return Number.isInteger(value) && value>0 && value<=(field?.max ?? 16384) ? value:0;
  };
  const width=setting("width"),height=setting("height");
  if (width && height && width*height<=128_000_000) return {width,height};
}

export function newStep(tool: Tool, values: Values = {}, size?: Size, id=uid()): Step {
  const params: Values = {};
  for (const item of tool.settings) {
    if (item.id === "frame_operations" || item.id === "variations" || item.id === "seed" || item.more || item.default === "") continue;
    params[item.id] = item.id==="timestamps_ms" ? [0] : item.default;
  }
  if (tool === crop && size) Object.assign(params, { x: 0, y: 0 }, size);
  if (tool === wordTool) {
    for (const setting of tool.settings) {
      if (setting.id==="width" || setting.id==="height") params[setting.id]=setting.default;
    }
  }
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
  const {id, tool, params, seed, off, model, from, mask_ref, reference_ref, reference_step, input_ref, plates, generation_only} = localStep(step);
  return {id, tool, params, seed, off, model, from, mask_ref, reference_ref, reference_step, input_ref, plates, generation_only};
}

// A stored recipe can originate in another client. Permission to send it
// away or acquire a missing model belonged to that request alone. Omitting
// these options restores the steps service's local, no-acquisition defaults.
const oneTimePermissions=new Set([
  "allow_byok","allowByok","auto_acquire","autoAcquire","fallback_policy","fallbackPolicy",
  "allow_reclaim","allowReclaim","private_ok","privateOk","terms_ok","termsOk","away_ok","awayOk",
  "cost_ok","costOk","consent_affirmed","consentAffirmed",
]);
export const asksConsent = (tool?:Tool) =>
  tool?.engine==="video" && tool.settings.some(field=>field.id==="consent_affirmed");

export function localStep(step: Step, affirmed?:string): Step {
  if (!step.params) return step;
  const allowed=(key:string)=>!oneTimePermissions.has(key) ||
    (key==="consent_affirmed" && step.id===affirmed && asksConsent(toolById[step.tool]));
  const changes=Object.keys(step.params).some(key=>!allowed(key));
  const {adapters}=step.params;
  const stripTerms=Array.isArray(adapters) && adapters.some((item:unknown)=>!!item && typeof item==="object" &&
    ("license_terms_accepted" in item || "licenseTermsAccepted" in item));
  if (!changes && !stripTerms) return step;
  const params:Values=Object.fromEntries(Object.entries(step.params).filter(([key])=>allowed(key)));
  if (stripTerms) params.adapters=adapters.map((item:unknown)=>{
    if (!item || typeof item!=="object" || Array.isArray(item)) return item;
    return Object.fromEntries(Object.entries(item).filter(([key])=>key!=="license_terms_accepted" && key!=="licenseTermsAccepted"));
  });
  return {...step,params};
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
  if ((tool===wordTool || tool===sketch) && !canvasSize(step)) return "The image dimensions exceed the limit.";
  if ((tool===wordTool || tool.takes.some(p=>p.name==="prompt" && p.required)) && !promptOf(step).trim()) return "Describe the picture first.";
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

// Saved revisions can outlive a server upgrade. Interpret their stored error
// once so the explanation and offered action agree, even on older pictures.
export function stepProblem(error:string, kind?:ReturnType<typeof explainError>["kind"]) {
  if (!error) return {kind:"none", message:""};
  if (kind==="refused" || kind==="access" || /refused|review blocked|forbidden|permission|not allowed/i.test(error)) {
    return {kind:"blocked", message:/refused|review blocked/i.test(error) ?
      "The required safety check refused this result. It cannot be released." : "This change is not allowed under your rules."};
  }
  if (kind==="limit" || /spend_limit|spending limit|out of credits|insufficient credits/i.test(error))
    return {kind:"limit",message:"Check the spending limit or choose a local tool."};
  if (/reviewer_unavailable|reviewer failed|checker unavailable|needed (?:for|by the) safety review|safety review.*not installed/i.test(error))
    return {kind:"checker",message:"This computer needs the safety checker before it can finish the picture."};
  if (/model.*not installed|choose an available model/i.test(error))
    return {kind:"model",message:"Open Models to check what still needs to be installed."};
  if (/cancelled|canceled/i.test(error))
    return {kind:"stopped",message:"Stopped. Your edits and earlier results are still here."};
  if (/crop.*(?:larger|outside|bounds)/i.test(error))
    return {kind:"bounds",message:"The crop is larger than this photo. Choose a smaller area."};
  if (kind==="space" || /disk|no space|ENOSPC/i.test(error))
    return {kind:"space",message:"There is not enough space to finish the picture."};
  if (/memory|capacity|cuda|gpu/i.test(error))
    return {kind:"memory",message:"This model needs more memory. Pick a smaller one."};
  if (/denied/i.test(error)) return {kind:"blocked",message:"This change is not allowed under your rules."};
  if (/remote|other computer/i.test(error)) return {kind:"offline",message:"The other computer is offline."};
  if (kind==="connection" || /fetch|network|connect|offline|timeout/i.test(error))
    return {kind:"offline",message:"Check the connection. Keep this tab open until your changes are stored."};
  if (/base revision|changed since|changed in another window|conflict|stale revision/i.test(error))
    return {kind:"conflict",message:"The picture changed in another tab. Open it again before editing."};
  // Do not pass dependency traces or local paths through to a photo caption.
  return {kind:"other",message:/\/home\/|\/var\/|\/tmp\/|Traceback|[a-z]:\\/i.test(error) ? "Review in Activity" : explainError(error).message};
}

export function explainFailure(error:string) {
  return stepProblem(error).message;
}
