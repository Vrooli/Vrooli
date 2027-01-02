import { renderWithProviders } from "../test-utils";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { blank, Connect, Setup, Reading, FirstDay } from "./setup";
import { Accounts, BringIn, Profile, PublicView, Movie, PostMedia } from "./profile";
import { cleanDestination, isPermalink, receiptKey } from "./links";
import { dayAt } from "./shared";

const click = (name) => fireEvent.click(screen.getByRole("button", { name }));
const fill = (label, value) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const account = { p: "Instagram", h: "@studio", mode: "Ready" };
const workspace = { ...blank(), accounts: [account] };
const live = {
  id: 1,
  a: 0,
  d: dayAt(-1),
  t: "",
  name: "Winter",
  copy: "Winter view",
  art: 4,
  external: true,
  st: "Published",
  receipt: "https://instagram.com/p/photo/",
};
beforeEach(() => {
  vi.spyOn(window, "scrollTo").mockImplementation(() => {});
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

it("creates a manual, unverified campaign and blocks invalid corrections at review", () => {
  const finish = vi.fn();
  renderWithProviders(<Setup finish={finish} />);
  click(/Make a sale/);
  click("Continue");
  fill("Campaign name", "  Winter  ");
  fill("Destination", "http://example.com");
  click("Continue");
  expect(screen.getByRole("alert").textContent).toContain("secure");
  fill("Destination", "example.com/store");
  click("Continue");
  click(/YouTube/);
  click("Continue");
  click(/Campaign Winter/);
  fill("Destination", "https://name:password@example.com/");
  click("Back");
  expect(screen.getByRole("alert").textContent).toContain("secure");
  fill("Destination", "example.com/new");
  click("Save choice");
  click("Open workspace");
  expect(finish).toHaveBeenCalledWith(
    expect.objectContaining({
      goal: "Make a sale",
      name: "Winter",
      url: "https://example.com/new",
      accounts: [{ p: "YouTube", h: "Choose account", mode: "Setup" }],
    }),
  );
});
it("requires explicit ownership confirmation for the current profile and rejects duplicates", () => {
  const finish = vi.fn();
  renderWithProviders(<Connect s={workspace} baseAccount={{ p: "Instagram" }} finish={finish} />);
  fill("Public account name", "Studio");
  click("Continue");
  expect(screen.getByRole("alert").textContent).toContain("already");
  fill("Public account name", "new_studio");
  click("Continue");
  fill("Dedicated browser profile", "Studio");
  fill("Region", "US");
  fill("Ownership check reference", "review-2");
  fireEvent.click(screen.getByRole("checkbox"));
  fill("Region", "Canada");
  click("Finish manual setup");
  expect(finish).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("checkbox"));
  click("Finish manual setup");
  expect(finish).toHaveBeenCalledWith(
    expect.objectContaining({
      mode: "Ready",
      region: "Canada",
      h: "@new_studio",
      url: "https://www.instagram.com/new_studio/",
    }),
  );
});
it("imports a checked post once without inventing time, media or counts", () => {
  const patch = vi.fn(),
    detail = vi.fn(),
    done = vi.fn();
  const { unmount } = renderWithProviders(<BringIn s={workspace} i={0} {...{ patch, detail, done }} />);
  fill("Public post link", "https://instagram.com/studio");
  click("Check link");
  expect(screen.getByRole("alert").textContent).toContain("HTTPS");
  fill("Public post link", live.receipt);
  click("Check link");
  fill("What did you publish?", live.copy);
  fill("Posted on", live.d);
  click("Add to profile");
  expect(patch).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("checkbox"));
  click("Add to profile");
  expect(patch).toHaveBeenCalledTimes(1);
  const post = patch.mock.calls[0][0].posts[0];
  expect(post).toMatchObject({
    external: true,
    approx: true,
    t: "",
    art: 4,
    st: "Published",
    receipt: live.receipt,
    copy: live.copy,
    a: 0,
  });
  expect(post.likes).toBeUndefined();
  unmount();
  renderWithProviders(<BringIn s={{ ...workspace, posts: [post] }} i={0} {...{ patch, detail, done }} />);
  fill("Public post link", "https://www.instagram.com/p/photo?ref=share");
  click(/Already saved/);
  expect(detail).toHaveBeenCalledWith(post);
  expect(patch).toHaveBeenCalledTimes(1);
});
it("keeps drafts, other accounts and scheduled work out of public view", () => {
  const posts = [
    live,
    { ...live, id: 2, a: 1, name: "Other account" },
    { ...live, id: 3, name: "Private", st: "Draft" },
    { ...live, id: 4, name: "Planned", st: "Scheduled" },
  ];
  const s = { ...workspace, posts };
  for (const postId of [undefined, 2, 3, 4]) {
    const { unmount } = renderWithProviders(<PublicView s={s} i={0} postId={postId} />);
    expect(screen.getAllByRole("button").map((b) => b.getAttribute("aria-label"))).toEqual(["Winter"]);
    unmount();
  }
});
it("compares the next grid with live posts and hides the queue while paused", () => {
  const scheduled = { ...live, st: "Scheduled", external: false, t: "11:00" };
  const s = {
    ...workspace,
    posts: [
      live,
      { ...scheduled, id: 2, name: "Second", d: dayAt(2) },
      { ...scheduled, id: 3, name: "First", d: dayAt(1) },
    ],
  };
  const { rerender } = renderWithProviders(<Profile s={s} idx={0} />);
  const grid = () =>
    screen
      .getAllByRole("button", { name: / · (Scheduled|Imported)/ })
      .map((b) => b.getAttribute("aria-label").split(" · ")[0]);
  expect(grid()).toEqual(["Second", "First", "Winter"]);
  click(/After next/);
  expect(grid()).toEqual(["First", "Winter"]);
  click("Live only");
  expect(grid()).toEqual(["Winter"]);
  click("Preview");
  rerender(<Profile s={{ ...s, paused: true }} idx={0} />);
  expect(grid()).toEqual(["Winter"]);
});
it("distinguishes an observed zero from missing data and requires a source", () => {
  const onSubmit = vi.fn();
  renderWithProviders(<Reading p={live} a={account} onSubmit={onSubmit} />);
  fill("Total views", "0");
  fill("Where did you see it?", " ");
  click("Record reading");
  expect(onSubmit).not.toHaveBeenCalled();
  fill("Where did you see it?", " dashboard ");
  click("Record reading");
  expect(onSubmit).toHaveBeenCalledWith({ key: "Views", value: "0", ref: "dashboard" });
});
it("accepts platform routes and rejects unrelated destinations", () => {
  expect(cleanDestination("not a host.example")).toBe("");
  expect(isPermalink("https://x.com/other/status/123", { p: "X", h: "@studio" })).toBe(false);
  expect(isPermalink("https://x.com/STUDIO/status/123", { p: "X", h: "@studio" })).toBe(true);
  expect(isPermalink("https://www.linkedin.com/feed/update/urn:li:activity:123/", { p: "LinkedIn" })).toBe(
    true,
  );
  expect(isPermalink("https://instagram.com.evil.example/p/photo", account)).toBe(false);
  expect(isPermalink("https://somewhere.example/story", { p: "Website", url: "https://site.example" })).toBe(
    false,
  );
  expect(isPermalink("https://site.example/story", { p: "Website", url: "https://site.example" })).toBe(true);
  expect(isPermalink("https://youtube.com/watch?v=", { p: "YouTube" })).toBe(false);
  expect(receiptKey("https://youtu.be/videoId?t=5")).toBe(
    receiptKey("https://www.youtube.com/watch?v=videoId"),
  );
});

