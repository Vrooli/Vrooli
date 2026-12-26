import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import { renderWithProviders } from "../../test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { setLocale } from "../../i18n";
import { FIXTURE_TIMEOUT_MS, FixtureFrame } from "./FixtureFrame";

import { workbenchColor } from "../color-data";

function renderFrame(onStatus = vi.fn(), onRetry?: () => void) {
  const view = renderWithProviders(
    <FixtureFrame
      assetId="asset-1"
      storyId="default"
      version="1.0.0"
      title="Specimen"
      onStatus={onStatus}
      onRetry={onRetry}
    />,
  );
  return { onStatus, view };
}

function jsonResponse(body: string, status: number): Response {
  return new Response(body, { status });
}

async function flushProbe() {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

beforeEach(async () => {
  // The suite runs in cimode (keys, not copy). This file asserts the failure
  // sentence a person would actually read, so it opts into English.
  await setLocale("en");
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("FixtureFrame failure path", () => {
  it("reports an HTTP failure instead of spinning", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("not found", 404)));
    const onStatus = renderFrame().onStatus;

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("HTTP 404");
    expect(onStatus).toHaveBeenCalledWith("error", expect.stringContaining("404"));
  });

  it("reports an unreachable harness", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new Error("connection refused")));
    renderFrame();

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("connection refused");
  });

  it("fails when the harness loads but never answers", async () => {
    vi.useFakeTimers();
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("<html></html>", 200)));
    const onStatus = renderFrame().onStatus;

    await flushProbe();

    act(() => {
      vi.advanceTimersByTime(FIXTURE_TIMEOUT_MS + 50);
    });

    expect(screen.getByRole("alert")).toHaveTextContent(
      `within ${FIXTURE_TIMEOUT_MS / 1000} seconds`,
    );
    expect(onStatus).toHaveBeenCalledWith("error", expect.stringContaining("did not answer"));
    expect(onStatus).not.toHaveBeenCalledWith("ready", undefined);
  });

  it("reports an iframe error event and offers a retry", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("<html></html>", 200)));
    const onRetry = vi.fn();
    const { onStatus } = renderFrame(vi.fn(), onRetry);

    const frame = await screen.findByTestId("fixture-iframe");
    fireEvent.error(frame);

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("could not be mounted");
    expect(onStatus).toHaveBeenCalledWith("error", expect.stringContaining("could not be mounted"));

    fireEvent.click(screen.getByTestId("fixture-retry"));
    expect(onRetry).toHaveBeenCalledTimes(1);
  });

  it("becomes ready when the harness posts preview-ready", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("<html></html>", 200)));
    const { onStatus } = renderFrame();

    const frame = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    const source = frame.contentWindow;
    expect(source).not.toBeNull();

    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: { type: "preview-ready", id: "asset-1", story: "default", version: "1.0.0" },
          source,
        }),
      );
    });

    expect(onStatus).toHaveBeenCalledWith("ready", undefined);
    expect(frame).toHaveClass("is-active");
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("asks the harness to remeasure after the page theme is applied", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("<html></html>", 200)));
    renderWithProviders(
      <FixtureFrame
        assetId="asset-1"
        storyId="default"
        version="1.0.0"
        title="Specimen"
        theme={{
          id: "template:page",
          tokens: { "--color-background": workbenchColor("hex_101010") },
          resolved: "dark",
        }}
        onStatus={vi.fn()}
      />,
    );

    const frame = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    const postMessage = vi.spyOn(frame.contentWindow!, "postMessage");
    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: { type: "preview-ready", id: "asset-1", story: "default", version: "1.0.0" },
          source: frame.contentWindow,
        }),
      );
    });

    expect(postMessage).toHaveBeenCalledWith(
      expect.objectContaining({
        type: "rcl-preview-measure",
        componentId: "asset-1",
        story: "default",
        version: "1.0.0",
      }),
      "*",
    );
  });

  it("sends a scoped prop override and reports the harness schema rejection", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("<html></html>", 200)));
    const onStatus = vi.fn();
    renderWithProviders(
      <FixtureFrame
        assetId="asset-1"
        storyId="default"
        version="1.0.0"
        override={{ label: 3 }}
        title="Specimen"
        onStatus={onStatus}
      />,
    );

    const frame = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    const postMessage = vi.spyOn(frame.contentWindow!, "postMessage");
    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: { type: "preview-ready", id: "asset-1", story: "default", version: "1.0.0" },
          source: frame.contentWindow,
        }),
      );
    });

    expect(postMessage).toHaveBeenCalledWith(
      expect.objectContaining({
        type: "rcl-preview-props-override",
        componentId: "asset-1",
        story: "default",
        version: "1.0.0",
        props: { label: 3 },
      }),
      "*",
    );

    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: { type: "rcl-preview-props-applied", id: "asset-1" },
          source: frame.contentWindow,
        }),
      );
    });
    expect(frame).toHaveClass("is-active");

    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: {
            type: "rcl-preview-props-error",
            id: "asset-1",
            message: "label: Must be text.",
          },
          source: frame.contentWindow,
        }),
      );
    });

    expect(await screen.findByRole("alert")).toHaveTextContent("label: Must be text.");
    expect(frame).toHaveClass("is-active");
    expect(frame.closest("[data-fixture-frame]")).toHaveAttribute("data-fixture-status", "error");
    expect(onStatus).toHaveBeenCalledWith("error", "label: Must be text.");
  });

  it("ignores a ready message that came from another frame", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("<html></html>", 200)));
    const { onStatus } = renderFrame();

    await screen.findByTestId("fixture-iframe");
    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: { type: "preview-ready", id: "asset-1" },
          source: window,
        }),
      );
    });

    expect(onStatus).not.toHaveBeenCalledWith("ready", undefined);
  });

  it("clears the readiness timeout on unmount", async () => {
    vi.useFakeTimers();
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("<html></html>", 200)));
    const onStatus = vi.fn();
    const { view } = renderFrame(onStatus);

    await flushProbe();
    expect(screen.getByTestId("fixture-iframe")).toBeInTheDocument();

    view.unmount();
    act(() => {
      vi.advanceTimersByTime(FIXTURE_TIMEOUT_MS * 2);
    });

    expect(onStatus).not.toHaveBeenCalledWith("error", expect.anything());
    expect(onStatus).not.toHaveBeenCalledWith("ready", expect.anything());
  });

  it("clears the readiness timeout once the harness is ready", async () => {
    vi.useFakeTimers();
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("<html></html>", 200)));
    const onStatus = vi.fn();
    renderFrame(onStatus);

    await flushProbe();
    const frame = screen.getByTestId<HTMLIFrameElement>("fixture-iframe");
    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: { type: "preview-ready", id: "asset-1" },
          source: frame.contentWindow,
        }),
      );
    });
    act(() => {
      vi.advanceTimersByTime(FIXTURE_TIMEOUT_MS * 2);
    });

    expect(onStatus).not.toHaveBeenCalledWith("error", expect.anything());
  });

  it("keeps the last ready specimen on a failed saved-source reload and recovers atomically", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce(jsonResponse("<html>initial</html>", 200))
        .mockResolvedValueOnce(jsonResponse("not found", 404))
        .mockResolvedValueOnce(jsonResponse("<html>recovered</html>", 200)),
    );
    const props = {
      assetId: "asset-1",
      storyId: "default",
      version: "1.0.0",
      title: "Specimen",
      onStatus: vi.fn(),
    };
    function RevisionHarness() {
      const [sourceRevision, setSourceRevision] = useState("Button.tsx:sha-initial");
      return (
        <>
          <button type="button" onClick={() => setSourceRevision("Button.tsx:sha-failed")}>
            Trigger failed reload
          </button>
          <button type="button" onClick={() => setSourceRevision("Button.tsx:sha-recovered")}>
            Recover reload
          </button>
          <FixtureFrame {...props} sourceRevision={sourceRevision} />
        </>
      );
    }
    renderWithProviders(<RevisionHarness />);

    const initial = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    const initialURL = initial.src;
    const initialSource = initial.contentWindow;
    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: { type: "preview-ready", id: "asset-1", story: "default", version: "1.0.0" },
          source: initialSource,
        }),
      );
    });
    await waitFor(() => expect(initial).toHaveClass("is-active"));

    fireEvent.click(screen.getByRole("button", { name: /Trigger failed reload/ }));
    expect(await screen.findByRole("alert")).toHaveTextContent("HTTP 404");
    const preserved = screen.getByTestId<HTMLIFrameElement>("fixture-active-iframe");
    expect(preserved.src).toBe(initialURL);
    expect(preserved).toHaveClass("is-active");
    expect(screen.queryByTestId("fixture-iframe")).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /Recover reload/ }));
    const candidate = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    const recoveredSource = candidate.contentWindow;
    expect(new URL(candidate.src).searchParams.get("v")).toContain("sha-recovered");
    expect(screen.getByTestId("fixture-active-iframe")).toHaveClass("is-active");
    expect(candidate).not.toHaveClass("is-active");

    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: { type: "preview-ready", id: "asset-1", story: "default", version: "1.0.0" },
          source: recoveredSource,
        }),
      );
    });

    await waitFor(() => expect(candidate).toHaveClass("is-active"));
    expect(screen.queryByTestId("fixture-active-iframe")).not.toBeInTheDocument();
  });
});

