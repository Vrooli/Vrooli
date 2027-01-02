import { renderWithProviders } from "../../test-utils";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
import { Inspection } from "./index";
import { JobComparison, useJobComparison } from "./jobComparison";

beforeEach(async () => {
  requestPaths.length = 0;
  await setLocale("en");
});

afterEach(() => vi.unstubAllGlobals());

function mockFetch(
  reply: (
    path: string,
    body: Record<string, unknown>,
  ) => Record<string, unknown> | Error,
) {
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const rawUrl =
      typeof input === "string"
        ? input
        : input instanceof URL
          ? input.href
          : input.url;
    const path = new URL(rawUrl, "http://localhost").pathname;
    if (typeof init?.body !== "string")
      throw new Error("expected JSON request body");
    const body = JSON.parse(init.body) as Record<string, unknown>;
    requestPaths.push(path);
    const result = reply(path, body);
    if (result instanceof Error) return Promise.reject(result);
    return Promise.resolve(Response.json(result));
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

const requestPaths: string[] = [];
const findingDetail = "Add a concrete example.";
const analysisLimitation = "Detector output is not proof of authorship.";
const parsedResume = {
  name: "Morgan Lee",
  dates: ["2020–2024"],
  phone: "+1 555 010 1234",
  warnings: ["Check dates"],
  email: "morgan@example.com",
  sections: ["experience"],
  skills: ["go"],
  limitations: ["Heuristic parse."],
};
const matchLimitation = "Keyword overlap only.";
const analyzeResult = {
  providers: [{ name: "pangram", available: true }],
  readerText: "Draft text",
  wordCount: 2,
  readability: "Plain text view",
  findings: [
    {
      id: "specific",
      label: "Specificity",
      detail: findingDetail,
      severity: "suggestion",
    },
  ],
  detectors: [
    {
      name: "pangram",
      status: "complete",
      summary: "Pangram result",
      detail: "AI segments 12.0%",
    },
  ],
  limitations: [analysisLimitation],
};

describe("Inspection", () => {
  it("shows the reader view, renders analysis branches, and requires fresh consent per scan", async () => {
    const consents: boolean[] = [];
    let scans = 0;
    const fetchMock = mockFetch((path, body) => {
      expect(path).toContain("/api/v1/inspection/analyze");
      consents.push(body.consentExternal === true);
      scans += 1;
      return scans === 1
        ? analyzeResult
        : {
            ...analyzeResult,
            findings: [],
            detectors: [{ name: "local-signals", status: "complete" }],
            limitations: [],
          };
    });
    renderWithProviders(<Inspection text="Draft text" situation="email" />);

    expect(screen.getByText(en.workspace.inspectionAvailable)).toBeVisible();
    expect(screen.getByText(en.workspace.sendThisTextToConfiguredExternalDetectors)).toBeVisible();
    expect(fetchMock).not.toHaveBeenCalled();
    expect(screen.getByLabelText(en.workspace.readerView)).toHaveTextContent(
      "Draft text",
    );
    fireEvent.click(
      screen.getByRole("button", { name: /Inspect recipient view/ }),
    );
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1));
    expect(consents[0]).toBe(false);
    expect(screen.getByRole("checkbox")).not.toBeChecked();
    expect(screen.getByText(en.workspace.reviewNotes)).toBeInTheDocument();
    expect(
      screen.getByText((content) => content === findingDetail),
    ).toBeInTheDocument();
    expect(screen.getByText(/Pangram result/)).toBeInTheDocument();
    expect(
      screen.getByText((content) => content === analysisLimitation),
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole("checkbox"));
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.sendToSelected }),
    );
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    expect(consents[1]).toBe(true);
    expect(
      JSON.parse(fetchMock.mock.calls[1]?.[1]?.body as string),
    ).toMatchObject({ detectors: ["pangram"] });
    expect(screen.getByRole("checkbox")).not.toBeChecked();
    expect(
      screen.getByText(en.workspace.noLocalReviewNotes),
    ).toBeInTheDocument();
    expect(screen.getByText(/local-signals/)).toBeInTheDocument();
  });

  it("explains when no external detectors are configured", async () => {
    mockFetch(() => ({ ...analyzeResult, providers: [] }));
    renderWithProviders(<Inspection text="Draft text" situation="email" />);
    fireEvent.click(screen.getByRole("button", { name: en.workspace.inspectRecipient }));
    expect(await screen.findByText(en.workspace.inspectionNoProviders)).toBeVisible();
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(screen.getByText(en.workspace.reviewNotes)).toBeVisible();
  });

  it("parses resume signals and matches keywords against a job description", async () => {
    mockFetch((path) => {
      if (path.endsWith("/resume/parse")) {
        return parsedResume;
      }
      if (path.endsWith("/resume/match")) {
        return {
          score: 50,
          evidence: [{ line: 3, text: "Built an API in Go", terms: ["go"] }],
          matched: ["go"],
          missing: ["react"],
          limitations: [matchLimitation],
        };
      }
      throw new Error(`Unexpected endpoint: ${path}`);
    });
    renderWithProviders(
      <Inspection
        text="Morgan Lee\nExperience\nGo engineer"
        situation="resume"
      />,
    );
    const parseButton = screen.getByRole("button", {
      name: en.workspace.parseResumeText,
    });
    const matchButton = screen.getByRole("button", {
      name: en.workspace.compareWithJob,
    });
    expect(matchButton).toBeDisabled();

    fireEvent.click(parseButton);
    expect(
      await screen.findByText(
        (content) =>
          content.includes(parsedResume.name) &&
          content.includes(parsedResume.email),
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByText((content) =>
        content.includes(parsedResume.sections[0] ?? ""),
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByText((content) => content === parsedResume.limitations[0]),
    ).toBeInTheDocument();
    expect(requestPaths[0]).toContain("/api/v1/inspection/resume/parse");

    fireEvent.change(screen.getByLabelText(en.workspace.jobDescription), {
      target: { value: "Go and React engineer" },
    });
    expect(matchButton).toBeEnabled();
    fireEvent.click(matchButton);
    expect(await screen.findByText(/50%/)).toBeInTheDocument();
    expect(screen.getByText(new RegExp(`${en.workspace.recognizedJobSkillsMentioned} 50%`))).toBeVisible();
    expect(
      screen.getByText(
        (content, element) =>
          element?.tagName === "P" && content.startsWith(en.workspace.matched),
      ),
    ).toHaveTextContent("go");
    expect(
      screen.getByText((content) => content === matchLimitation),
    ).toBeInTheDocument();
    expect(requestPaths[1]).toContain("/api/v1/inspection/resume/match");
    fireEvent.click(screen.getByText(en.workspace.matchLines));
    expect(screen.getByText(/Built an API/)).toBeVisible();
    expect(screen.getByText(/2020–2024/)).toBeVisible();
    expect(screen.getByText(/Check dates/)).toBeVisible();
    fireEvent.change(screen.getByLabelText(en.workspace.jobDescription), {
      target: { value: "New role" },
    });
    expect(screen.queryByText(/50%/)).toBeNull();
  });

  it("shows failures from analysis and both resume operations", async () => {
    const fetchMock = mockFetch(
      (path) => new Error(`Unavailable: ${path.split("/").at(-1)}`),
    );
    renderWithProviders(<Inspection text="Resume draft" situation="resume" />);
    fireEvent.click(
      screen.getByRole("button", { name: /Inspect recipient view/ }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Unavailable: analyze",
    );

    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.parseResumeText }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Unavailable: parse",
    );

    fireEvent.change(screen.getByLabelText(en.workspace.jobDescription), {
      target: { value: "Engineer" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.compareWithJob }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Unavailable: match",
    );
    expect(fetchMock).toHaveBeenCalledTimes(3);
  });

  it("disables inspection and resume actions for empty text", () => {
    renderWithProviders(<Inspection text="  " situation="email" />);
    expect(
      screen.getByRole("button", { name: /Inspect recipient view/ }),
    ).toBeDisabled();
    fireEvent.click(screen.getByText(en.workspace.resumeParsingAndJobMatch));
    const details = screen
      .getByText(en.workspace.resumeParsingAndJobMatch)
      .closest("details");
    expect(details).not.toBeNull();
    expect(
      within(details as HTMLElement).getByRole("button", {
        name: en.workspace.parseResumeText,
      }),
    ).toBeDisabled();
    expect(
      within(details as HTMLElement).getByRole("button", {
        name: en.workspace.compareWithJob,
      }),
    ).toBeDisabled();
  });
});