it("blocks an import when the evidence was already used for a reply", () => {
  const patch = vi.fn();
  renderWithProviders(
    <BringIn s={{ ...workspace, msgs: [{ receipt: live.receipt }] }} i={0} patch={patch} />,
  );
  fill("Public post link", live.receipt);
  click("Check link");
  expect(screen.getByRole("alert").textContent).toContain("reply");
  expect(patch).not.toHaveBeenCalled();
});
it("keeps a new campaign independent of a fabricated account selection", () => {
  const finish = vi.fn();
  renderWithProviders(<Setup compact finish={finish} />);
  click("Continue");
  fill("Campaign name", "New title");
  fill("Destination", "example.com/join");
  click("Continue");
  click("Create campaign");
  expect(finish.mock.calls[0][0].accounts).toBeUndefined();
  expect(finish.mock.calls[0][0].logs).toEqual([["Created New title", "Get people to try it"]]);
});

it("detects an Instagram reel shared with another route or campaign", () => {
  const patch = vi.fn();
  renderWithProviders(
    <BringIn
      s={workspace}
      all={{ ...workspace, posts: [{ ...live, campaign: "Launch" }] }}
      i={0}
      patch={patch}
    />,
  );
  fill("Public post link", "https://www.instagram.com/reel/photo?share=x");
  click("Check link");
  expect(screen.getByRole("alert").textContent).toContain("Launch");
  expect(patch).not.toHaveBeenCalled();
});

