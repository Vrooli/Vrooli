import { renderWithProviders } from "../../test-utils";
import { cleanup, screen, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { PictureModel } from "./picture";
import { PlainPicture } from "./PlainPicture";

function model(overrides: Partial<PictureModel> = {}): PictureModel {
  return {
    star: {
      doors: [
        { name: "GitHub", shape: "arched", rings: false },
        { name: "Visa", shape: "wide", rings: false },
      ],
    },
    train: [{ name: "Shared key", shape: "arched", rings: false }],
    planets: [
      {
        id: "echo",
        name: "Echo",
        status: "named",
        kind: "planet",
        where: "claude · demo",
        doors: [{ name: "GitHub", shape: "arched", rings: false }],
        asking: 1,
      },
    ],
    asking: [{ id: "echo", name: "Echo", places: ["GitHub"] }],
    ...overrides,
  };
}

afterEach(cleanup);

describe("the plain picture", () => {
  // [REQ:SEC-PICTURE-001]
  it("shows your own doors on the star", () => {
    renderWithProviders(<PlainPicture model={model()} />);
    expect(screen.getByTestId("picture-star")).toBeInTheDocument();
    const doors = screen.getAllByTestId("star-door");
    expect(doors.map((door) => door.textContent)).toEqual(["◠GitHub", "▭Visa"]);
  });

  // [REQ:SEC-PICTURE-001]
  it("shows the keys every agent may use", () => {
    renderWithProviders(<PlainPicture model={model()} />);
    expect(screen.getByTestId("train-key")).toHaveTextContent("Shared key");
  });

  // [REQ:SEC-PICTURE-001]
  it("shows one planet per agent, with a door for what each may open", () => {
    renderWithProviders(<PlainPicture model={model()} />);
    const planet = screen.getByTestId("planet-echo");
    expect(planet).toHaveTextContent("Echo");
    expect(screen.getByTestId("planet-door-echo")).toHaveTextContent("GitHub");
    expect(screen.getByTestId("planet-asking-echo")).toHaveTextContent("1 asking");
  });

  // [REQ:SEC-PICTURE-001]
  it("raises a saucer naming what an asking agent wants", () => {
    renderWithProviders(<PlainPicture model={model()} />);
    expect(screen.getByTestId("picture-asking-echo")).toHaveTextContent("Echo is asking");
    expect(screen.getByTestId("picture-asking-echo")).toHaveTextContent("GitHub");
  });

  it("says plainly when there is nothing yet", () => {
    renderWithProviders(
      <PlainPicture model={model({ star: { doors: [] }, train: [], planets: [], asking: [] })} />,
    );
    expect(screen.getByTestId("star-empty")).toBeInTheDocument();
    expect(screen.getByTestId("picture-no-planets")).toBeInTheDocument();
    expect(screen.queryByTestId("picture-train")).not.toBeInTheDocument();
  });

  // [REQ:SEC-PICTURE-001]
  it("shows the star and folds away doors that do not match the search", () => {
    renderWithProviders(<PlainPicture model={model()} view="star" query="git" />);
    expect(screen.getByTestId("picture-star")).toBeInTheDocument();
    expect(screen.queryByTestId("picture-planets")).not.toBeInTheDocument();
    expect(screen.getAllByTestId("star-door").map((door) => door.textContent)).toEqual(["◠GitHub"]);
  });

  it("says plainly when a search folds every door away", () => {
    renderWithProviders(<PlainPicture model={model()} view="star" query="zzz" />);
    expect(screen.getByTestId("star-empty")).toHaveTextContent("No door matches the search");
  });

  it("shows only the planets for Home's picture", () => {
    renderWithProviders(<PlainPicture model={model()} view="planets" />);
    expect(screen.getByTestId("picture-planets")).toBeInTheDocument();
    expect(screen.queryByTestId("picture-star")).not.toBeInTheDocument();
  });

  // [REQ:SEC-PICTURE-005]
  it("shows a new agent as a rocket and a ringing door as asks-first", () => {
    renderWithProviders(
      <PlainPicture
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
    expect(screen.getByTestId("planet-kind-new")).toHaveTextContent("Not let in yet");
    const door = screen.getByTestId("planet-door-new");
    expect(door).toHaveTextContent("asks first");
    expect(door).toHaveAttribute("data-rings", "true");
  });
});
// The world shows the full credential set: project credentials sit on the star
// as their own group, never merged into "your logins", and a credential's
// informational status flag is visible. Nothing is rotated by showing it.
describe("the project credentials on the plain picture", () => {
  const credentials = [
    { name: "Alpha key", shape: "square" as const, rings: false, from: "credential" as const, configured: true },
    {
      name: "Beta key",
      shape: "square" as const,
      rings: false,
      from: "credential" as const,
      configured: true,
      attention: "rotation-advised",
    },
  ];

  it("keeps your logins apart from the project credentials and counts them together", () => {
    renderWithProviders(
      <PlainPicture model={model({ star: { doors: [], credentials } })} onOpenPage={() => undefined} />,
    );
    expect(screen.getByText("Your logins (0)")).toBeInTheDocument();
    expect(screen.getByText("Project credentials (2)")).toBeInTheDocument();
    expect(screen.getAllByTestId("credential-door")).toHaveLength(2);
    expect(screen.getByRole("button", { name: "Passwords · 2" })).toBeInTheDocument();
  });

  it("shows the status flag and says nothing is changed automatically", () => {
    renderWithProviders(
      <PlainPicture model={model({ star: { doors: [], credentials } })} onOpenPage={() => undefined} />,
    );
    const chip = screen.getByTestId("door-attention");
    expect(chip).toHaveTextContent("Needs attention · rotation advised");
    expect(chip).toHaveAttribute("data-attention", "rotation-advised");
    expect(screen.getByTestId("star-attention")).toHaveTextContent(
      "1 credential needs attention · shown only, nothing is changed automatically",
    );
  });
});

it("opens the selected account or agent by ID even if titles repeat", () => {
  const open = vi.fn();
  const data = model({
    star: { doors: ["one", "two"].map((id) => ({ id, name: "Mail", shape: "arched", rings: false })) },
  });
  renderWithProviders(<PlainPicture model={data} onOpenPage={open} />);
  const accounts = screen.getAllByRole("button", { name: "Open Mail" });
  fireEvent.click(accounts[1] ?? document.body);
  fireEvent.click(screen.getByRole("button", { name: "Open Echo" }));
  expect(open.mock.calls).toEqual([
    ["vault", "two"],
    ["agents", "echo"],
  ]);
});

it("provides keyboard paths into the same three workspaces even without WebGL", () => {
  const open = vi.fn();
  const data = model({ apps: [{ name: "Reports", place: "Mail" }] });
  data.planets = data.planets.map((p) => ({ ...p, helpers: ["Switch"], finishedJobs: 8, doors: [] }));
  renderWithProviders(<PlainPicture model={data} onOpenPage={open} />);
  for (const name of [/Passwords ·/, /Agents ·/, /Answer/])
    fireEvent.click(screen.getByRole("button", { name }));
  expect(open.mock.calls).toEqual([["vault"], ["agents"], ["access"]]);
  expect(screen.getByText("Reports · Mail")).toBeVisible();
  expect(screen.getByText("Helpers · Switch")).toBeVisible();
  expect(screen.getByText("Finished jobs · 8")).toBeVisible();
});
