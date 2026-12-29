import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE, decodeApiError, uploadFile } from "../../api/client";

export type InspectionFinding = {
  id: string;
  label: string;
  detail: string;
  severity: string;
  line?: number;
  evidence?: string;
};
export type InspectionDetector = {
  name: string;
  status: string;
  summary?: string;
  detail?: string;
  taskId?: string;
};
export type InspectionResult = {
  citationChecks?: {
    offset: number;
    text: string;
    citations?: number[];
    reason: string;
  }[];
  readerText: string;
  wordCount: number;
  readability: string;
  findings: InspectionFinding[];
  detectors: InspectionDetector[];
  providers?: { name: string; available: boolean }[];
  limitations: string[];
};
export type ResumeParse = {
  name?: string;
  email?: string;
  phone?: string;
  dates?: string[];
  warnings?: string[];
  sections: string[];
  skills: string[];
  limitations: string[];
};
export type ResumeMatch = {
  score: number;
  evidence?: { line: number; text: string; terms: string[] }[];
  matched: string[];
  missing: string[];
  limitations: string[];
};

async function post<T>(path: string, body: unknown): Promise<T> {
  const response = await fetch(buildApiUrl(path, { baseUrl: API_BASE }), {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!response.ok) throw await decodeApiError(response);
  return (await response.json()) as T;
}

export const inspectionApi = {
  analyze: (
    text: string,
    situation: string,
    detectors: string[],
    source?: string,
  ) =>
    post<InspectionResult>("/api/v1/inspection/analyze", {
      text,
      situation,
      source,
      consentExternal: detectors.length > 0,
      detectors,
    }),
  parseResume: (text: string) =>
    post<ResumeParse>("/api/v1/inspection/resume/parse", { text }),
  matchResume: (resume: string, job: string) =>
    post<ResumeMatch>("/api/v1/inspection/resume/match", { resume, job }),
  checkPangramTask: (taskId: string) =>
    post<InspectionDetector>("/api/v1/inspection/pangram/task", { taskId }),
};

export type ReaderDocument = {
  text: string;
  header?: string;
  footer?: string;
  draftComparison?:
    | { matches: true }
    | { matches: false; position: number; draft?: string; reader?: string };
  readingDifference?: { reader: string; layout: string };
};
export async function readerText(file: File, draft?: string) {
  const form = new FormData();
  if (draft !== undefined) form.append("draft", draft);
  form.append("file", file);
  const response = await uploadFile("/formats/import?view=reader", form);
  if (!response.ok) throw new Error(await response.text());
  return (await response.json()) as ReaderDocument;
}
