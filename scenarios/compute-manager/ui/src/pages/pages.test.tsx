import { ListOperationsResponseSchema } from "@vrooli/proto-types/compute-manager/v1/rental/rental_pb";
import { Code, ConnectError } from "@connectrpc/connect";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import type { ListComputersResponse } from "@vrooli/proto-types/compute-manager/v1/computers/computers_pb";
import { ComputerState, SourceProblemSchema } from "@vrooli/proto-types/compute-manager/v1/computers/computers_pb";
import { ReviewDisconnectResponseSchema } from "@vrooli/proto-types/compute-manager/v1/accounts/accounts_pb";
import { EvidenceSchema } from "@vrooli/proto-types/compute-manager/v1/costs/costs_pb";

import { createFixture } from "@vrooli/compute-ui/fixtures";

import { TestAppRouter } from "../app/routes";
import { selectors } from "../consts/selectors";
import { setLocale } from "../i18n";
import { ThemeProvider } from "../theme/ThemeProvider";
import { openApp } from "../test-utils";

beforeEach(() => { sessionStorage.clear(); vi.restoreAllMocks(); });
// A panel leaves the browser's history a moment after it closes, which would close the next test's.
afterEach(async () => {
  cleanup();
  await waitFor(() => { expect(window.history.state ?? {}).not.toHaveProperty("computePanel"); });
});

const button = (name: string | RegExp) => screen.findByRole("button", { name });
const count = (calls: string[], name: string) => calls.filter((call) => call === name).length;

describe("your computers", () => {
  it("shows every computer with what it is doing and what it costs", async () => {
    await openApp();
    const computers = await screen.findByTestId(selectors.home.computers);
    expect(within(computers).getAllByRole("listitem")).toHaveLength(6);
    const box = within(computers).getByRole("link", { name: /Graphics box/ });
    expect(box).toHaveTextContent("Ends about 4:30 PM");
    expect(box).toHaveTextContent("$0.92 an hour");
    expect(box).toHaveTextContent("Product photos in 3D");
  });

  it("reads thirty computers in one call, and folds away those with nothing to do", async () => {
    const { controls, user } = await openApp("scene-thirty-computers");
    const computers = await screen.findByTestId(selectors.home.computers);
    expect(count(controls.calls, "ListComputers")).toBe(1);
    expect(count(controls.calls, "GetComputer")).toBe(0);
    const before = within(computers).getAllByRole("listitem").length;
    expect(before).toBeLessThan(10);
    // One that is paid for and unused still shows.
    expect(within(computers).getByRole("link", { name: /Old staging/ })).toBeInTheDocument();
    await user.click(screen.getByTestId(selectors.home.idle));
    expect(within(computers).getAllByRole("listitem")).toHaveLength(30);
  });

  it("finds a computer by its name, and says when nothing matches", async () => {
    const { user } = await openApp("scene-thirty-computers");
    const search = await screen.findByRole("searchbox");
    await user.type(search, "graphics box");
    await waitFor(() => { expect(within(screen.getByTestId(selectors.home.computers)).getAllByRole("listitem")).toHaveLength(1); });
    await user.type(search, "zzz");
    expect(await screen.findByRole("main")).toHaveTextContent("Nothing matches");
  });

  it("shows only rented ones, and then the ended ones with their receipts", async () => {
    const { user } = await openApp();
    await user.click(await button("Rented"));
    const computers = screen.getByTestId(selectors.home.computers);
    expect(within(computers).queryByRole("link", { name: /Studio PC/ })).not.toBeInTheDocument();
    await user.click(await button("Ended"));
    await user.click(await button(/Graphics 24/));
    const receipt = await screen.findByRole("dialog", { name: "Graphics 24" });
    await waitFor(() => { expect(receipt).toHaveTextContent("$3.12"); });
    expect(receipt).toHaveTextContent("Harbor confirmed it");
    expect(receipt).toHaveTextContent("Our count");
  });

  it("begins with three ways in when there is only this computer", async () => {
    await openApp("scene-first-time");
    const begin = await screen.findByTestId(selectors.home.begin);
    expect(within(begin).getAllByRole("button")).toHaveLength(3);
    expect(screen.queryByTestId(selectors.home.attention)).not.toBeInTheDocument();
  });

  it("says a computer has gone quiet instead of showing its old readings", async () => {
    await openApp("scene-a-computer-stops-answering");
    const card = await screen.findByRole("link", { name: /Test runner/ });
    expect(card).toHaveTextContent("Last seen 1:38 PM");
    expect(card).not.toHaveTextContent("%");
    expect(await screen.findByTestId(selectors.home.attention)).toHaveTextContent("Test runner isn’t answering");
  });

  it("warns when nothing keeps watch over the rentals", async () => {
    await openApp("home-look");
    expect(await screen.findByTestId(selectors.home.attention)).toHaveTextContent("Rentals only end while Studio PC is on");
  });

  it("keeps what it last showed when the server goes away, and says so", async () => {
    const { clients } = await openApp();
    await screen.findByTestId(selectors.home.computers);
    clients.computers.listComputers = () => Promise.reject(new ConnectError("gone", Code.Unavailable));
    // The person comes back to the tab a minute later.
    const now = Date.now();
    vi.spyOn(Date, "now").mockImplementation(() => now + 60_000);
    act(() => { window.dispatchEvent(new Event("visibilitychange")); });
    // It asks once more before it says so.
    await waitFor(() => { expect(screen.getByRole("main")).toHaveTextContent("Try now"); }, { timeout: 4000 });
    expect(screen.getByTestId(selectors.home.computers)).toBeInTheDocument();
  });
});