describe("FixtureFrame measurement", () => {
  it("reports painted bounds from the story result", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("<html></html>", 200)));
    const onMeasure = vi.fn();
    renderWithProviders(
      <FixtureFrame
        assetId="asset-1"
        storyId="default"
        version="1.0.0"
        title="Specimen"
        onStatus={vi.fn()}
        onMeasure={onMeasure}
      />,
    );

    const frame = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: {
            type: "rcl-story-result",
            id: "asset-1",
            story: "default",
            version: "1.0.0",
            paintedNodes: 4,
            renderedX: 12,
            renderedY: 8,
            renderedWidth: 40,
            renderedHeight: 40,
          },
          source: frame.contentWindow,
        }),
      );
    });

    expect(onMeasure).toHaveBeenCalledWith({ x: 12, y: 8, width: 40, height: 40 });
  });

  it("uses an explicit harness viewport for both the shell and iframe", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("<html></html>", 200)));
    renderWithProviders(
      <FixtureFrame
        assetId="asset-1"
        storyId="default"
        version="1.0.0"
        title="Specimen"
        onStatus={vi.fn()}
        frameWidth={360}
        frameHeight={1200}
      />,
    );

    const frame = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    expect(frame.style.width).toBe("360px");
    expect(frame.style.height).toBe("1200px");
    const frameWrapper = frame.closest<HTMLElement>("[data-fixture-frame]");
    expect(frameWrapper?.style.width).toBe("360px");
    expect(frameWrapper?.style.height).toBe("1200px");
  });
});

