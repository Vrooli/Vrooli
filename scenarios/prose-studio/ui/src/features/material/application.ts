import { studioApi, type Run } from "../../api/studio";
import { jobsApi, type Opening } from "../../api/jobs";

export type Application = {
  situation: "resume" | "cover-letter";
  opening?: Opening;
  snapshot?: { id: string; material: NonNullable<Run["material"]> };
  text: string;
  factIds: string[];
};

// Resolve saved records locally. Only the record ID belongs in a link.
// Missing references must not silently turn into an untargeted application.
export async function loadApplication({
  params: { situation, source, id },
}: {
  params: Record<string, string | undefined>;
}): Promise<Application> {
  if (
    !id ||
    (situation !== "resume" && situation !== "cover-letter") ||
    (source !== "opening" && source !== "draft" && source !== "run")
  )
    throw new Error("Unknown application link");
  if (source === "run") {
    const run = await studioApi.run(id);
    if (
      run.id !== id ||
      run.status !== "done" ||
      !run.drafts?.length ||
      !run.material?.opening
    )
      throw new Error("Missing saved job material");
    return {
      situation,
      opening: run.material.opening,
      text: "",
      factIds: [],
      snapshot: { id, material: run.material },
    };
  }
  let openingId: string | undefined = id;
  let text = "";
  let factIds: string[] = [];
  if (source === "draft") {
    const saved =
      situation === "resume"
        ? (await jobsApi.resumes()).resumes
        : (await jobsApi.letters()).cover_letters;
    const draft = saved.find((item) => item.id === id);
    if (!draft) throw new Error("Missing application draft");
    openingId = draft.opening_id;
    text = draft.content;
    factIds = draft.fact_ids ?? [];
  }
  const opening = openingId
    ? (await jobsApi.openings()).openings.find((item) => item.id === openingId)
    : undefined;
  if (openingId && !opening) throw new Error("Missing job opening");
  return { situation, opening, text, factIds };
}