describe("what the list says about money and about what it couldn’t read", () => {
  /** The list as it is with one thing changed in what the server answers. */
  const openWith = (change: (answer: ListComputersResponse) => void) => openApp("new", { path: "/", adjust: ({ clients: { computers } }) => {
    const list = computers.listComputers.bind(computers);
    computers.listComputers = async (...asked) => {
      const answer = await list(...asked);
      change(answer);
      return answer;
    };
  } });
  const nothingYet = (answer: ListComputersResponse) => { if (answer.monthSoFar) answer.monthSoFar = { ...answer.monthSoFar, micros: 0n }; };

  it("never says nothing is rented beside a rental that has cost nothing yet", async () => {
    await openWith(nothingYet);
    expect(await screen.findByText(/\$0 so far in \w+\./)).toBeInTheDocument();
    expect(screen.queryByText(/Nothing rented/)).not.toBeInTheDocument();
  });

  it("says nothing is rented when that is so", async () => {
    await openWith((answer) => {
      nothingYet(answer);
      answer.computers = answer.computers.filter((one) => !one.rental);
    });
    expect(await screen.findByText(/Nothing rented/)).toBeInTheDocument();
  });

  it("doesn’t claim that nothing is rented when its own rentals couldn’t be read", async () => {
    await openWith((answer) => {
      nothingYet(answer);
      answer.computers = answer.computers.filter((one) => !one.rental);
      answer.problems = [create(SourceProblemSchema, { source: "rentals" })];
    });
    expect(await screen.findByText(/Some of this may be old\. Trying again/)).toBeInTheDocument();
    expect(screen.queryByText(/Nothing rented/)).not.toBeInTheDocument();
  });

  it("names the app that isn’t answering, and never a program’s id", async () => {
    await openWith((answer) => { answer.problems = [create(SourceProblemSchema, { source: "device-control" }), create(SourceProblemSchema, { source: "something-new" })]; });
    expect(await screen.findByText(/Device Control isn’t answering/)).toBeInTheDocument();
    expect(screen.queryByText(/device-control|something-new/)).not.toBeInTheDocument();
  });
});

describe("one computer", () => {
  it("shows its four readings, and the last hour under the arrow keys", async () => {
    const { user } = await openApp("own");
    const readings = await screen.findByTestId(selectors.computer.readings);
    expect(within(readings).getAllByRole("listitem")).toHaveLength(4);
    const memory = within(readings).getByRole("slider", { name: /Memory, last hour/ });
    memory.focus();
    const now = memory.getAttribute("aria-valuetext");
    await user.keyboard("{ArrowLeft}{ArrowLeft}{ArrowLeft}");
    expect(memory.getAttribute("aria-valuetext")).not.toBe(now);
  });

  it("saves a new name", async () => {
    const { user } = await openApp("own-quiet");
    await user.click(await button("Rename"));
    const field = await screen.findByRole("textbox");
    expect(field).toHaveFocus();
    await user.clear(field);
    await user.type(field, "Kitchen laptop{Enter}");
    expect(await screen.findByRole("heading", { level: 1, name: "Kitchen laptop" })).toBeInTheDocument();
  });

  it("never offers to remove the computer it runs on", async () => {
    await openApp("own");
    await screen.findByRole("heading", { level: 1, name: "Studio PC" });
    expect(screen.queryByTestId(selectors.computer.end)).not.toBeInTheDocument();
  });

  it("says when there is no such computer", async () => {
    await openApp("unknown");
    expect(await screen.findByRole("link", { name: "See what ended" })).toBeInTheDocument();
  });
});

