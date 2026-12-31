import Root from "./Root";
import { beforeEach, afterEach, vi, it, expect } from "vitest";
import { cleanup, screen, fireEvent, within } from "@testing-library/react";
import { renderWithProviders } from "../test-utils";
import { Workspace } from "./app";
import { blank } from "./setup";
import { dayAt } from "./shared";
import { request } from "./request";
vi.mock("./request", () => ({ request: vi.fn() }));
const url = "https://example.org/story";
const account = { p: "LinkedIn", h: "Launch", proof: "check1", mode: "Ready" };
const draft = {
  id: 1,
  a: 0,
  rev: 1,
  art: 4,
  copy: "Learn more",
  name: "Announcement",
  d: dayAt(2),
  t: "14:15",
  link: url,
  st: "Review",
};
const live = {
  ...draft,
  id: 2,
  name: "Earlier post",
  st: "Published",
  receipt: "post001",
  d: dayAt(-3),
};
const message = { id: 4, n: "Sam", from: 2, q: "How do I try it?" };
let persist;
function open(page = "Planner", fields = {}, prefs = {}) {
  history.replaceState(null, "", "#/" + page.toLowerCase());
  persist = vi.fn();
  const s = {
    ...blank(),
    url,
    name: "Launch week",
    goal: "Make a sale",
    posts: [draft, live],
    accounts: [account],
    ...fields,
  };
  renderWithProviders(<Workspace initial={{ s, prefs }} persist={persist} />);
}
const last = () => persist.mock.calls.at(-1)[0].s;
const click = (name) =>
  fireEvent.click(screen.getAllByRole("button", { name }).at(-1));
const change = (label, value) =>
  fireEvent.change(screen.getAllByLabelText(label).at(-1), {
    target: { value },
  });
const menu = () => within(screen.getAllByRole("dialog").at(-1));
beforeEach(() => {
  vi.stubGlobal("scrollTo", vi.fn());
  vi.stubGlobal("matchMedia", () => ({
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }));
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
  };
  HTMLElement.prototype.scrollTo = vi.fn();
  request.mockReturnValue(new Promise(() => {}));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.resetAllMocks();
  history.replaceState(null, "", "/");
});