describe("FixtureFrame fixture checks", () => {
  const fixtureChecks = {
    schema: "rcl-fixture-checks/v2",
    reading: "natural",
    subject: { width: 40, height: 40 },
    typography: null,
    checks: [
      { id: "size", verdict: "pass", value: { width: 40, height: 40 } },
      { id: "touch", verdict: "warn", value: { small: 1, total: 1, min: 40 } },
    ],
  };

  async function mountFrame() {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("<html></html>", 200)));
    const onChecks = vi.fn();
    renderWithProviders(
      <FixtureFrame
        assetId="asset-1"
        storyId="default"
        version="1.0.0"
        title="Specimen"
        onStatus={vi.fn()}
        onChecks={onChecks}
      />,
    );
    const frame = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    const post = (type: string, extra: Record<string, unknown>) =>
      act(() => {
        window.dispatchEvent(
          new MessageEvent("message", {
            data: {
              type,
              id: "asset-1",
              story: "default",
              version: "1.0.0",
              paintedNodes: 4,
              renderedX: 0,
              renderedY: 0,
              renderedWidth: 40,
              renderedHeight: 40,
              ...extra,
            },
            source: frame.contentWindow,
          }),
        );
      });
    return { onChecks, post };
  }

  it("forwards the parsed harness verdicts with the story result", async () => {
    const { onChecks, post } = await mountFrame();
    post("rcl-story-result", { fixtureChecks });

    expect(onChecks).toHaveBeenCalledOnce();
    expect(onChecks.mock.calls[0]?.[0]).toMatchObject({
      subject: { width: 40, height: 40 },
      checks: [
        { id: "size", verdict: "pass" },
        { id: "touch", verdict: "warn" },
      ],
    });
  });

  it("refreshes the verdicts after the harness remeasures a prop or theme change", async () => {
    const { onChecks, post } = await mountFrame();
    post("rcl-story-measure", {
      fixtureChecks: {
        ...fixtureChecks,
        checks: [{ id: "touch", verdict: "pass", value: { small: 0, total: 1, min: 44 } }],
      },
    });

    expect(onChecks.mock.calls[0]?.[0]?.checks).toEqual([
      { id: "touch", verdict: "pass", reason: "", value: { small: 0, total: 1, min: 44 } },
    ]);
  });

  it("reports an unreadable or unknown-schema payload as unmeasured (null), never a pass", async () => {
    const { onChecks, post } = await mountFrame();
    post("rcl-story-result", {
      fixtureChecks: { ...fixtureChecks, schema: "rcl-fixture-checks/v9" },
    });
    post("rcl-story-result", {});

    expect(onChecks).toHaveBeenNthCalledWith(1, null);
    expect(onChecks).toHaveBeenNthCalledWith(2, null);
  });

  it("no longer reads the legacy probe", async () => {
    const { onChecks, post } = await mountFrame();
    post("rcl-story-result", {
      probe: { measured: true, targets: { total: 1, small: 0 }, typography: null },
    });
    expect(onChecks).toHaveBeenCalledWith(null);
  });
});

