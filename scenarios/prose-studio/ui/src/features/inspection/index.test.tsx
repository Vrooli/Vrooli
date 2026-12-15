import { renderWithProviders } from "../../test-utils";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
import { Inspection } from "./index";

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
    fireEvent.click(screen.getByText(en.workspace.resumeParsingAndJobMatch));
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

    fireEvent.click(screen.getByText(en.workspace.resumeParsingAndJobMatch));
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