it("allows correcting a duplicate campaign without losing the destination", () => {
  const finish = vi.fn();
  renderWithProviders(<Setup compact reservedNames={["Winter"]} finish={finish} />);
  click("Continue");
  fill("Campaign name", "winter ");
  fill("Destination", "example.com");
  click("Continue");
  expect(screen.getByRole("alert").textContent).toContain("already in use");
  fill("Campaign name", "Winter two");
  click("Continue");
  click("Create campaign");
  expect(finish).toHaveBeenCalledWith(
    expect.objectContaining({ name: "Winter two", url: "https://example.com/" }),
  );
});

it.each([
  ["Instagram", "@studio", "https://instagram.com/reel/video52/", "https://instagram.com/studio/"],
  [
    "LinkedIn",
    "Field & Studio",
    "https://www.linkedin.com/posts/opening",
    "https://www.linkedin.com/company/field",
  ],
  ["YouTube", "@studio", "https://youtube.com/shorts/video-52", "https://youtube.com/@studio"],
  ["X", "@studio", "https://x.com/studio/status/5213", "https://x.com/someone/status/5213"],
  [
    "Website",
    "studio.example",
    "https://studio.example/journal/opening",
    "https://imposter.example/journal/opening",
  ],
])(
  "sets up %s, imports a confirmed post and opens the matching profile",
  (platform, handle, link, wrongLink) => {
    const finish = vi.fn(),
      patch = vi.fn(),
      done = vi.fn(),
      detail = vi.fn(),
      open = vi.fn();
    const connect = renderWithProviders(<Connect s={blank()} finish={finish} />);
    click(new RegExp(platform));
    click("Continue");
    const label = platform === "Website" ? "Site address" : "Public account name";
    fill(label, "!!!");
    click("Continue");
    expect(screen.getByRole("alert")).toBeVisible();
    fill(label, handle);
    click("Continue");
    fill("Dedicated browser profile", "Work");
    fill("Ownership check reference", "signup-82");
    fill("Region", "France");
    fireEvent.click(screen.getByRole("checkbox"));
    click("Finish manual setup");
    const connected = finish.mock.calls[0][0];
    expect(connected).toMatchObject({ p: platform, h: handle, proof: "signup-82", mode: "Ready" });
    connect.unmount();

    const s = { ...blank(), accounts: [connected] };
    const importing = renderWithProviders(<BringIn s={s} i={0} {...{ patch, done, detail }} />);
    fill("Public post link", wrongLink);
    click("Check link");
    expect(screen.getByRole("alert").textContent).toContain(platform);
    fill("Public post link", link);
    click("Check link");
    fill("What did you publish?", "New studio opening");
    fill("Posted on", dayAt(-3));
    fill("Public cover image (optional)", "https://studio.example/cover.jpg");
    fill("Describe the cover", "Open studio doors");
    fireEvent.click(screen.getByRole("checkbox"));
    click("Add to profile");
    expect(done).toHaveBeenCalledTimes(1);
    const [record] = patch.mock.calls[0][0].posts;
    expect(record).toMatchObject({
      a: 0,
      receipt: link,
      external: true,
      st: "Published",
      alt: "Open studio doors",
      art: 1,
    });
    if (platform === "Instagram") expect(record.format).toBe("Reel");
    importing.unmount();

    const scheduled = {
      ...record,
      id: 12,
      name: "Upcoming",
      d: dayAt(1),
      t: "15:00",
      st: "Scheduled",
      external: false,
      receipt: "",
    };
    const profile = renderWithProviders(
      <Profile s={{ ...s, posts: [record, scheduled] }} idx={0} {...{ open, detail }} />,
    );
    click("Imported");
    expect(screen.queryByRole("button", { name: /Upcoming · Scheduled/ })).toBeNull();
    expect(screen.getAllByRole("img", { name: "Open studio doors" })[0].getAttribute("src")).toBe(
      "https://studio.example/cover.jpg",
    );
    click(new RegExp("New studio opening · Imported from " + platform));
    expect(detail).toHaveBeenCalledWith(record);
    click("Public view");
    expect(open).toHaveBeenCalledWith("public", 0);
    click("Add published post");
    expect(open).toHaveBeenCalledWith("import", 0);
    profile.unmount();
    renderWithProviders(
      <PublicView s={{ ...s, posts: [record, scheduled] }} i={0} postId={record.id} detail={detail} />,
    );
    expect(screen.getByRole("link").getAttribute("href")).toBe(link);
    expect(screen.queryByText("Upcoming")).toBeNull();
    click("Post details");
    expect(detail).toHaveBeenCalledTimes(2);
  },
);

