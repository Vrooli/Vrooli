import { page } from "../test-utils/house";
import { fireEvent, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { type AIParamsInput } from "../api/ai";
import en from "../i18n/locales/en.json";
import { Tryout } from "./Tryout";

const sample = vi.hoisted(() => {
  const batches: AIParamsInput[] = [];
  const inputs: { inputRef?: string; maskRef?: string }[] = [];
  const models = ["Amber", "Blue", "Online", "Absent"].map((name, i) => ({
    name,
    id: name,
    enabled: true,
    operations: ["text_to_image", "background_removal", "object_removal"],
    backend: i === 2 ? "openrouter" : "local",
    install: { installed: i !== 3 },
  }));
  return {
    models,
    inputs,
    batches,
    pick: vi.fn(),
    cover: false,
    failed: false,
    load: vi.fn().mockResolvedValue({ models }),
    ready: vi.fn().mockResolvedValue({ candidates: models.map((model) => ({ model, readyState: "ready" })) }),
  };
});

vi.mock("../api/models", () => ({
  modelsClient: { listModels: sample.load },
  listOperationModels: sample.ready,
}));
vi.mock("../api/evidence", () => ({ pick: sample.pick }));
vi.mock("../api/steps", () => ({
  stepsApi: { upload: (file: File) => Promise.resolve({ ref: "photo/" + file.name }) },
}));
vi.mock("./TrialArea", () => ({
  TrialArea: ({ file, done }: { file: File; done: (mask: string) => void }) => (
    <button type="button" onClick={() => done("selection/" + file.name)}>
      Use this area
    </button>
  ),
}));
vi.mock("../api/ai", () => ({
  submitAI: (_op: string, params: AIParamsInput, opts: { inputRef?: string; maskRef?: string }) => {
    sample.inputs.push({ inputRef: opts.inputRef, maskRef: opts.maskRef });
    return Promise.resolve({ jobId: String(sample.batches.push(params)) });
  },
}));
vi.mock("../api/jobs", () => ({
  JobState: { SUCCEEDED: 3 },
  jobsClient: {
    watchJob: async function* () {
      yield await Promise.resolve({ progress: 100 });
    },
    getJob: ({ id }: { id: string }) =>
      Promise.resolve({
        job: {
          id,
          state: sample.failed ? 4 : 3,
          error: sample.failed ? "Job stopped" : "",
          resultRef: id + ".jpg",
          resultMeta: { cover: String(sample.cover) },
        },
      }),
  },
}));

afterEach(() => {
  sample.pick.mockReset();
  sample.inputs.length = 0;
  sample.batches.length = 0;
  sample.cover = false;
  sample.failed = false;
});

async function start(input?: string) {
  const { user } = page(<Tryout />);
  await screen.findByRole("textbox");
  if (input) {
    await user.selectOptions(screen.getByRole("combobox", { name: en.ui.whatToCompare }), input);
    const upload = await screen.findByLabelText(en.ui.chooseThreePhotos);
    await user.upload(
      upload,
      [0, 1, 2].map((i) => new File(["sample"], "cup" + String(i) + ".png", { type: "image/png" })),
    );
  } else await user.type(screen.getByRole("textbox"), "yellow teapot");
  expect(screen.queryByRole("option", { name: /Online|Absent/ })).toBeNull();
  await user.click(screen.getByRole("button", { name: /^Start try-out$/ }));
  return user;
}

it("compares three local pairs without revealing names or voting before both results load", async () => {
  const user = await start();
  for (let i = 0; i < 3; i++) {
    const first = await screen.findByRole("button", { name: /first is better/ });
    expect(first).toBeDisabled();
    expect(screen.queryByText(/Amber|Blue/)).toBeNull();
    const rows = sample.batches.slice(2 * i);
    expect(rows.map((r) => r.modelOverride)).toEqual(["Amber", "Blue"]);
    for (const row of rows)
      expect(row).toMatchObject({
        prompt: "yellow teapot",
        seed: rows[0]?.seed,
        fallbackPolicy: "local_only",
        allowByok: false,
        autoAcquire: false,
      });
    const [one, two] = screen.getAllByRole("img");
    if (!one || !two) throw new Error("missing pair");
    fireEvent.load(one);
    expect(first).toBeDisabled();
    fireEvent.load(two);
    await user.click(i === 1 ? screen.getByRole("button", { name: /No difference/ }) : first);
    expect(sample.pick).toHaveBeenCalledTimes(i + 1);
    expect(sample.pick.mock.calls[i]?.[2]).toBe(
      i === 1 ? "" : one.getAttribute("src")?.split("/").pop()?.replace(".jpg", ""),
    );
  }
  await screen.findByRole("heading", { name: /Your picks/ });
  expect(screen.getByText(/^Amber$/)).toBeInTheDocument();
  expect(screen.getByText(/^Blue$/)).toBeInTheDocument();
  expect(sample.batches).toHaveLength(6);
  await user.click(screen.getByRole("button", { name: /Try three more/ }));
  expect(await screen.findByRole("textbox")).toHaveValue("yellow teapot");
});

it("keeps a covered result out of the comparison", async () => {
  sample.cover = true;
  await start();
  expect(await screen.findByRole("alert")).toHaveTextContent(/review/);
  expect(screen.queryByRole("img")).toBeNull();
  expect(sample.batches).toHaveLength(1);
  expect(sample.pick).not.toHaveBeenCalled();
});

it.each(["background_removal", "object_removal"])("compares the same input per round with %s", async (op) => {
  const user = await start(op);
  for (let i = 0; i < 3; i++) {
    if (op === "object_removal") await user.click(await screen.findByRole("button", { name: en.ui.useThisArea }));
    const choose = await screen.findByRole("button", { name: /first is better/ });
    const wanted = {
      inputRef: "photo/cup" + String(i) + ".png",
      maskRef: op === "object_removal" ? "selection/cup" + String(i) + ".png" : undefined,
    };
    expect(sample.inputs.slice(2 * i)).toEqual([wanted, wanted]);
    for (const image of screen.getAllByRole("img")) fireEvent.load(image);
    await user.click(choose);
  }
  await screen.findByRole("heading", { name: "Your picks" });
});

it("requires two distinct models after retrying inventories and readiness", async () => {
  sample.load.mockRejectedValueOnce(new Error("No list"));
  sample.ready.mockRejectedValueOnce(new Error("Unavailable"));
  const { user, click } = page(<Tryout />);
  await screen.findByText(/No list/);
  await click(/^Try again$/);
  await screen.findByText(/Unavailable/);
  await click(/^Try again$/);
  await user.type(await screen.findByRole("textbox"), "Cup");
  await user.selectOptions(screen.getByRole("combobox", { name: /Second model/ }), "Amber");
  expect(screen.getByRole("button", { name: /Start try-out/ })).toBeDisabled();
  await user.selectOptions(screen.getByRole("combobox", { name: /First model/ }), "Blue");
  await click(/^Start try-out$/);
  await screen.findByRole("button", { name: /first is better/ });
  expect(sample.batches.map((item) => item.modelOverride)).toEqual(["Blue", "Amber"]);
});

it("retries broken images and interrupted rounds without recording extra votes", async () => {
  const user = await start();
  const first = await screen.findByRole("img", { name: /Picture 1/ });
  fireEvent.error(first);
  expect(screen.getByRole("alert")).toHaveTextContent(/could not be loaded/);
  await user.click(screen.getByRole("button", { name: /Try again/ }));
  const choose = await screen.findByRole("button", { name: /second is better/ });
  expect(sample.pick).not.toHaveBeenCalled();
  expect(sample.batches).toHaveLength(4);
  for (const image of screen.getAllByRole("img")) fireEvent.load(image);
  sample.failed = true;
  await user.click(choose);
  expect(await screen.findByRole("alert")).toHaveTextContent("Job stopped");
  sample.failed = false;
  await user.click(screen.getByRole("button", { name: /Try again/ }));
  await screen.findByRole("button", { name: /second is better/ });
  expect(sample.pick).toHaveBeenCalledOnce();
  expect(sample.batches).toHaveLength(7);
});