it("debounces edits, ignores stale responses, and automatically parses resumes without external consent", async () => {
  vi.useFakeTimers();
  const pending: { text: string; path: string; resolve: (response: Response) => void }[] = [];
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const path = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    const body = JSON.parse(init?.body as string) as Record<string, unknown>;
    if (path.includes("/analyze")) {
      expect(body.consentExternal).toBe(false);
      expect(body.detectors).toEqual([]);
    }
    return new Promise<Response>((resolve) => pending.push({ text: String(body.text), path, resolve }));
  });
  vi.stubGlobal("fetch", fetchMock);
  try {
    const { rerender, unmount } = renderWithProviders(<Inspection text="First" situation="resume" />);
    act(() => { vi.advanceTimersByTime(400); });
    expect(pending).toHaveLength(2);
    rerender(<Inspection text="Intermediate" situation="resume" />);
    act(() => { vi.advanceTimersByTime(200); });
    rerender(<Inspection text="Final" situation="resume" />);
    act(() => { vi.advanceTimersByTime(400); });
    expect(pending.map((p) => p.text)).toEqual(["First", "First", "Final", "Final"]);
    await act(async () => {
      for (const request of pending.filter((p) => p.text === "Final"))
        request.resolve(Response.json(request.path.includes("/parse") ? { ...parsedResume, name: "Final Person" } : { ...analyzeResult, wordCount: 42 }));
      await Promise.resolve();
    });
    expect(screen.getByText(/Final Person/)).toBeVisible();
    expect(screen.getByText(/42 words/)).toBeVisible();
    await act(async () => {
      for (const request of pending.filter((p) => p.text === "First"))
        request.resolve(Response.json(request.path.includes("/parse") ? parsedResume : analyzeResult));
      await Promise.resolve();
    });
    expect(screen.getByText(/Final Person/)).toBeVisible();
    expect(screen.getByText(/42 words/)).toBeVisible();
    unmount();
  } finally {
    vi.useRealTimers();
  }
});