it("reviews a scheduled handoff, checks duplicates and records publication with the actual day", () => {
  open();
  click(/Announcement/);
  expect(menu().getByText(/utm_source=linkedin/)).toBeInTheDocument();
  click("Approve & schedule");
  expect(last().posts[0].st).toBe("Scheduled");
  click(/Announcement/);
  click("Manual handoff");
  for (const value of ["sample-12", "invalid", "post001"]) {
    change("Public URL or platform receipt", value);
    click("Record publication");
    expect(menu().getByRole("alert")).toBeVisible();
  }
  change("Public URL or platform receipt", "post002");
  click("Record publication");
  expect(last().posts[0]).toMatchObject({
    st: "Published",
    receipt: "post002",
    planned: { d: draft.d },
  });
  click(/Announcement/);
  click("Reuse post");
  expect(menu().getByLabelText("Post title").value).toContain("Follow-up");
});
it("holds uncertain work until the operator reconciles both sources", () => {
  open("Planner", { posts: [{ ...draft, st: "Scheduled" }] });
  click(/Announcement/);
  click("Manual handoff");
  click(/Unsure/);
  expect(last().posts[0].st).toBe("Uncertain");
  click(/Announcement/);
  click(/couldn’t find/);
  click(/Checked both/);
  expect(last().posts[0].st).toBe("Draft");
});
it("changes the destination only for held work and requires fresh approval", () => {
  open("Activity");
  click("Check campaign link");
  click(/Flag broken/);
  expect(last().posts[0].st).toBe("Held");
  change("Repaired destination", "https://example.org/new");
  click(/Verify & return/);
  expect(last().posts[0]).toMatchObject({
    st: "Review",
    rev: 2,
    link: "https://example.org/new",
  });
  expect(last().posts[1]).toMatchObject(live);
});
it("opens the week, filters, pauses, resumes and cancels a reminder", () => {
  open("Planner", { posts: [{ ...draft, st: "Scheduled" }] });
  click("Week");
  click("Next week");
  click("Previous week");
  click("Agenda");
  change("Account", "0");
  change("Post status", "Draft");
  click("Clear filters");
  change("Post status", "Planned");
  click("Pause schedule");
  expect(last().paused).toBe(true);
  click("Resume schedule");
  click(/Announcement/);
  click("Cancel schedule");
  expect(last().posts[0].st).toBe("Canceled");
});
it("opens a reply from Today and records a reviewed answer", () => {
  open("Today", { msgs: [message] });
  click("Reply");
  change("Reply", "Open the example.");
  click("Review reply");
  change("Public URL or platform receipt", "reply001");
  click("Record publication");
  expect(last().msgs[0]).toMatchObject({
    done: true,
    sent: "Open the example.",
    receipt: "reply001",
  });
});
it("searches for accounts and manages account health without deleting history", () => {
  open();
  fireEvent.keyDown(window, { key: "k", ctrlKey: true });
  const input = screen.getByPlaceholderText(/Find posts/);
  fireEvent.change(input, { target: { value: "LinkedIn" } });
  click(/LinkedIn · Launch/);
  click(/Account settings/);
  click("Pause handoffs");
  expect(last().accounts[0].mode).toBe("Paused");
  click("Resume handoffs");
  change("Hold below this many views", "100");
  change("Views observed", "25");
  change("Source reference", "report1");
  click("Record reach");
  expect(last().accounts[0].mode).toBe("Flagged");
  change("Display name", "Launch team");
  change("Operator notes", "Confirm access");
  click("Save details");
  click("Retire and keep history");
  expect(last().accounts[0]).toMatchObject({
    mode: "Retired",
    label: "Launch team",
  });
});
it("switches campaigns without losing live posts", () => {
  open();
  click("Launch week");
  click("Start a campaign");
  click("Continue");
  change("Campaign name", "April");
  change("Destination", "example.org/april");
  click("Continue");
  click("Create campaign");
  expect(last().name).toBe("April");
  click("April");
  click("Launch week");
  expect(last().posts[1].receipt).toBe(live.receipt);
});
it.each([
  [{ paused: true }, "Resume handoffs"],
  [{ accounts: [{ ...account, mode: "Paused" }] }, "Finish account"],
  [{ broken: true }, "destination is unavailable"],
  [{ posts: [{ ...draft, d: dayAt(-1) }] }, "Pick a future"],
  [{ posts: [{ ...draft, t: "" }] }, "Add a time"],
  [{ posts: [draft, { ...live, d: draft.d }] }, "Daily account limit"],
  [{ posts: [{ ...draft, copy: "" }] }, "Add a title"],
  [{ posts: [{ ...draft, link: "http://test" }] }, "HTTPS"],
  [{ posts: [{ ...draft, released: "asset" }] }, "Reconnect Asset Studio"],
  [{ posts: [{ ...draft, art: 1 }] }, "Describe the media"],
  [{ posts: [{ ...draft, disclosure: "Credit" }] }, "media disclosure"],
  [{ accounts: [{ ...account, p: "YouTube" }] }, "Select a video"],
  [{ accounts: [{ ...account, p: "Instagram" }] }, "Choose a cover"],
])("blocks approval when %s", (fields, reason) => {
  open("Planner", fields);
  click(/Announcement/);
  expect(
    menu().getByRole("button", { name: "Approve & schedule" }),
  ).toBeDisabled();
  expect(menu().getAllByText(new RegExp(reason))[0]).toBeInTheDocument();
});