describe("get more", () => {
  it("shows the whole price, the end and the most it can cost before renting", async () => {
    const { controls, user } = await openApp("more-open");
    const offers = await screen.findByTestId(selectors.more.offers);
    const rent = await within(offers).findByRole("button", { name: "Rent it" });
    await waitFor(() => { expect(rent).toBeEnabled(); });
    expect(offers).toHaveTextContent("At most$2.16");
    expect(controls.calls).not.toContain("ApplyChange");
    await user.dblClick(rent);
    await waitFor(() => { expect(count(controls.calls, "ApplyChange")).toBe(1); });
  });

  it("keeps what was chosen in the address, for coming back", async () => {
    await openApp("home", { path: "/get-more?cores=16&memory=64&graphics=24&hours=6" });
    expect(await screen.findByRole("slider", { name: "How long" })).toHaveAttribute("aria-valuetext", "6 h");
    expect(screen.getByRole("main")).toHaveTextContent("16 cores");
  });

  it("asks for permission first at an account that is set to look only", async () => {
    await openApp("more-look");
    expect(await button("Allow renting from Harbor")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Rent it" })).not.toBeInTheDocument();
  });
});

describe("where even looking needs a sign-in", () => {
  it.each(["/", "/get-more", "/costs", "/accounts"])("%s asks for the sign-in instead of saying that nothing answers, and goes on after it", async (path) => {
    const { user } = await openApp("door-rent", { path, adjust: ({ clients: { door, computers, rental, costs, accounts } }) => {
      const locked = <A extends unknown[], T>(ask: (...given: A) => Promise<T>) => async (...given: A) => {
        if ((await door.session())?.state !== "proven") throw new ConnectError("sign in", Code.Unauthenticated);
        return ask(...given);
      };
      computers.listComputers = locked(computers.listComputers.bind(computers));
      rental.listOffers = locked(rental.listOffers.bind(rental));
      costs.getMonth = locked(costs.getMonth.bind(costs));
      accounts.listAccounts = locked(accounts.listAccounts.bind(accounts));
    } });
    const [note] = await screen.findAllByText(/^Sign in to see this$/);
    expect(screen.queryByText(/isn’t answering/)).not.toBeInTheDocument();
    expect(screen.queryByText(/^Checking prices/)).not.toBeInTheDocument();
    await user.click(within(note?.closest<HTMLElement>("[role=status]") ?? document.body).getByRole("button", { name: "Sign in" }));
    const panel = within(await screen.findByRole("dialog"));
    await user.type(await panel.findByLabelText(/^Email$/), "person@example.test");
    await user.type(panel.getByLabelText(/^Password$/), "open");
    await user.click(panel.getByRole("button", { name: "Sign in" }));
    await waitFor(() => { expect(screen.queryAllByText(/^Sign in to see this$/)).toHaveLength(0); });
  });
});

describe("getting more from another device at home", () => {
  it("keeps the size and the open offer when the sign-in brings the kinds of tasks", async () => {
    const { user } = await openApp("door-home", { path: "/get-more", adjust: ({ clients: { tasks } }) => {
      // The first kind is the one chosen by itself, and it needs another size than the page starts with.
      const all = tasks.listKinds.bind(tasks);
      tasks.listKinds = async (...asked) => {
        const answer = await all(...asked);
        return { ...answer, kinds: [...answer.kinds].sort((a) => (a.id === "train" ? -1 : 1)) };
      };
    } });
    const size = () => screen.getAllByRole("status").filter((one) => one.tagName === "OUTPUT").map((one) => one.textContent);
    const [offer] = await within(await screen.findByTestId(selectors.more.offers)).findAllByRole("button", { expanded: false });
    if (!offer) throw new Error("no offer");
    const name = offer.textContent;
    await user.click(offer);
    const before = size();
    expect(before.length).toBeGreaterThan(2);
    await user.click(await screen.findByRole("button", { name: "Sign in to rent" }));
    await user.type(await screen.findByLabelText(/^Email/), "you@example.com");
    await user.type(screen.getByLabelText(/^Password/), "open{Enter}");
    expect(await screen.findByRole("button", { name: /Train a model/ })).toBeInTheDocument();
    expect(size()).toEqual(before);
    expect(screen.getByRole("button", { expanded: true })).toHaveTextContent(name);
    await waitFor(() => { expect(screen.getByRole("button", { name: "Rent it" })).toBeEnabled(); });
  });
});

describe("a computer whose tasks are locked", () => {
  it("shows what is known, and offers the sign-in for the rest", async () => {
    await openApp("door-home", { path: "/computers/studio" });
    const box = within(await screen.findByTestId(selectors.computer.tasks));
    expect(await box.findByText(/^Sign in to see this$/)).toBeInTheDocument();
    expect(box.queryByText(/isn’t answering/)).not.toBeInTheDocument();
  });
});

describe("coming back with a key", () => {
  it("offers the sign-in when the key can’t be checked without one, instead of waiting for the key", async () => {
    await openApp("door-home", { path: "/accounts?account=harbor&allow=look&key=saved" });
    const panel = within(await screen.findByRole("dialog"));
    expect(await panel.findByText(/^Sign in to see this$/)).toBeInTheDocument();
    expect(panel.getByRole("button", { name: "Sign in" })).toBeEnabled();
    expect(panel.queryByText(/^Waiting for the key/)).not.toBeInTheDocument();
  });
});

describe("costs", () => {
  it("reads out one day at a time", async () => {
    const { user } = await openApp("costs");
    const days = await screen.findByTestId(selectors.costs.chart);
    days.focus();
    await user.keyboard("{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}");
    expect(days.getAttribute("aria-valuetext")).toContain("June 14");
    expect(days.getAttribute("aria-valuetext")).toContain("$6.30");
  });

  it("offers a held change with a way back, and takes it back", async () => {
    const { user } = await openApp("costs-sure");
    const savings = await screen.findByTestId(selectors.costs.savings);
    await user.click(await within(savings).findByRole("button", { name: /^Move it at/ }));
    const agree = await within(savings).findByRole("button", { name: /^Move it at/ });
    await waitFor(() => { expect(agree).toBeEnabled(); });
    await user.click(agree);
    await user.click(await within(savings).findByRole("button", { name: "Don’t" }));
    expect(await within(savings).findByRole("button", { name: /^Move it at/ })).toBeInTheDocument();
  });

  it("adds up only the savings it shows", async () => {
    await openApp("costs", { adjust: ({ clients: { costs } }) => {
      const ask = costs.getMonth;
      costs.getMonth = async (...args) => {
        const answer = await ask(...args);
        // The leftover is $6 a month. A newer server may know a kind this page has no words for.
        const leftover = answer.savings.filter((one) => one.kind === "leftover");
        answer.savings = [...leftover, ...leftover.map((one) => ({ ...one, id: "newer", kind: "newer" }))];
        return answer;
      };
    } });
    expect(await within(await screen.findByTestId(selectors.costs.savings)).findByRole("heading", { level: 2 })).toHaveTextContent("Save $6 a month");
  });

  it("calls a figure our count until the provider agrees", async () => {
    await openApp("costs");
    expect(await screen.findByTestId(selectors.costs.rows)).toHaveTextContent("Our count");
  });
});

describe("accounts", () => {
  it("says which account no longer lets us in, and that its costs are our count", async () => {
    await openApp("scene-a-provider-locks-us-out");
    const providers = await screen.findByTestId(selectors.accounts.providers);
    const kite = (await within(providers).findAllByRole("listitem")).find((row) => row.textContent.includes("Kite"));
    expect(kite).toHaveTextContent("Won’t let us in");
    expect(kite).toHaveTextContent("Our count");
    expect(await button("Reconnect")).toBeInTheDocument();
  });

  it("sends the new limit once the person lets go", async () => {
    const { controls } = await openApp("accounts");
    const limit = await screen.findByRole("slider", { name: "Monthly limit" });
    fireEvent.change(limit, { target: { value: "210" } });
    expect(controls.calls).not.toContain("SetLimit");
    fireEvent.pointerUp(limit);
    await waitFor(() => { expect(count(controls.calls, "SetLimit")).toBe(1); });
    await waitFor(() => { expect(limit).toHaveAttribute("aria-valuetext", "$210"); });
  });

  it("changes every word with the language", async () => {
    const { user } = await openApp("accounts");
    await user.selectOptions(await screen.findByRole("combobox", { name: "Language" }), "ja");
    expect(await screen.findByRole("heading", { level: 1, name: "アカウント" })).toBeInTheDocument();
  });
});

describe("activity", () => {
  it("says what needs the person first, with what to press", async () => {
    const { user } = await openApp();
    await user.click(await button(/^Activity, 1 thing needs you$/));
    const panel = await screen.findByRole("dialog", { name: "Activity" });
    await user.click(await within(panel).findByRole("button", { name: "Find it a computer" }));
    expect(await screen.findByRole("dialog", { name: "Find it a computer" })).toBeInTheDocument();
  });
});

describe("while System Monitor is an older version", () => {
  it("asks for a size, not for a purpose there is no choice of", async () => {
    await openApp("more-old-monitor");
    expect(await screen.findByRole("heading", { name: "How big should it be?" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "What is it for?" })).not.toBeInTheDocument();
  });
});

describe("a computer with a problem", () => {
  it("leads with it, before how full it is", async () => {
    await openApp("one-stuck");
    const problem = await screen.findByTestId(selectors.computer.problems);
    expect(within(problem).getByRole("button", { name: "Try now" })).toBeInTheDocument();
    expect(problem.compareDocumentPosition(screen.getByTestId(selectors.computer.readings))).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
  });

  it("has nothing there when all is well", async () => {
    await openApp("hour");
    expect(await screen.findByTestId(selectors.computer.readings)).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.computer.problems)).not.toBeInTheDocument();
  });

  it("names it only once", async () => {
    await openApp("files-late");
    expect(await button(/^Give it more time/)).toBeInTheDocument();
    expect(screen.getAllByText(/won’t be copied|won’t be done/)).toHaveLength(1);
  });
});