it("checks a pending Pangram task without sending text and preserves the task on errors and success", async () => {
  let attempts = 0;
  const fetchMock = mockFetch((path, body) => {
    if (path.endsWith("/pangram/task")) {
      expect(body).toEqual({ taskId: "task-123" });
      if (++attempts === 1) return new Error("Lookup unavailable");
      return { name: "pangram", status: "complete", summary: "Scan complete" };
    }
    return { ...analyzeResult, detectors: [{ name: "pangram", status: "pending", taskId: "task-123" }] };
  });
  renderWithProviders(<Inspection text="Private draft" situation="email" />);
  fireEvent.click(await screen.findByRole("button", { name: /Check scan result/ }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Lookup unavailable");
  expect(screen.getByText(/task-123/)).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: /Check scan result/ }));
  expect(await screen.findByText(/Scan complete/)).toBeVisible();
  expect(screen.getByText(/task-123/)).toBeVisible();
  expect(screen.queryByRole("button", { name: /Check scan result/ })).toBeNull();
  expect(fetchMock).toHaveBeenCalledTimes(3);
});

it("allows retry when a Pangram task reports an error", async () => {
  const summary = "Recovered";
  mockFetch((path) => path.endsWith("/pangram/task")
    ? { name: "pangram", status: "complete", summary }
    : { ...analyzeResult, detectors: [{ name: "pangram", status: "error", taskId: "task-123" }] });
  renderWithProviders(<Inspection text="Draft" situation="email" />);
  fireEvent.click(await screen.findByRole("button", { name: /Check scan result/ }));
  expect(await screen.findByText(summary)).toBeVisible();
});

it("automatically compares a supplied job and ignores results from older edits", async () => {
  vi.useFakeTimers();
  const pending: { job: string; resolve: (response: Response) => void }[] = [];
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const path = input instanceof Request ? input.url : input.toString();
    const body = JSON.parse(init?.body as string) as Record<string, unknown>;
    if (path.includes("/resume/match"))
      return new Promise<Response>((resolve) => pending.push({ job: String(body.job), resolve }));
    if (path.includes("/analyze")) {
      expect(body.consentExternal).toBe(false);
      expect(body.detectors).toEqual([]);
      return Promise.resolve(Response.json(analyzeResult));
    }
    return Promise.resolve(Response.json(parsedResume));
  });
  vi.stubGlobal("fetch", fetchMock);
  function Review() {
    const job = useJobComparison({ id: "job-1", title: "Engineer", company: "Acme", description: "Go" });
    return <JobComparison.Provider value={job}><Inspection text="Go developer" situation="resume" /></JobComparison.Provider>;
  }
  try {
    const { unmount } = renderWithProviders(<Review />);
    act(() => { vi.advanceTimersByTime(400); });
    expect(pending.map((p) => p.job)).toEqual(["Go"]);
    fireEvent.change(screen.getByLabelText(en.workspace.jobDescription), { target: { value: "React" } });
    act(() => { vi.advanceTimersByTime(400); });
    expect(pending.map((p) => p.job)).toEqual(["Go", "React"]);
    const match = (score: number) => Response.json({ score, matched: ["react"], missing: [], limitations: [] });
    await act(async () => { pending[1]?.resolve(match(75)); await Promise.resolve(); });
    expect(screen.getByText(/75%/)).toBeVisible();
    await act(async () => { pending[0]?.resolve(match(25)); await Promise.resolve(); });
    expect(screen.queryByText(/25%/)).toBeNull();
    expect(screen.getByText(/75%/)).toBeVisible();
    fireEvent.change(screen.getByLabelText(en.workspace.jobDescription), { target: { value: "" } });
    expect(screen.queryByText(/75%/)).toBeNull();
    act(() => { vi.advanceTimersByTime(400); });
    expect(pending).toHaveLength(2);
    unmount();
  } finally {
    vi.useRealTimers();
  }
});