describe("FixtureFrame harness environment", () => {
  type Env = { direction: "ltr" | "rtl"; reduceMotion: boolean; textScale: 1 | 1.5 | 2 };
  const LIVE: Env = { direction: "ltr", reduceMotion: false, textScale: 1 };

  const frameParams = async (environment?: Env) => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("<html></html>", 200)));
    renderWithProviders(
      <FixtureFrame
        assetId="asset-1"
        storyId="default"
        version="1.0.0"
        title="Specimen"
        environment={environment}
      />,
    );
    const frame = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    return new URL(frame.src).searchParams;
  };

  it("loads a new frame under the chosen direction, motion and text size", async () => {
    const params = await frameParams({ direction: "rtl", reduceMotion: true, textScale: 1.5 });
    expect(params.get("dir")).toBe("rtl");
    expect(params.get("motion")).toBe("reduce");
    expect(params.get("textScale")).toBe("1.5");
  });

  it("states LTR explicitly instead of leaving it to the browser locale", async () => {
    const params = await frameParams(LIVE);
    expect(params.get("dir")).toBe("ltr");
    expect(params.has("motion")).toBe(false);
    expect(params.has("textScale")).toBe(false);
  });

  it("loads a consumer-owned token cascade without the RCL kit", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("<html></html>", 200)));
    renderWithProviders(
      <FixtureFrame
        assetId="asset-1"
        storyId="primary"
        version="1.0.0"
        title="Specimen"
        consumer="personal-planner"
        theme={{ id: "consumer:personal-planner", tokens: {}, resolved: "dark" }}
      />,
    );
    const frame = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    const params = new URL(frame.src).searchParams;
    expect(params.get("consumer")).toBe("personal-planner");
    expect(params.get("kit")).toBe("none");
    expect(params.get("theme")).toBe("dark");
  });

  it("adds no environment parameters when none is given", async () => {
    const params = await frameParams();
    expect(params.has("dir")).toBe(false);
  });

  it("posts a change to the live frame instead of reloading it", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse("<html></html>", 200)));
    function Harness() {
      const [environment, setEnvironment] = useState<Env>(LIVE);
      return (
        <>
          <button type="button" onClick={() => setEnvironment({ ...LIVE, direction: "rtl" })}>
            Go RTL
          </button>
          <FixtureFrame
            assetId="asset-1"
            storyId="default"
            version="1.0.0"
            title="Specimen"
            environment={environment}
          />
        </>
      );
    }
    renderWithProviders(<Harness />);
    const frame = await screen.findByTestId<HTMLIFrameElement>("fixture-iframe");
    const posted = vi.fn();
    Object.defineProperty(frame, "contentWindow", {
      value: { postMessage: posted },
      configurable: true,
    });
    const source = frame.contentWindow;
    const src = frame.src;
    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          data: { type: "preview-ready", id: "asset-1", story: "default", version: "1.0.0" },
          source,
        }),
      );
    });
    await waitFor(() => expect(frame).toHaveClass("is-active"));
    posted.mockClear();

    fireEvent.click(screen.getByRole("button", { name: /Go RTL/ }));

    await waitFor(() =>
      expect(posted).toHaveBeenCalledWith(
        { type: "rcl-preview-environment", dir: "rtl", motion: "normal", textScale: 1 },
        "*",
      ),
    );
    const frames = document.querySelectorAll("iframe");
    expect(frames).toHaveLength(1);
    expect(frames[0]?.src).toBe(src);
  });
});