it("navigates Today tasks, scheduled items, history and manual tools", () => {
  open("Today", {
    posts: [
      draft,
      { ...live, id: 3, name: "Reminder", st: "Scheduled", d: dayAt(1) },
      live,
    ],
    logs: [["Published earlier", "ref"]],
    msgs: [message],
  });
  click("View post");
  click("Public view");
  click("Back");
  click(/View account/);
  expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
    "LinkedIn",
  );
  click("Today");
  click("Review post");
  click("Edit draft");
  click("Close");
  click(/Reminder/);
  click("Check campaign link");
  click(/Reminder · Scheduled/);
  click("Close");
  click(/Published earlier/);
  click("Operator tools");
  expect(menu().getByText("Operator tools")).toBeVisible();
  click("Close");
  click("Ask an agent");
  expect(menu().getByText("What should I work on?")).toBeVisible();
});
it("records observations without converting them to tracked visits", () => {
  open();
  click(/Earlier post/);
  click("Add observation");
  change("Total views", "77");
  change("Where did you see it?", "Export 31");
  click("Record reading");
  expect(last().checks[0]).toMatchObject({ id: 2, ref: "Export 31" });
  click("Results");
  expect(location.hash).toBe("#/results");
  click("Accounts");
  click(/LinkedIn Launch Ready/);
  expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
    "LinkedIn",
  );
});
it("uses keyboard, mobile menu and search to open the requested tools", () => {
  open();
  click("Menu");
  click("Settings");
  click("My profile");
  click("Edit profile");
  change("Display name", "Operator Two");
  change("Local time zone", "America/Chicago");
  click("Save profile");
  expect(persist.mock.calls.at(-1)[0].prefs).toMatchObject({
    name: "Operator Two",
    zone: "America/Chicago",
  });
  click("Overview");
  click(/Back to Planner/);
  click("Search");
  change("Search workspace", "Settings · Appearance");
  click(/Settings · Appearance/);
  expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
    "Appearance",
  );
});
it("opens the original conversation, checks permissions and visits integrations", () => {
  open("Today", { msgs: [message] });
  click(/Inbox/);
  expect(screen.getByLabelText("Reply")).toBeVisible();
  click("Launch week");
  click("Agent access");
  click("Explore a read request");
  expect(menu().getByText("Import reply")).toBeVisible();
  click("Back");
  click("Manage integrations");
  expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
    "Integrations",
  );
});
it("starts campaign setup before adding an account from a fresh deep link", () => {
  history.replaceState(null, "", "#/accounts");
  persist = vi.fn();
  renderWithProviders(<Workspace initial={null} persist={persist} />);
  click("Add account");
  expect(screen.getByText("Make a sale")).toBeVisible();
  expect(persist).not.toHaveBeenCalled();
});
it("starts a workspace without a sample profile or publication", () => {
  persist = vi.fn();
  renderWithProviders(<Workspace initial={null} persist={persist} />);
  click("Continue");
  change("Campaign name", "Spring");
  change("Destination", "example.org/spring");
  click("Continue");
  click(/LinkedIn/);
  click("Continue");
  click("Open workspace");
  expect(last().accounts).toEqual([
    { p: "LinkedIn", mode: "Setup", h: "Choose account" },
  ]);
  click("Write a draft");
  change("Post title", "Breaking news");
  click("Save draft");
  click("View post");
  expect(menu().getByText("Draft")).toBeVisible();
  click("Close");
  click("Set up LinkedIn");
  change("Public account name", "Brand");
  click("Continue");
  change("Dedicated browser profile", "Work");
  change("Region", "US");
  change("Ownership check reference", "Verified by editor");
  fireEvent.click(menu().getByRole("checkbox"));
  click("Finish manual setup");
  expect(last().accounts[0].h).toBe("Brand");
  click("Plan a post");
  click("Close");
  click("Create a post");
  click("Close");
  click("New post");
  click("Close");
  click("Open settings");
  expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
    "Settings",
  );
});
it("exposes schedule pause and link holds from Today", () => {
  open("Today", { broken: true, posts: [{ ...draft, st: "Held" }] });
  click(/Link flagged/);
  expect(menu().getByText(/Destination flagged/)).toBeVisible();
  click("Close");
  click("Planner");
  click("Week");
  fireEvent.click(screen.getByText("Today", { selector: "button.btn.line" }));
  click(/New post on/);
  expect(menu().getByText("Compose")).toBeVisible();
});

it.each([409, 503])(
  "preserves unsaved work after a %i response",
  async (status) => {
    history.replaceState(null, "", "#/planner");
    const s = { ...blank(), url, accounts: [account], posts: [draft] };
    request
      .mockResolvedValueOnce({ revision: 4, state: { s } })
      .mockRejectedValueOnce(
        Object.assign(new Error("Unavailable"), { status }),
      )
      .mockResolvedValueOnce({ revision: 5 });
    renderWithProviders(<Root />);
    await screen.findByText("Announcement");
    click(/Announcement/);
    click("Approve & schedule");
    await screen.findByText("Changes haven’t been saved");
    const leaving = () =>
      window.dispatchEvent(new Event("beforeunload", { cancelable: true }));
    expect(leaving()).toBe(false);
    expect(screen.getByText("Save a copy")).toBeVisible();
    if (status === 409) {
      expect(screen.getByText(/Another tab changed/)).toBeVisible();
      expect(screen.queryByText("Retry")).toBeNull();
      expect(request).toHaveBeenCalledTimes(2);
    } else {
      click("Retry");
      await screen.findByText("Announcement");
      expect(request.mock.calls[2]).toEqual(request.mock.calls[1]);
      expect(leaving()).toBe(true);
    }
  },
);
