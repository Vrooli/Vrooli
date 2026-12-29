import { expect, it } from "vitest";
import { cardTools, planWords } from "./model";
import { findTools } from "./toolSearch";

it.each([
  ["unblur","deblur"],["remove blur","deblur"],["remove background","background_removal"],
  ["face-swap","face_swap"],["swap faces","face_swap"],["sharpen face","face_restore"],
])("resolves %s consistently from the shelf and a plan", (query,id)=>{
  const result=findTools(cardTools,query);
  expect(result.matches[0]?.id).toBe(id);
  expect(result.direct?.id).toBe(id);
  expect(planWords(query)[0]?.tool).toBe(id);
});

it("keeps ambiguous searches advisory and recognizes translated names",()=>{
  expect(findTools(cardTools,"face").direct).toBeUndefined();
  expect(findTools(cardTools,"face").matches.length).toBeGreaterThan(1);
  expect(findTools(cardTools,"顔を交換",text=>text==="Swap a face" ? "顔を交換" : text).direct?.id).toBe("face_swap");
});
