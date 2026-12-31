import { renderWithProviders } from "../test-utils";
import React from "react";
import { afterEach, expect, it, vi } from "vitest";
import { screen, cleanup, fireEvent } from "@testing-library/react";
import { Editor } from "./compose";
import { request } from "./request";
import { Attachment, validMediaURL } from "./attachment";
import { post } from "./shared";

vi.mock("./request", () => ({ request: vi.fn() }));

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

function compose(old) {
  const patch = vi.fn();
  const draft = old || post(1, "", 0, 3, "11:00", "Draft", 4);
  renderWithProviders(
    <Editor
      s={{
        accounts: [{ p: "LinkedIn", h: "Team", mode: "Ready" }],
        posts: old ? [old] : [],
      }}
      prefs={{
        zone: "UTC",
        apps: {
          "Asset Studio": true,
          "Content Desk": true,
          "Prose Studio": true,
          "Graphics Studio": true,
          "Video Studio": true,
        },
      }}
      patch={patch}
      done={vi.fn()}
      basePost={draft}
      problem={() => null}
      Preview={({ p }) => <p>{p.copy}</p>}
    />,
  );
  return patch;
}

it("uses the selected saved revision and only approves after preview", async () => {
  request
    .mockResolvedValueOnce({ items: [{ id: "d1", body: "Short excerpt" }] })
    .mockResolvedValueOnce({
      items: [{ id: "d1", body: "The full update.", revision: "r12" }],
    });
  const patch = compose();
  fireEvent.click(screen.getByText("Content Desk"));
  fireEvent.click(await screen.findByText("Short excerpt"));
  fireEvent.click(await screen.findByText("Use this caption"));
  expect(request).toHaveBeenLastCalledWith("/content-drafts?id=d1");
  fireEvent.click(screen.getByRole("button", { name: "Preview" }));
  expect(screen.getByText("The full update.")).toBeInTheDocument();
  expect(patch).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("Approve & schedule"));
  expect(patch.mock.calls[0][0].posts[0]).toMatchObject({
    draftId: "d1",
    draftRevision: "r12",
    name: "The full update",
    st: "Scheduled",
  });
});

it("rechecks the selected release and retains required disclosure when editing", async () => {
  request
    .mockResolvedValueOnce({ items: [{ id: "a1", alt: "A valley" }] })
    .mockResolvedValueOnce({
      id: "a1",
      mediaType: "image/png",
      alt: "Green valley",
      ai: true,
    });
  const patch = compose(
    post(3, "Launch", 0, 2, "12:00", "Scheduled", 4, "News"),
  );
  fireEvent.click(screen.getByText("Asset Studio"));
  fireEvent.click(await screen.findByText("A valley"));
  fireEvent.click(await screen.findByText("Attach release"));
  expect(request).toHaveBeenLastCalledWith("/released-asset?id=a1");
  fireEvent.click(screen.getByText("Save draft"));
  expect(patch.mock.calls[0][0].posts[0]).toMatchObject({
    st: "Draft",
    rev: 2,
    copy: "News\n\nAI-generated",
    alt: "Green valley",
    released: "a1",
    art: 1,
  });
});

it("keeps the draft intact when a studio is unavailable and allows retry", async () => {
  request
    .mockRejectedValueOnce(new Error("Unavailable"))
    .mockResolvedValueOnce({ items: [] });
  compose();
  fireEvent.change(screen.getByLabelText("Caption"), {
    target: { value: "Private draft" },
  });
  fireEvent.click(screen.getByText("Content Desk"));
  fireEvent.click(await screen.findByText("Try again"));
  expect(await screen.findByText("No matching drafts")).toBeInTheDocument();
  fireEvent.click(screen.getByText("Back to draft"));
  request.mockResolvedValueOnce({
    ready: true,
    url: "https://studio.example.org/",
  });
  fireEvent.click(screen.getByText("Prose Studio"));
  expect((await screen.findByRole("link")).href).toBe(
    "https://studio.example.org/",
  );
  fireEvent.click(screen.getByText("Back to draft"));
  expect(screen.getByLabelText("Caption")).toHaveValue("Private draft");
});