it("shows an unknown score when no job skills are recognized", async () => {
  mockFetch((path) => path.endsWith("/resume/match")
    ? { score: 0, matched: [], missing: [], limitations: [] }
    : path.endsWith("/resume/parse") ? parsedResume : analyzeResult);
  renderWithProviders(<Inspection text="A resume" situation="resume" />);
  fireEvent.change(screen.getByLabelText(en.workspace.jobDescription), { target: { value: "A vague role" } });
  expect(await screen.findByText(new RegExp(`${en.workspace.recognizedJobSkillsMentioned} unknown`))).toBeVisible();
  expect(screen.getByText(en.workspace.noRecognizedJobSkills)).toBeVisible();
  expect(screen.queryByRole("heading", { name: /recognized job skills.*0%/i })).toBeNull();
});

it("reviews a local file without replacing the original draft or transferring detector consent", async () => {
  const upload = vi
    .fn()
    .mockResolvedValueOnce(Response.json(analyzeResult))
    .mockResolvedValueOnce(
      Response.json({
        text: "PDF body",
        readingDifference: {
          reader: "Designer Works 2023",
          layout: "Designer 2023 Works",
        },
      }),
    )
    .mockResolvedValueOnce(new Response("Scanned document", { status: 422 }));
  vi.stubGlobal("fetch", upload);
  renderWithProviders(<Inspection text="Original draft" situation="resume" />);
  fireEvent.click(
    screen.getByRole("button", { name: en.workspace.inspectRecipient }),
  );
  const toggle = await screen.findByRole("checkbox");
  fireEvent.click(toggle);
  const uploadInput = screen.getByLabelText(en.workspace.inspectFile);
  const select = () =>
    fireEvent.change(uploadInput, {
      target: { files: [new File(["synthetic"], "sample.pdf")] },
    });
  select();
  expect(await screen.findByText(/PDF body/)).toBeVisible();
  expect(screen.getByText(en.workspace.readingDifference)).toBeVisible();
  expect(screen.getByText(/Designer 2023 Works/)).toBeVisible();
  expect(screen.queryByRole("checkbox")).toBeNull();
  expect(upload.mock.calls[1]?.[0]).toContain("/formats/import?view=reader");
  fireEvent.click(screen.getByText(en.workspace.returnDraft));
  expect(screen.getByText(/Original draft/)).toBeVisible();
  expect(screen.queryByText(en.workspace.readingDifference)).toBeNull();
  select();
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Scanned document",
  );
  expect(screen.getByText(/Original draft/)).toBeVisible();
});

it("drops prior results and provider consent on draft changes", async () => {
  mockFetch(() => ({
    ...analyzeResult,
    providers: [
      { name: "one", available: true },
      { name: "two", available: false },
    ],
  }));
  const { rerender } = renderWithProviders(
    <Inspection text="First" situation="email" />,
  );
  fireEvent.click(
    screen.getByRole("button", { name: en.workspace.inspectRecipient }),
  );
  const choices = await screen.findAllByRole("checkbox");
  expect(choices[1]).toBeDisabled();
  fireEvent.click(choices[0] as HTMLElement);
  expect(
    screen.getByRole("button", { name: en.workspace.sendToSelected }),
  ).toBeInTheDocument();
  rerender(<Inspection text="Second" situation="email" />);
  expect(screen.queryByRole("checkbox")).toBeNull();
  expect(screen.queryByText(en.workspace.reviewNotes)).toBeNull();
  expect(
    screen.getByRole("button", { name: en.workspace.inspectRecipient }),
  ).toBeInTheDocument();
});

it("reviews only visible draft wording and excludes hyperlink destinations", async () => {
  const requests: Record<string, unknown>[] = [];
  mockFetch((_path, body) => {
    requests.push(body);
    return analyzeResult;
  });
  const draft =
    "# Work\n• **Designed** [checkout](https://example.org/private?ref=project)\n| Design | 2025 |";
  renderWithProviders(<Inspection text={draft} situation="resume" />);
  const visible = "Work\n• Designed checkout\nDesign\t2025";
  expect(screen.getByLabelText(en.workspace.readerView).textContent).toBe(
    visible,
  );
  fireEvent.click(
    screen.getByRole("button", { name: en.workspace.inspectRecipient }),
  );
  fireEvent.click(await screen.findByRole("checkbox"));
  fireEvent.click(
    screen.getByRole("button", { name: en.workspace.sendToSelected }),
  );
  await waitFor(() => expect(requests).toHaveLength(2));
  expect(requests.map((body) => body.text)).toEqual([visible, visible]);
});
