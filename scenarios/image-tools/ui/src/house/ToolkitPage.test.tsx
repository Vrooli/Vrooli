import { screen, within } from "@testing-library/react";
import { useLocation } from "react-router-dom";
import { expect, it, vi } from "vitest";
import { page } from "../test-utils/house";
import { requireElement } from "../test-utils";
import { ToolkitPage } from "./ToolkitPage";
import { toolById } from "../api/tools.generated";

const saved = vi.hoisted(() => vi.fn());
vi.mock("../api/steps", () => ({ stepsApi: { list: saved } }));
vi.mock("../api/models", async (original) => ({
  ...(await original<typeof import("../api/models")>()),
  modelsClient: {
    listModels: () =>
      Promise.resolve({
        models: [
          { enabled: true, operations: ["text_to_image"], backend: "local", sizeMbApprox: 1200 },
          { enabled: true, operations: ["background_removal"], backend: "local", install: { installed: true } },
          { enabled: true, operations: ["object_removal"], backend: "openrouter" },
        ],
      }),
  },
}));
vi.mock("../studio/PhotoPicker", () => ({
  PhotoPicker: ({ choose, onClose }: { choose: (ids: string[]) => void; onClose: () => void }) => (
    <>
      <button onClick={() => choose(["cup #1"])}>Cup</button>
      <button onClick={onClose}>Back</button>
    </>
  ),
}));
vi.mock("../studio/SettingsList", () => ({
  SettingsList: ({ onChange }: { onChange: (key: string, value: number) => void }) => (
    <button onClick={() => onChange("width", 540)}>Half width</button>
  ),
}));

function Destination() {
  const location = useLocation();
  return <output>{location.pathname + location.search + " " + JSON.stringify(location.state)}</output>;
}

it("searches by user vocabulary or operation, including local size and online-only work", async () => {
  const { user } = page(<ToolkitPage />, "/toolkit");
  const newPicture = requireElement(screen.getByText(/^New picture$/).closest("button"), HTMLButtonElement);
  expect(await within(newPicture).findByText(/1\.3 GB/)).toBeVisible();
  expect(newPicture).toHaveAccessibleName(/New picture.*1\.3 GB/);
  expect(screen.getByText(/^Online$/)).toBeInTheDocument();
  expect(screen.getByText(/^Cut out$/)).toBeInTheDocument();
  const search = screen.getByRole("searchbox");
  await user.type(search, "ZZZ");
  expect(screen.getByText(/No tool called/)).toBeInTheDocument();
  await user.clear(search);
  await user.type(search, "New picture");
  expect(screen.getByText(/^New picture$/)).toBeInTheDocument();
  expect(screen.queryByText(/^Cut out$/)).toBeNull();
});

it("opens a photo picker for edits and passes customized settings to Studio", async () => {
  const { click } = page(
    <>
      <ToolkitPage />
      <Destination />
    </>,
    "/toolkit?q=resize",
    { expert: true },
  );
  await click(/Change the size.*resize/);
  await click(/^Half width$/);
  await click(/Use it on a photo/);
  await click(/^Back$/);
  await click(/Use it on a photo/);
  await click(/^Cup$/);
  expect(screen.getByRole("status")).toHaveTextContent('/studio/cup%20%231?tool=resize {"settings":{"width":540}}');
});

it("opens generation directly, alongside that operation’s models", async () => {
  const { click } = page(
    <>
      <ToolkitPage />
      <Destination />
    </>,
    "/toolkit?q=text_to_image",
  );
  await click(/^New picture/);
  expect(screen.getByRole("link", { name: /See the models/ })).toHaveAttribute(
    "href",
    "/toolkit?tab=models&operation=text_to_image",
  );
  await click(/Start a new picture/);
  expect(screen.getByRole("status")).toHaveTextContent("/studio/new?tool=text_to_image");
});

it.each([
  ["video_edit", /Open a clip/],
  ["compress", /Open a photo and choose/],
  ["probe", /Find in Photos/],
  ["color_transfer", /Use in Studio/],
  ["scene_geometry", /Available through the API/],
] as const)("directs %s to its own surface and exposes the command", async (id, label) => {
  const tool = toolById[id];
  if (!tool) throw new Error("Tool missing");
  const { click, user } = page(<ToolkitPage />, "/toolkit?q=" + id, { phone: true });
  await user.click(screen.getByText(tool.name));
  const dialog = within(screen.getByRole("dialog"));
  expect(dialog.getByText(label)).toBeInTheDocument();
  expect(dialog.getByText(tool.cli)).toBeInTheDocument();
  await click(/^Close$/);
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("lists saved tools after retry, filters titles and opens a picture with the saved tool", async () => {
  saved.mockRejectedValueOnce(new Error("Offline")).mockResolvedValueOnce([
    {
      title: "Clay",
      id: "a+b",
      steps: [
        { id: "a", tool: "resize" },
        { id: "b", tool: "old effect" },
      ],
    },
  ]);
  const { user, click } = page(
    <>
      <ToolkitPage />
      <Destination />
    </>,
    "/toolkit?q=probe",
  );
  await click(/^Your tools$/);
  await click(/^Try again$/);
  expect(await screen.findByText(/^Clay$/)).toBeInTheDocument();
  expect(saved).toHaveBeenCalledWith({ kind: "tool" });
  expect(screen.getByText(/^old effect$/)).toBeInTheDocument();
  await user.type(screen.getByRole("searchbox"), "x");
  expect(screen.getByRole("link", { name: /Open a photo to make/ })).toHaveAttribute("href", "/");
  await user.clear(screen.getByRole("searchbox"));
  await click(/^Use it$/);
  await click(/^Back$/);
  await click(/^Use it$/);
  await click(/^Cup$/);
  expect(screen.getByRole("status")).toHaveTextContent("/studio/cup%20%231?saved=a%2Bb");
});

it("opens the comparison from a direct URL with no eligible pair", async () => {
  page(<ToolkitPage />, "/toolkit?tab=try");
  expect(await screen.findByText(/Two local models are needed/)).toBeInTheDocument();
});

it("keeps the previous search when opening and dismissing a tool by link", async () => {
  const { click } = page(
    <>
      <ToolkitPage />
      <Destination />
    </>,
    "/toolkit?q=resize&tool=text_to_image",
  );
  expect(screen.getByRole("dialog")).toHaveAccessibleName(/New picture/);
  await click(/^Close$/);
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(screen.getByRole("searchbox")).toHaveValue("resize");
  expect(screen.getByRole("status")).toHaveTextContent("/toolkit?q=resize ");
  expect(screen.getByRole("status")).not.toHaveTextContent("tool=");
});