it("clears previous ownership information when switching platform", () => {
  renderWithProviders(<Connect s={blank()} finish={vi.fn()} />);
  click("Continue");
  fill("Public account name", "@studio");
  click("Continue");
  fill("Dedicated browser profile", "Account A");
  fill("Ownership check reference", "A1");
  fill("Region", "France");
  fireEvent.click(screen.getByRole("checkbox"));
  click("Back");
  click("Back");
  click(/LinkedIn/);
  click("Continue");
  expect(screen.getByLabelText("Public account name")).toHaveValue("");
  fill("Public account name", "Company B");
  click("Continue");
  for (const label of ["Region", "Ownership check reference", "Dedicated browser profile"])
    expect(screen.getByLabelText(label)).toHaveValue("");
  expect(screen.getByRole("checkbox")).not.toBeChecked();
});

it("keeps the first-day tasks actionable through account setup and drafting", () => {
  const open = vi.fn(),
    edit = vi.fn(),
    showProfile = vi.fn();
  const props = { open, edit, showProfile };
  const pending = { ...live, st: "Draft", external: false };
  const setup = { ...workspace, accounts: [{ ...account, mode: "Setup" }] };
  const { rerender } = renderWithProviders(<FirstDay {...props} s={blank()} />);
  click("Add account");
  expect(open).toHaveBeenCalledWith("add");
  rerender(<FirstDay {...props} s={setup} />);
  click("Write a draft");
  expect(edit).toHaveBeenCalledWith();
  click(/Review your destination/);
  expect(open).toHaveBeenCalledWith("change");
  click(/Required to schedule/);
  expect(open).toHaveBeenCalledWith("account", 0);
  rerender(<FirstDay {...props} s={{ ...setup, posts: [pending] }} />);
  click("Edit draft");
  expect(edit).toHaveBeenCalledWith(pending);
  click("Set up Instagram");
  expect(open).toHaveBeenLastCalledWith("account", 0);
  rerender(<FirstDay {...props} s={workspace} />);
  click(/Open Instagram/);
  expect(showProfile).toHaveBeenCalledWith(0);
});

it("keeps the account index when Instagram appears above an earlier platform", () => {
  const showProfile = vi.fn(),
    open = vi.fn();
  const accounts = [{ p: "X", mode: "Paused", h: "@paused" }, account];
  const posts = [
    { ...live, a: 1 },
    { ...live, id: 2, a: 1, st: "Scheduled" },
    { ...live, id: 3, a: 1, st: "Canceled" },
  ];
  renderWithProviders(<Accounts s={{ ...workspace, accounts, posts }} {...{ open, showProfile }} />);
  const rows = screen.getAllByRole("button", { name: /scheduled/ });
  expect(rows[0]).toHaveTextContent("@studio");
  expect(rows[0]).toHaveTextContent("1 scheduled");
  fireEvent.click(rows[0]);
  expect(showProfile).toHaveBeenCalledWith(1);
  click(/@paused/);
  expect(showProfile).toHaveBeenLastCalledWith(0);
  click("Add account");
  expect(open).toHaveBeenCalledWith("add");
  click("Review agent access");
  expect(open).toHaveBeenCalledWith("access");
});