it("only loads direct HTTPS media with no embedded credentials", () => {
  expect(validMediaURL("https://media.example.org/video.mp4")).toBe(true);
  for (const value of [
    "javascript:alert(1)",
    "http://localhost/asset",
    "https://user:token@media.example.org/asset",
  ])
    expect(validMediaURL(value)).toBe(false);
});

it("attaches direct media without requiring a studio integration", () => {
  const patch = compose();
  fireEvent.change(screen.getByLabelText("Caption"), {
    target: { value: "Private draft" },
  });
  fireEvent.click(screen.getByText("Add media from a link"));
  fireEvent.click(screen.getByText("Video"));
  fireEvent.change(screen.getByLabelText("Video URL"), {
    target: { value: "https://media.example.org/video.mp4" },
  });
  fireEvent.click(screen.getByText("Attach video"));
  fireEvent.change(screen.getByLabelText("Media description"), {
    target: { value: "Alpine valley" },
  });
  fireEvent.click(screen.getByText("Save draft"));
  expect(patch.mock.calls[0][0].posts[0]).toMatchObject({
    art: 2,
    alt: "Alpine valley",
    format: "Video",
    mediaURL: "https://media.example.org/video.mp4",
  });
  expect(request).not.toHaveBeenCalled();
});

it("carries the chosen account through the guided steps and blocks invalid scheduling", () => {
  const patch = vi.fn();
  const open = vi.fn();
  renderWithProviders(
    <Editor
      s={{
        name: "Launch",
        accounts: [
          { p: "LinkedIn", h: "Team", mode: "Ready" },
          { p: "Instagram", h: "@team", mode: "Ready" },
        ],
        posts: [],
      }}
      prefs={{ zone: "UTC", apps: {} }}
      patch={patch}
      open={open}
      done={vi.fn()}
      basePost={post(5, "", 0, 3, "11:00", "Draft", 4)}
      problem={() => "Choose a cover or video for Instagram."}
      Preview={() => null}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: "Instagram · @team" }));
  fireEvent.click(screen.getByText("Continue"));
  fireEvent.change(screen.getByLabelText("Caption"), {
    target: { value: "Opening day." },
  });
  fireEvent.click(screen.getByText("Asset Studio"));
  fireEvent.click(screen.getByText("Review integration"));
  expect(open).toHaveBeenCalledWith("integrate", "Asset Studio");
  expect(request).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("Back to draft"));
  fireEvent.click(screen.getByRole("button", { name: "Preview" }));
  expect(screen.getByText("Approve & schedule")).toBeDisabled();
  expect(screen.getByText("Send to review")).toBeDisabled();
  fireEvent.click(screen.getByText("Save draft"));
  expect(patch.mock.calls[0][0].posts[0]).toMatchObject({
    a: 1,
    name: "Opening day",
    st: "Draft",
  });
});

it("reuses campaign media with its disclosure and excludes imported posts", () => {
  const patch = vi.fn();
  const released = {
    ...post(6, "Example", 0, 1, "12:00", "Draft", 1),
    released: "a1",
    disclosure: "AI-generated",
    alt: "A mountain",
  };
  renderWithProviders(
    <Editor
      s={{
        name: "Launch",
        accounts: [{ p: "LinkedIn", h: "Team", mode: "Ready" }],
        posts: [
          released,
          {
            ...released,
            id: 7,
            name: "Imported",
            external: true,
            released: "external",
          },
        ],
      }}
      prefs={{ zone: "UTC", apps: {} }}
      patch={patch}
      done={vi.fn()}
      basePost={post(8, "", 0, 3, "11:00", "Draft", 4, "Launch day")}
      problem={() => null}
      Preview={() => null}
    />,
  );
  expect(
    screen.queryByRole("button", { name: "Reuse media from Imported" }),
  ).toBeNull();
  fireEvent.click(
    screen.getByRole("button", { name: "Reuse media from Example" }),
  );
  fireEvent.click(screen.getByText("Save draft"));
  expect(patch.mock.calls[0][0].posts[2]).toMatchObject({
    released: "a1",
    alt: "A mountain",
    copy: "Launch day\n\nAI-generated",
  });
});

