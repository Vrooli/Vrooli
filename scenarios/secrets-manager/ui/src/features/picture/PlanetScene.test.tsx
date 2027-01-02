import { renderWithProviders } from "../../test-utils";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { PictureModel } from "./picture";
import { PlanetScene } from "./PlanetScene";

function model(overrides: Partial<PictureModel> = {}): PictureModel {
  return {
    star: { doors: [{ name: "GitHub", shape: "arched", rings: false }] },
    train: [],
    planets: [
      {
        id: "echo",
        name: "Echo",
        status: "named",
        kind: "planet",
        where: "",
        doors: [{ name: "GitHub", shape: "arched", rings: false }],
        asking: 1,
      },
    ],
    asking: [],
    ...overrides,
  };
}

afterEach(() => {
  vi.unstubAllGlobals();
  cleanup();
  vi.restoreAllMocks();
});
beforeEach(() => {
  vi.stubGlobal("WebGL2RenderingContext", class {});
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: vi
      .fn()
      .mockReturnValue({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }),
  });
});

describe("the scene in 3D", () => {
  // [REQ:SEC-PICTURE-002]
  it("draws one planet per agent with the doors it may open", () => {
    renderWithProviders(<PlanetScene model={model()} />);
    expect(screen.getByTestId("planet-echo")).toHaveTextContent("Echo");
    expect(screen.getByTestId("planet-door-echo")).toHaveTextContent("GitHub");
    expect(screen.getByTestId("planet-asking-echo")).toHaveTextContent("1 asking");
  });

  // [REQ:SEC-PICTURE-002]
  it("turns the camera to the planet you press", () => {
    const page = vi.fn();
    renderWithProviders(<PlanetScene model={model()} onOpenPage={page} />);
    const stage = screen.getByTestId("planet-scene").firstElementChild as HTMLElement;
    expect(stage.style.transform).toBe("scale(1)");
    fireEvent.click(screen.getByTestId("planet-echo"));
    expect(stage.style.transform).not.toBe("scale(1)");
    expect(page).toHaveBeenCalledWith("agents", "echo");
  });

  // [REQ:SEC-PICTURE-002]
  it("cuts instead of moving when the device asks for less movement", () => {
    vi.mocked(window.matchMedia).mockReturnValue({
      matches: true,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    } as unknown as MediaQueryList);
    renderWithProviders(<PlanetScene model={model()} />);
    expect(screen.getByTestId("planet-scene").firstElementChild).toHaveClass("still");
  });

  it("says plainly when there are no planets", () => {
    renderWithProviders(<PlanetScene model={model({ planets: [] })} />);
    expect(screen.getByTestId("scene-no-planets")).toBeInTheDocument();
  });

  // [REQ:SEC-PICTURE-005]
  it("marks a rocket planet and a ringing door", () => {
    renderWithProviders(
      <PlanetScene
        model={model({
          planets: [
            {
              id: "new",
              name: "Fresh",
              status: "new",
              kind: "rocket",
              where: "",
              doors: [{ name: "GitHub", shape: "arched", rings: true }],
              asking: 0,
            },
          ],
        })}
      />,
    );
    expect(screen.getByTestId("planet-new")).toHaveAttribute("data-kind", "rocket");
    expect(screen.getByTestId("planet-kind-new")).toHaveTextContent("Not let in yet");
    expect(screen.getByTestId("planet-door-new")).toHaveAttribute("data-rings", "true");
  });
});
it("links the star, shared train and request and names a lit door", () => {
  const open = vi.fn();
  const data = model();
  data.train = [{ name: "Public", shape: "square", rings: false }];
  data.planets.forEach((p) =>
    p.doors.forEach((d) => {
      d.inside = true;
    }),
  );
  renderWithProviders(<PlanetScene model={data} onOpenPage={open} />);
  expect(screen.getByText("Inside")).toBeVisible();
  fireEvent.click(screen.getByText(/Only you/));
  fireEvent.click(screen.getByText(/Every agent/));
  fireEvent.click(screen.getByText("asks"));
  expect(open.mock.calls).toEqual([["vault"], ["vault"], ["access"]]);
});
// [REQ:SEC-PICTURE-002]
it("switches to plain cards after context loss and releases the drawing", async () => {
  const release = vi.fn();
  const render = vi.fn(() => release);
  vi.doMock("./orrery", () => ({ renderWorlds: render }));
  vi.stubGlobal("WebGL2RenderingContext", class {});
  try {
    const { container } = renderWithProviders(<PlanetScene model={model()} />);
    await waitFor(() => expect(render).toHaveBeenCalledOnce());
    const canvas = container.querySelector("canvas");
    if (!canvas) throw new Error("No drawing");
    fireEvent(canvas, new Event("webglcontextlost"));
    expect(screen.getByTestId("plain-picture")).toHaveTextContent("GitHub");
    expect(release).toHaveBeenCalledOnce();
  } finally {
    vi.unstubAllGlobals();
    vi.doUnmock("./orrery");
  }
});