it("filters reels and pending work independently and routes open conversations", () => {
  const reel = { ...live, id: 2, format: "Reel", name: "Walkthrough", copy: "Planting seeds" };
  const draft = { ...live, id: 3, name: "Private experiment", external: false, st: "Draft" };
  const sent = {
    ...live,
    id: 4,
    external: false,
    format: "Carousel",
    name: "Published set",
    likes: 5,
    comments: 2,
  };
  const talk = { id: 1, from: 2, n: "Jess", q: "Can I visit?" };
  const s = {
    ...workspace,
    posts: [live, reel, draft, sent],
    msgs: [talk, { ...talk, id: 2, n: "Closed", done: true }],
  };
  const detail = vi.fn(),
    reply = vi.fn();
  renderWithProviders(<Profile s={s} idx={0} {...{ detail, reply }} />);
  click("Reels only");
  expect(screen.queryByRole("button", { name: /Winter · Imported/ })).toBeNull();
  click(/Walkthrough · Imported/);
  expect(detail).toHaveBeenCalledWith(reel);
  click("Reels only");
  click("Search posts");
  fill("Find posts", "seeds");
  expect(screen.getByRole("button", { name: /Walkthrough · Imported/ })).toBeVisible();
  fill("Find posts", "unrelated");
  expect(screen.getByText("No matches")).toBeVisible();
  click("Clear filters");
  click(/Published set · Published/);
  expect(detail).toHaveBeenLastCalledWith(sent);
  click(/Pending · 1/);
  click(/Private experiment · Draft/);
  expect(detail).toHaveBeenLastCalledWith(draft);
  click(/Jess/);
  expect(reply).toHaveBeenCalledWith(talk);
  expect(screen.queryByText("Closed")).toBeNull();
});

it("keeps draft notes through a link correction but requires a new confirmation", () => {
  const patch = vi.fn();
  renderWithProviders(<BringIn s={workspace} i={0} patch={patch} done={vi.fn()} />);
  fill("Public post link", live.receipt);
  click("Check link");
  fill("What did you publish?", "   ");
  fill("Posted on", live.d);
  click("Add to profile");
  expect(screen.getByRole("alert")).toHaveTextContent("caption");
  fill("What did you publish?", live.copy);
  fill("Public cover image (optional)", "http://studio.example/cover.png");
  fill("Describe the cover", "Trees");
  fireEvent.click(screen.getByRole("checkbox"));
  click("Add to profile");
  expect(screen.getByRole("alert")).toHaveTextContent("secure");
  click("Change link");
  fill("Public post link", "https://instagram.com/p/updated");
  click("Check link");
  expect(screen.getByRole("checkbox")).not.toBeChecked();
  expect(screen.getByLabelText("What did you publish?")).toHaveValue(live.copy);
  fill("Public cover image (optional)", "");
  click("Add to profile");
  expect(patch).not.toHaveBeenCalled();
});

it("links a public grid tile to its source and handles blocked clipboard access", async () => {
  const open = vi.fn();
  const s = {
    ...workspace,
    accounts: [{ ...account, url: "https://www.instagram.com/studio/" }],
    posts: [live],
  };
  const { rerender } = renderWithProviders(<PublicView s={s} i={0} open={open} />);
  click("Winter");
  expect(open).toHaveBeenCalledWith("public", 0, 1);
  expect(screen.getByRole("link").getAttribute("href")).toBe(s.accounts[0].url);
  const writeText = vi.fn().mockRejectedValueOnce(new Error("blocked")).mockResolvedValueOnce();
  const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
  try {
    click("Copy public link");
    fireEvent.click(await screen.findByRole("button", { name: "Select the address above" }));
    expect(await screen.findByRole("button", { name: "Copied" })).toBeVisible();
    expect(writeText).toHaveBeenCalledWith(s.accounts[0].url);
    rerender(<PublicView s={s} i={0} postId={live.id} />);
    expect(screen.getByRole("button", { name: "Copy public link" })).toBeVisible();
  } finally {
    if (original) Object.defineProperty(navigator, "clipboard", original);
    else delete navigator.clipboard;
  }
});

it("previews accessible videos and reports failed images without claiming success", () => {
  const { rerender } = renderWithProviders(
    <Movie p={{ art: 2, mediaURL: "https://studio.example/clip.mp4", alt: "Studio tour" }} />,
  );
  expect(screen.getByLabelText("Studio tour").controls).toBe(true);
  rerender(<PostMedia p={{ art: 1, mediaURL: "https://studio.example/view.jpg", alt: "Doors" }} />);
  fireEvent.error(screen.getByRole("img", { name: "Doors" }));
  expect(screen.getByRole("img", { name: "Preview unavailable" })).toBeVisible();
});