it("recovers a studio handoff without sending captions in discovery URLs", async () => {
  const caption = "Private launch copy";
  const patch = compose(post(3, "Launch", 0, 2, "12:00", "Draft", 4, caption));
  request
    .mockRejectedValueOnce(new Error("Offline"))
    .mockResolvedValueOnce({
      ready: true,
      url: "https://user:token@studio.example.org/",
    })
    .mockResolvedValueOnce({
      ready: true,
      url: "https://studio.example.org/editor",
    });
  const launch = screen.getByText("Prose Studio");
  launch.focus();
  fireEvent.click(launch);
  expect(request).toHaveBeenCalledWith(
    "/settings/integration?name=Prose%20Studio",
  );
  fireEvent.click(await screen.findByText("Check again"));
  fireEvent.click(await screen.findByText("Check again"));
  const owner = await screen.findByRole("link");
  expect(owner).toHaveAttribute("href", "https://studio.example.org/editor");
  expect(owner).toHaveAttribute("rel", "noopener noreferrer");
  expect(screen.getByText("Use caption")).toBeDisabled();
  const writeText = vi
    .fn()
    .mockRejectedValueOnce(new Error("Denied"))
    .mockResolvedValueOnce(undefined);
  const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText },
  });
  try {
    fireEvent.click(screen.getByText("Copy caption"));
    expect(await screen.findByText(/Select and copy/)).toBeInTheDocument();
    fireEvent.click(screen.getByText("Copy caption"));
    expect(await screen.findByText(/Caption copied/)).toBeInTheDocument();
    expect(writeText).toHaveBeenCalledWith(caption);
  } finally {
    if (original) Object.defineProperty(navigator, "clipboard", original);
    else delete navigator.clipboard;
  }
  fireEvent.change(screen.getByLabelText("Revised caption"), {
    target: { value: "Revised copy" },
  });
  fireEvent.click(screen.getByText("Use caption"));
  expect(screen.getByText("Prose Studio")).toHaveFocus();
  expect(screen.getByLabelText("Caption")).toHaveValue("Revised copy");
  expect(patch).not.toHaveBeenCalled();
});

it("previews a linked export and recovers from a broken file without losing the caption", async () => {
  request.mockResolvedValueOnce({
    ready: false,
    url: "https://studio.example.org",
  });
  const patch = compose(
    post(4, "Launch", 0, 3, "11:00", "Draft", 4, "A launch"),
  );
  fireEvent.click(screen.getByText("Graphics Studio"));
  expect(
    await screen.findByText(/no available workspace link/),
  ).toBeInTheDocument();
  const field = screen.getByLabelText("Image URL");
  fireEvent.change(field, { target: { value: "http://example.org/pic.png" } });
  expect(screen.getByText("Attach image")).toBeDisabled();
  fireEvent.change(field, { target: { value: "https://example.org/pic.png" } });
  fireEvent.click(screen.getByText("Preview file"));
  const img = screen.getByRole("img", { name: "Attached image" });
  expect(img).toHaveAttribute("referrerpolicy", "no-referrer");
  fireEvent.error(img);
  expect(screen.getByText("Preview unavailable")).toBeInTheDocument();
  fireEvent.change(field, {
    target: { value: "https://example.org/second.png" },
  });
  fireEvent.click(screen.getByText("Attach image"));
  expect(screen.getByRole("img", { name: "Attached image" })).toHaveAttribute(
    "src",
    "https://example.org/second.png",
  );
  fireEvent.click(screen.getByText("Remove"));
  fireEvent.click(screen.getByText("Save draft"));
  expect(patch.mock.calls[0][0].posts[0]).toMatchObject({
    art: 4,
    copy: "A launch",
    mediaURL: "",
    released: null,
  });
});