describe("what only a person can settle", () => {
  it("asks whether a repeating task goes on, and opens the question", async () => {
    const { user } = await openApp("home-rounds");
    const attention = await screen.findByTestId(selectors.home.attention);
    await waitFor(() => { expect(attention).toHaveTextContent("Dub the lessons got no computer"); });
    expect(attention).toHaveTextContent("nothing was spent");
    const ask = within(attention).getByText(/^Should Restyle new photos go on/).closest("li") ?? attention;
    await user.click(within(ask).getByRole("button", { name: "Decide" }));
    expect(await screen.findByText(/^Go on in July/)).toBeInTheDocument();
  });

  it("says a computer may be one from before, and changes nothing by itself", async () => {
    const { controls } = await openApp("one-like");
    expect(await screen.findByText(/This may be MacBook, last seen/)).toBeInTheDocument();
    expect(await screen.findByText(/Work from video studio couldn’t be read/)).toBeInTheDocument();
    expect(count(controls.calls, "RemoveComputer")).toBe(0);
  });

  it("sends the person to where they finish setting a computer up", async () => {
    await openApp("one-needs-you");
    expect(await button("Finish setting it up")).toBeEnabled();
  });

  it("leads to the provider for a leftover disk, and never offers to delete it", async () => {
    await openApp("costs");
    const savings = within(await screen.findByTestId(selectors.costs.savings));
    expect(await savings.findByText(/You can delete it on Kite’s own page/)).toBeInTheDocument();
    expect(savings.queryByText(/can’t be copied first/)).not.toBeInTheDocument();
    expect(await savings.findByRole("button", { name: "Open Kite" })).toBeInTheDocument();
    expect(savings.queryByRole("button", { name: /delete/i })).not.toBeInTheDocument();
  });

  it("says why it doesn’t delete a disk of our own ended rental", async () => {
    await openApp("costs", { adjust: ({ clients: { costs } }) => {
      const ask = costs.getMonth;
      costs.getMonth = async (...args) => {
        const answer = await ask(...args);
        for (const one of answer.savings) if (one.kind === "leftover") one.evidence = [create(EvidenceSchema, { kind: "ended", endedAt: timestampFromDate(new Date("2026-04-12T12:00:00Z")) })];
        return answer;
      };
    } });
    const savings = within(await screen.findByTestId(selectors.costs.savings));
    expect(await savings.findByText(/can’t be copied first, so it isn’t deleted here\. You can delete it on Kite’s own page/)).toBeInTheDocument();
    expect(savings.getByText(/ended in April/)).toBeInTheDocument();
    expect(savings.queryByRole("button", { name: /delete/i })).not.toBeInTheDocument();
  });

  it("deletes an address our own rental left behind, after saying that it is for good", async () => {
    const { user } = await openApp("costs-address");
    const savings = within(await screen.findByTestId(selectors.costs.savings));
    expect(await savings.findByRole("heading", { level: 2 })).toHaveTextContent("Save $67 a month");
    await user.click(await savings.findByRole("button", { name: "Delete it" }));
    expect(await savings.findByText(/can’t be brought back/)).toBeInTheDocument();
    const agree = await savings.findByRole("button", { name: "Delete it" });
    await waitFor(() => { expect(agree).toBeEnabled(); });
    await user.click(agree);
    await waitFor(() => { expect(savings.getByRole("heading", { level: 2 })).toHaveTextContent("Save $63 a month"); });
    expect(savings.queryByText(/leftover address/)).not.toBeInTheDocument();
  });

  it("has a switch for agents only where it counts, and leads to System Monitor on this computer", async () => {
    const first = await openApp("home", { path: "/computers/studio" });
    expect(await button("Tasks from agents, in System Monitor")).toBeEnabled();
    expect(screen.queryByRole("switch", { name: "Agents can use it" })).not.toBeInTheDocument();
    cleanup();
    const { computers } = await first.clients.computers.listComputers({});
    const other = computers.find((one) => !one.thisComputer);
    await openApp("home", { path: `/computers/${other?.id ?? ""}` });
    expect(await screen.findByRole("switch", { name: "Agents can use it" })).toBeInTheDocument();
  });

  it("measures memory in the size the computer has", async () => {
    const { user } = await openApp("costs");
    const row = (await screen.findByText(/Test runner to a smaller|smaller/i)).closest("li") ?? document.body;
    await user.click(within(row).getAllByRole("button")[0] ?? row);
    expect(await screen.findByText(/^9 GB of 32 GB$/)).toBeInTheDocument();
  });

  it.each([
    ["one-look-only", /limit set on MacBook itself lets this computer only look/],
    ["one-look-only-here", /You can lift it in Bridge/],
    ["one-operate", /ready-made tasks, but no typed commands/],
  ])("says who limited a computer, and offers nothing that would be refused (%s)", async (scene, words) => {
    await openApp(scene);
    expect(await screen.findByText(words)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Set it up" })).not.toBeInTheDocument();
  });

  it("doesn't promise tasks on a computer that can only be looked at", async () => {
    await openApp("one-look-only");
    expect(await screen.findByText(/^No charge\.$/)).toBeInTheDocument();
  });

  it("says nothing about limits where there is none", async () => {
    await openApp("end-own");
    expect(await screen.findByTestId(selectors.computer.tasks)).not.toHaveTextContent(/limit/);
  });

  it("names the installation’s time zone only to someone in another one", async () => {
    await openApp("costs");
    expect(await screen.findByRole("heading", { level: 1 })).toBeInTheDocument();
    await screen.findByTestId(selectors.costs.chart);
    expect(screen.queryByText(/Counted in/)).not.toBeInTheDocument();
  });

  it("does so when the month is counted elsewhere", async () => {
    await openApp("costs-zone");
    expect(await screen.findByText(/Counted in Europe\/Amsterdam time/)).toBeInTheDocument();
  });

  it("says what keeps costing money after a provider is let go", async () => {
    const { user } = await openApp("accounts");
    await user.click(await button("Change Northline"));
    await user.click(await button(/^Disconnect/));
    expect(await screen.findByText(/Web server \(\$14 a month\) will keep running and charging/)).toBeInTheDocument();
  });

  it("names the tasks, later rentals and watcher that go out of sight with a provider", async () => {
    const { user } = await openApp("accounts", {
      adjust: ({ clients }) => {
        const said = [["task_unseen", "Product photos in 3D"], ["rounds_stop", "Night render"], ["watcher_lost", ""]];
        vi.spyOn(clients.accounts, "reviewDisconnect").mockResolvedValue(create(ReviewDisconnectResponseSchema, { consequences: said.map(([kind, subject]) => ({ kind, subject })) }));
      },
    });
    await user.click(await button("Change Northline"));
    await user.click(await button(/^Disconnect/));
    const shown = await screen.findByText(/The same goes for Product photos in 3D\./);
    expect(shown).toHaveTextContent("Night render would get no more rented computers there.");
    expect(shown).toHaveTextContent("It keeps watch over your rentals");
    expect(shown).not.toHaveTextContent("Nothing");
  });

  it("shows that a disconnect does something it has no words for", async () => {
    const { user } = await openApp("accounts", {
      adjust: ({ clients }) => {
        vi.spyOn(clients.accounts, "reviewDisconnect").mockResolvedValue(create(ReviewDisconnectResponseSchema, { consequences: [{ kind: "something_new" }] }));
      },
    });
    await user.click(await button("Change Northline"));
    await user.click(await button(/^Disconnect/));
    expect(await screen.findByText(/There is something else this app can’t show yet/)).toBeInTheDocument();
    expect(screen.queryByText(/Nothing is running there/)).not.toBeInTheDocument();
  });

  it("asks who it is when the limit is changed without a sign-in, and changes nothing yet", async () => {
    const { controls, user } = await openApp("accounts-signed-out");
    const limit = await screen.findByRole("slider", { name: "Monthly limit" });
    fireEvent.change(limit, { target: { value: "210" } });
    fireEvent.pointerUp(limit);
    const door = await screen.findByRole("dialog", { name: "Sign in to change this" });
    expect(count(controls.calls, "SetLimit")).toBe(1);
    await user.keyboard("{Escape}");
    await waitFor(() => { expect(door).not.toBeInTheDocument(); });
    expect(limit).not.toHaveAttribute("aria-valuetext", "$210");
  });

  const agents = () => screen.findByTestId(selectors.accounts.agents);

  it("begins small when an agent is allowed to spend, and never asks above more than its week", async () => {
    const { clients, user } = await openApp("agents-none");
    const list = await agents();
    expect(within(list).getAllByRole("switch", { checked: false })).toHaveLength(3);
    expect(list).toHaveTextContent("Pilot sessions you start in Web Console, signed in");
    expect(list).not.toHaveTextContent("sessions:");
    const juno = async () => (await clients.accounts.listAgentAllowances({})).allowances.find((one) => one.agentId === "juno");
    await user.click(within(list).getByRole("switch", { name: "Juno" }));
    await waitFor(async () => { expect(await juno()).toMatchObject({ enabled: true, weekly: { micros: 10_000_000n }, askAbove: { micros: 5_000_000n } }); });
    await user.click(await button("More, Juno, ask me above"));
    await waitFor(async () => { expect(await button("More, Juno, ask me above")).toBeDisabled(); });
    await user.click(await button("Less, Juno, each week"));
    await waitFor(async () => { expect(await juno()).toMatchObject({ weekly: { micros: 5_000_000n }, askAbove: { micros: 5_000_000n } }); });
  });

  it("keeps the last of several quick presses", async () => {
    const { clients, user } = await openApp("agents-one");
    const more = await button("More, Juno, each week");
    await user.click(more);
    await user.click(more);
    await user.click(more);
    expect(within(await agents()).getByRole("switch", { name: "Juno" })).toHaveAccessibleDescription(/of \$25 used/);
    await waitFor(async () => { expect((await clients.accounts.listAgentAllowances({})).allowances[0]?.weekly?.micros).toBe(25_000_000n); });
  });

  it("is calm when nobody signed in, and alarmed only when Treasury is away", async () => {
    await openApp("accounts-signed-out");
    expect(await button("Sign in")).toBeEnabled();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("says why no agent can spend while Treasury is away", async () => {
    await openApp("agents-away");
    expect(await screen.findByRole("alert")).toHaveTextContent("Treasury isn’t answering");
    expect(screen.queryByRole("button", { name: "Sign in" })).not.toBeInTheDocument();
  });

  it("says that Vrooli will run there without a sign-in before that computer is chosen", async () => {
    const { clients, controls, user } = await openApp("accounts");
    const list = clients.watch.listCandidates.bind(clients.watch);
    clients.watch.listCandidates = async (...asked) => {
      const answer = await list(...asked);
      for (const one of answer.candidates) one.willStartWithoutSignIn = one.name === "MacBook";
      return answer;
    };
    await user.click(await button("Change the watcher"));
    expect(await button(/^MacBook.*will also run there when nobody is signed in\. That stops when it is no longer the watcher\./)).toBeEnabled();
    expect(await button(/^Web server/)).not.toHaveTextContent("nobody is signed in");
    expect(count(controls.calls, "ChooseWatcher")).toBe(0);
  });
});

describe("a rental that ends while its page is open", () => {
  it("leaves its place to the proof that it's really gone", async () => {
    const { clients, user } = await openApp("end-month");
    const { computer } = await clients.computers.getComputer({ id: "tests" });
    await user.click(await button("Copy files, then end it"));
    await waitFor(async () => { expect(await screen.findByRole("dialog")).toHaveTextContent("Really gone"); }, { timeout: 4000 });
    // The server still knows it by name, as one that ended.
    expect((await clients.computers.getComputer({ id: "tests" })).computer?.state).toBe(ComputerState.ENDED);
    expect(computer?.state).not.toBe(ComputerState.ENDED);
    expect(screen.queryByRole("button", { name: "Rename" })).not.toBeInTheDocument();
  });
});

describe("an agent that asks", () => {
  const asks = () => screen.findByRole("dialog", { name: "Echo asks you" });

  it("is told yes once, also when the answer gets lost", async () => {
    const { controls, user } = await openApp("ask");
    controls.loseNextAnswer();
    await user.click(await button(/^Approve/));
    await waitFor(async () => { expect(await asks()).toHaveTextContent("You said yes."); });
    expect(screen.queryByRole("button", { name: /^Approve/ })).not.toBeInTheDocument();
    expect(count(controls.calls, "AnswerRequest")).toBe(1);
  });

  it("is told yes for the most that was reviewed, with the expected price said once", async () => {
    const { clients } = await openApp("ask");
    const { operation } = await clients.rental.getOperation({ ref: { case: "id", value: "ask-draw" } });
    const { review } = await clients.rental.reviewChange({ change: operation?.change });
    const said = (money: { micros: bigint } | undefined) => `$${(Number(money?.micros) / 1e6).toFixed(2)}`;
    expect(review?.about?.micros).toBeLessThan(review?.atMost?.micros ?? 0n);
    expect(await button(`Approve up to ${said(review?.atMost)}`)).toBeEnabled();
    expect((await asks()).textContent.split(`About ${said(review?.about)}`)).toHaveLength(2);
  });

  it("is told yes for a monthly price when there is no end", async () => {
    await openApp("ask", { adjust: ({ clients: { rental } }) => {
      const review = rental.reviewChange.bind(rental);
      rental.reviewChange = async (...asked) => {
        const answer = await review(...asked);
        if (answer.review?.about) {
          answer.review.monthly = { ...answer.review.about, micros: 38_000_000n };
          answer.review.about = { ...answer.review.about, micros: 7_000_000n };
          delete answer.review.atMost;
        }
        return answer;
      };
    } });
    expect(await button("Approve $38 a month")).toBeEnabled();
    expect(await asks()).toHaveTextContent(/\$38 a month until you end it\. \$7 for the rest of/);
  });

  it("is told no, which isn't something that went wrong", async () => {
    const { user } = await openApp("ask");
    await user.click(await button("Say no"));
    const said = await screen.findByText(/told no/);
    expect(said).toBeInTheDocument();
    await act(async () => { await new Promise((resolve) => { setTimeout(resolve, 200); }); });
    expect(screen.queryByText(/didn’t go through/)).not.toBeInTheDocument();
    expect(screen.queryByText(/Echo wants/)).not.toBeInTheDocument();
  });

  it("gets the cheaper one that was chosen", async () => {
    const { clients, user } = await openApp("ask");
    await user.click(await button(/^Graphics 24.*Harbor/));
    await waitFor(async () => { expect(await button(/^Approve/)).toBeEnabled(); });
    await user.click(await button(/^Approve/));
    await waitFor(async () => {
      const { computers } = await clients.computers.listComputers({});
      expect(computers.filter((one) => one.name.startsWith("Dubbing") || one.name.startsWith("Graphics 24")).map((one) => one.rental?.providerName)).toEqual(["Harbor"]);
    });
  });

  it("needs a sign-in for a yes, and keeps the question", async () => {
    const { controls, user } = await openApp("ask-signed-out");
    await user.click(await button("Sign in to answer"));
    await user.type(await screen.findByLabelText(/^Email/), "you@example.com");
    await user.type(screen.getByLabelText(/^Password/), "open{Enter}");
    expect(await button(/^Approve/)).toBeEnabled();
    expect(count(controls.calls, "AnswerRequest")).toBe(0);
  });

  it("shows the new price before a new yes when it moved meanwhile", async () => {
    const { controls, user } = await openApp("ask");
    await waitFor(async () => { expect(await button(/^Approve/)).toBeEnabled(); });
    controls.raisePrices(1.1);
    await user.click(await button(/^Approve/));
    expect(await asks()).toHaveTextContent("It costs more now");
    await user.click(await button("Look again"));
    await waitFor(async () => { expect(await asks()).toHaveTextContent("$9.21 at most, not $8.37"); });
    expect(await button(/^Approve/)).toBeDisabled();
    expect(await button("Say no")).toBeEnabled();
  });

  it("can't be answered any more when its time is over", async () => {
    await openApp("ask-over");
    expect(await asks()).toHaveTextContent("Nobody answered in time.");
    expect(screen.queryByRole("button", { name: "Say no" })).not.toBeInTheDocument();
  });
});

describe("an agent's ask, with offers named by what they are", () => {
  it("says what each computer is once, with the provider's name for the size", async () => {
    await setLocale("en");
    const fixture = await createFixture("ask", { pace: 0.01 });
    const rental = fixture.clients.rental;
    const list = rental.listOffers.bind(rental);
    vi.spyOn(rental, "listOffers").mockImplementation(async (request, options) => {
      const answer = await list(request, options);
      for (const offer of answer.offers) Object.assign(offer, { name: "8 cores, 32 GB", size: "cpx41", hardware: { ...offer.hardware, memoryBytes: 32n * 1024n ** 3n } });
      return answer;
    });
    const start = { clients: fixture.clients, clock: fixture.clock, timeZone: fixture.timeZone, panels: fixture.panels };
    render(<ThemeProvider><TestAppRouter start={start} path={fixture.path} /></ThemeProvider>);

    const [row] = await screen.findAllByRole("button", { name: /8 cores, 32 GB/ });
    expect(row).toHaveTextContent("· cpx41");
    expect(row).not.toHaveTextContent("GB memory");
  });
});

it("shows only the pending registration problem for this rental", async () => {
  await openApp("home", { path: "/computers/graphics", adjust: ({ clients }) => {
    vi.spyOn(clients.rental, "listOperations").mockResolvedValue(create(ListOperationsResponseSchema, {
      operations: [
        { computerId: "other", steps: [{ kind: "join", state: "working", detail: "Other rental" }] },
        { computerId: "graphics", steps: [{ kind: "join", state: "done", detail: "Old problem" }] },
        { computerId: "graphics", steps: [{ kind: "join", state: "working", detail: "Bridge could not verify owner access to register this computer." }] },
      ],
    }));
  } });
  expect(await screen.findByText("Bridge could not verify owner access to register this computer.")).toBeInTheDocument();
  expect(screen.queryByText("Other rental")).toBeNull();
  expect(screen.queryByText("Old problem")).toBeNull();
});