it("uses the same ready account for a new campaign and its profile shortcut", () => {
  const showProfile = vi.fn();
  const s = { ...workspace, accounts: [{ p: "YouTube", h: "Choose account", mode: "Setup" }, account] };
  renderWithProviders(<FirstDay s={s} showProfile={showProfile} />);
  click(/Open Instagram/);
  expect(showProfile).toHaveBeenCalledWith(1);
});

it("keeps manual setup and draft actions available on an empty profile", () => {
  const open = vi.fn(),
    edit = vi.fn();
  const setup = { ...workspace, accounts: [{ ...account, mode: "Setup" }] };
  const { rerender } = renderWithProviders(<Profile s={setup} idx={0} {...{ open, edit }} />);
  expect(screen.getByRole("button", { name: "Add published post" })).toBeDisabled();
  click("Set up");
  expect(open).toHaveBeenCalledWith("account", 0);
  click("Set up account");
  expect(open).toHaveBeenCalledTimes(2);
  rerender(<Profile s={workspace} idx={0} {...{ open, edit }} />);
  click("Create a post");
  expect(edit).toHaveBeenCalledWith();
  click("Imported");
  expect(screen.getByText("No imported posts")).toBeVisible();
  fireEvent.click(screen.getAllByRole("button", { name: "Add published post" }).at(-1));
  expect(open).toHaveBeenLastCalledWith("import", 0);
  rerender(<BringIn s={setup} i={0} />);
  expect(screen.getByText(/Finish account setup/)).toBeVisible();
  expect(screen.queryByLabelText("Public post link")).toBeNull();
});

it("returns to the full preview after inspecting a future publication and a pending post", () => {
  const next = { ...live, id: 3, name: "Next", st: "Scheduled", external: false, t: "09:30", d: dayAt(2) };
  const uncertain = { ...live, id: 4, name: "Check my receipt", st: "Uncertain", external: false };
  const detail = vi.fn();
  renderWithProviders(
    <Profile s={{ ...workspace, posts: [live, next, uncertain] }} idx={0} detail={detail} />,
  );
  click("Live only");
  click("Include in preview");
  click("See grid after this");
  expect(screen.getByText(/Through /)).toBeVisible();
  click("Show all");
  click(/Check before retrying/);
  expect(detail).toHaveBeenCalledWith(uncertain);
  click(/9:30 AM Next/);
  expect(detail).toHaveBeenLastCalledWith(next);
});

it("does not expose private confirmation IDs as public links", () => {
  const post = { ...live, external: false, receipt: "private-9281" };
  renderWithProviders(<PublicView s={{ ...workspace, posts: [post] }} i={0} postId={post.id} />);
  expect(screen.queryByRole("link")).toBeNull();
  expect(screen.queryByText(post.receipt)).toBeNull();
  expect(screen.getByText(/Published manually/)).toBeVisible();
});

it("clears a metric value before recording a different observation", () => {
  const onSubmit = vi.fn();
  renderWithProviders(<Reading p={live} a={account} onSubmit={onSubmit} />);
  fill("Total views", "99");
  click("Comments");
  expect(screen.getByLabelText("Total comments")).toHaveValue(null);
  fill("Total comments", "4");
  fill("Where did you see it?", "Daily digest");
  click("Record reading");
  expect(onSubmit).toHaveBeenCalledWith({ key: "Comments", value: "4", ref: "Daily digest" });
});

it("asks for a campaign name when the operator enters only whitespace", () => {
  renderWithProviders(<Setup finish={vi.fn()} />);
  click("Continue");
  fill("Campaign name", "  ");
  click("Continue");
  expect(screen.getByRole("alert")).toHaveTextContent("Give your campaign a name");
  click("Back");
  expect(screen.getByRole("heading", { name: /What would/ })).toBeVisible();
});

it("routes paused channels back to account settings without enabling imports", () => {
  const open = vi.fn();
  const s = { ...workspace, accounts: [{ ...account, mode: "Paused" }] };
  renderWithProviders(<Profile s={s} open={open} idx={0} />);
  expect(screen.getByRole("button", { name: "Add published post" })).toBeDisabled();
  for (const shortcut of screen.getAllByRole("button", { name: "Account settings" })) {
    fireEvent.click(shortcut);
    expect(open).toHaveBeenLastCalledWith("account", 0);
  }
  expect(open).toHaveBeenCalled();
});