it("does not request private video bytes in thumbnails or when only a release reference is available", () => {
  const mediaURL = "https://example.org/clip.mp4";
  const { container, rerender } = renderWithProviders(
    <Attachment art={2} mediaURL={mediaURL} />,
  );
  expect(container.querySelector("video")).toBeNull();
  expect(screen.getByRole("img", { name: "Video" })).toBeInTheDocument();
  rerender(<Attachment art={2} big released="r1" mediaURL={mediaURL} />);
  expect(container.querySelector("[src]")).toBeNull();
  expect(screen.getByText("Asset Studio · r1")).toBeInTheDocument();
  rerender(<Attachment art={2} big alt="Studio tour" mediaURL={mediaURL} />);
  const player = screen.getByLabelText("Studio tour");
  expect(player).toHaveAttribute("controls");
  fireEvent.error(player);
  expect(screen.getByText("Preview unavailable")).toBeInTheDocument();
});

it("keeps a missing or replaced Content Desk revision out of the draft", async () => {
  const list = {
    items: [
      { id: "a", channel: "LinkedIn", body: "Opening announcement" },
      { id: "b", channel: "X", body: "Another post" },
    ],
  };
  request
    .mockResolvedValueOnce(list)
    .mockResolvedValueOnce({ items: [] })
    .mockResolvedValueOnce(list)
    .mockResolvedValueOnce({
      items: [{ id: "a", revision: "r2", body: "Revision two" }],
    })
    .mockResolvedValueOnce(list);
  compose();
  fireEvent.click(screen.getByText("Content Desk"));
  await screen.findByText("Another post");
  fireEvent.change(screen.getByLabelText("Search drafts"), {
    target: { value: "linkedin" },
  });
  expect(screen.queryByText("Another post")).toBeNull();
  fireEvent.click(screen.getByText("Opening announcement"));
  expect(
    await screen.findByText(/saved revision is unavailable/),
  ).toBeInTheDocument();
  expect(screen.queryByText("Use this caption")).toBeNull();
  fireEvent.click(screen.getByText("Back to results"));
  fireEvent.click(await screen.findByText("Opening announcement"));
  fireEvent.click(await screen.findByText("Choose another draft"));
  expect(await screen.findByText("Opening announcement")).toBeInTheDocument();
  fireEvent.click(screen.getByText("Back to draft"));
  expect(screen.getByLabelText("Caption")).toHaveValue("");
});

it("handles unsupported releases, verifies exact IDs and restores a required disclosure", async () => {
  const empty = { items: [] };
  const video = {
    id: "clip & 3",
    mediaType: "video/mp4",
    alt: "Valley",
    disclosure: "Sponsored",
  };
  request
    .mockResolvedValueOnce(empty)
    .mockResolvedValueOnce({ items: [{ id: "sound", alt: "Music" }] })
    .mockResolvedValueOnce({ id: "sound", mediaType: "audio/mp3" })
    .mockResolvedValueOnce(empty)
    .mockResolvedValueOnce({ ...video, id: "different" })
    .mockResolvedValueOnce(video)
    .mockResolvedValueOnce(empty)
    .mockResolvedValueOnce(video);
  const patch = compose(
    post(4, "Launch", 0, 2, "12:00", "Review", 4, "New film"),
  );
  fireEvent.click(screen.getByText("Asset Studio"));
  await screen.findByText("No releases found");
  const input = screen.getByLabelText("Description or release ID");
  fireEvent.change(input, { target: { value: "Trailer & music" } });
  fireEvent.keyDown(input, { key: "Enter" });
  expect(request).toHaveBeenLastCalledWith(
    "/released-asset?q=Trailer%20%26%20music",
  );
  fireEvent.click(await screen.findByText("Music"));
  fireEvent.click(await screen.findByText("Back to releases"));
  await screen.findByText("No releases found");
  fireEvent.change(screen.getByLabelText("Description or release ID"), {
    target: { value: "clip & 3" },
  });
  fireEvent.click(screen.getByText("Verify ID"));
  expect(request).toHaveBeenLastCalledWith("/released-asset?id=clip%20%26%203");
  expect(await screen.findByText(/Could not verify/)).toBeInTheDocument();
  fireEvent.click(screen.getByText("Try again"));
  fireEvent.click(await screen.findByText("Choose another release"));
  await screen.findByText("No releases found");
  fireEvent.click(screen.getByText("Verify ID"));
  fireEvent.click(await screen.findByText("Attach release"));
  fireEvent.change(screen.getByLabelText("Caption"), {
    target: { value: "Revised film" },
  });
  fireEvent.click(screen.getByText(/Include “Sponsored”/));
  fireEvent.click(screen.getByText("Save draft"));
  expect(patch.mock.calls[0][0].posts[0]).toMatchObject({
    copy: "Revised film\n\nSponsored",
    released: "clip & 3",
    art: 2,
  });
});

