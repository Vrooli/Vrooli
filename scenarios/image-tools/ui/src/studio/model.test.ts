import { describe, expect, it } from "vitest";
import { toolById } from "../api/tools.generated";
import type { Step } from "../api/steps";
import { before, bestOrder, duplicate, errorText, explainFailure, missing, newStep, planWords, prepareCopy, previewRef, remove, toolName, updateSetting } from "./model";

describe("guidance before starting an edit",()=>{
  it.each([[20000,320],[16384,16384],[-1,256],[328.3,768]])("keeps %i by %i out of the drawing buffer",(width,height)=>{
    expect(missing({id:"m",tool:"text_to_image",params:{width,height,prompt:"Moon"}},false)).toBe("The image dimensions exceed the limit.");
  });
  it.each([
    ["retired", "Unavailable tool"],
    ["pose_generate", "Describe the picture first."],
    ["object_removal","Choose an area first."],
    ["mask_composite","Choose an area first."],
    ["face_swap","Choose a second photo."],
    ["adjust","Choose a photo first."],
  ])("explains an incomplete %s step", (tool,message)=>{
    expect(missing({id:"m",tool},false)).toBe(message);
  });
  it("accepts a wired input, earlier reference, caption or supplied overlay",()=>{
    const swap={id:"s",tool:"face_swap",input_ref:"base"};
    expect(missing({...swap,reference_ref:"image"},false)).toBe("");
    expect(missing({...swap,reference_step:"past"},true)).toBe("");
    const overlay={id:"o",tool:"overlay"};
    expect(missing(overlay,true)).toMatch(/Add words/);
    expect(missing({...overlay,params:{text:"title"}},true)).toBe("");
    expect(missing({...overlay,reference_step:"stamp"},true)).toBe("");
    expect(missing({...overlay,reference_ref:"file"},true)).toBe("");
  });
  it("keeps seed separate from model parameters and clears an explicit result when changed",()=>{
    const start=newStep(toolById.text_to_image!,{seed:42,prompt:"sun"});
    expect(start.seed).toBe(42);
    expect(start.params).not.toHaveProperty("seed");
    const next=updateSetting({...start,use_ref:"previous"},"seed","0");
    expect(next.seed).toBe(0);
    expect(next.use_ref).toBeUndefined();
    expect(next.params?.prompt).toBe("sun");
  });
  it("turns words into known actions and preserves an unfamiliar instruction verbatim",()=>{
    const plan=planWords("brighten, crop; set the scene in summer");
    expect(plan.map(step=>step.tool)).toEqual(["adjust","crop","edit_instruct"]);
    expect(plan[2]?.params?.prompt).toBe("set the scene in summer");
    expect(toolName({tool:"retired",id:"a"})).toBe("retired");
  });
});

it("resolves branch previews without leaking a result from the adjacent path",()=>{
  const plan:Step[]=[
    {id:"source",tool:"adjust",result_ref:"sun"},
    {id:"other",tool:"crop",result_ref:"cut"},
    {id:"branch",tool:"adjust",from:"source"},
    {id:"off",tool:"adjust",off:true,result_ref:"off"},
    {id:"fresh",tool:"crop",from:"original",reference_step:"original"},
  ];
  expect(before(plan,2,"photo")).toBe("sun");
  expect(previewRef(plan,3,"photo")).toBe("sun");
  expect(before(plan,4,"photo")).toBe("photo");
  expect(previewRef(plan,4,"photo")).toBe("photo");
  expect(before([{...plan[2]!,input_ref:"second"}],0,"photo")).toBe("second");
  expect(prepareCopy(plan)[4]).toMatchObject({from:"original",reference_step:"original"});
  expect(remove(plan,-1)).toBe(plan);
  expect(duplicate(plan,7)).toBe(plan);
  expect(bestOrder(plan)).toBe(plan);
  expect(bestOrder(plan.slice(0,2)).map(s=>s.id)).toEqual(["other","source"]);
});

it.each([
  ["permission denied",/your rules/], ["crop outside bounds",/smaller area/], ["ENOSPC",/enough space/],
  ["CUDA exhausted",/smaller one/], ["remote timed out",/other computer/],
  ["network failure",/Keep this tab open/], ["base revision mismatch",/another tab/],
  ["/tmp/private/file",/Activity/], ["Unrecognized font",/Unrecognized font/],
] as const)("explains %s without showing dependency traces",(issue,expected)=>{
  expect(explainFailure(errorText(issue))).toMatch(expected);
});

it("keeps descriptive prompts intact even when they mention tool names",()=>{
  const prompt="a bright blue car, warm light, crop fields in the distance";
  expect(planWords(prompt)).toMatchObject([{tool:"edit_instruct",params:{prompt}}]);
});