it("keeps channel changes, editable links and suggested times through review", () => {
  const patch = vi.fn();
  const accounts = [
    { p: "Website", h: "example.org", mode: "Paused" },
    { p: "X", h: "@launch", mode: "Ready" },
  ];
  renderWithProviders(
    <Editor
      s={{
        name: "Launch",
        url: "https://example.org",
        accounts,
        posts: [],
        paused: true,
      }}
      prefs={{ apps: {}, zone: "UTC" }}
      patch={patch}
      done={vi.fn()}
      basePost={post(1, "", 0, 3, "11:00", "Draft", 4)}
      problem={(p) =>
        p.a === 0 ? "Paused" : !p.copy ? "Add a title and caption." : null
      }
      Preview={() => null}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: "Step 3, Preview" }));
  fireEvent.click(screen.getByText("Change channel"));
  fireEvent.click(screen.getByRole("button", { name: "X · @launch" }));
  fireEvent.click(screen.getByText("Continue"));
  fireEvent.click(screen.getByRole("button", { name: "Preview" }));
  fireEvent.click(screen.getByText("Edit details"));
  fireEvent.click(screen.getByText("Try an opening"));
  expect(screen.getByLabelText("Caption")).toHaveFocus();
  fireEvent.click(screen.getByText("Use campaign link"));
  fireEvent.change(screen.getByLabelText("Caption"), {
    target: { value: "a".repeat(260) },
  });
  expect(screen.getByText("284 / 280")).toHaveClass("cf-over");
  fireEvent.change(screen.getByLabelText("Caption"), {
    target: { value: "Welcome" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Preview" }));
  fireEvent.click(screen.getByText("Edit post"));
  fireEvent.click(screen.getByRole("button", { name: "Step 3, Preview" }));
  expect(screen.getByText(/Handoffs are paused/)).toBeInTheDocument();
  fireEvent.click(screen.getByText("Tomorrow"));
  expect(screen.getByLabelText("Time (UTC)")).toHaveValue("14:00");
  fireEvent.click(screen.getByText("Send to review"));
  expect(patch.mock.calls[0][0].posts[0]).toMatchObject({
    a: 1,
    t: "14:00",
    link: "https://example.org",
    st: "Review",
  });
});

it("keeps the operator in the draft when reconnecting a media owner from preview", () => {
  const open = vi.fn();
  const basePost = {
    ...post(9, "Video", 0, 1, "13:00", "Draft", 2, "Tour"),
    released: "a3",
    alt: "Tour video",
  };
  renderWithProviders(
    <Editor
      s={{
        name: "Launch",
        accounts: [{ p: "YouTube", h: "@launch", mode: "Ready" }],
        posts: [],
      }}
      prefs={{ apps: {} }}
      open={open}
      basePost={basePost}
      problem={() => "Reconnect Asset Studio."}
      Preview={() => null}
    />,
  );
  fireEvent.click(
    screen.getByRole("button", { name: /Change channel, YouTube/ }),
  );
  fireEvent.click(screen.getByText("Continue"));
  expect(screen.queryByText("Graphics Studio")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Preview" }));
  expect(screen.getByText("Approve & schedule")).toBeDisabled();
  fireEvent.click(screen.getByText("Review Asset Studio"));
  expect(open).toHaveBeenCalledWith("integrate", "Asset Studio");
  fireEvent.click(screen.getByText("Edit post"));
  expect(screen.getByLabelText("Media description")).toHaveValue("Tour video");
});
