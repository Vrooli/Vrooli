import { KeyState } from "@vrooli/proto-types/vrooli-onboarding/v1/keys/keys_pb";
import { forgetKept } from "../hooks/useKept";
import { SCREENS } from "../screens";
import { button, cleanup, expectNoA11yViolations, FakeLibrary, fireEvent, line, link, renderAt, row, screen, title, waitFor, within } from "../test-utils";

afterEach(() => {
  cleanup();
  forgetKept();
  vi.useRealTimers();
});

const field = () => screen.findByLabelText("Paste it here");
const SECRET = "sk-or-made-up-1234";

describe("your keys", () => {
  it("says how many are here, and never calls one working that nobody tried", async () => {
    renderAt("/keys");
    expect(await screen.findByText("Two are here. One was refused. One is optional.")).toBeInTheDocument();
    expect((await row("Claude Code")).getByText("Works")).toBeInTheDocument();
    expect((await row("Gmail")).getByText("Saved")).toBeInTheDocument();
    expect((await row("GitHub")).getByText("Renew")).toBeInTheDocument();
    expect(screen.getByText(/Vrooli made 41 more for itself/)).toBeInTheDocument();
    expect(await button("Open Key Cabinet")).toBeEnabled();
  });

  it("shows first what needs a person when there are many", async () => {
    const { user } = renderAt("/keys", { apps: 500 });
    expect(await link(/^GitHub/)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /^Account/ })).toBeNull();
    await user.type(await screen.findByRole("searchbox"), "account 7");
    expect(await link(/^Account 7/)).toBeInTheDocument();
  });

  it("says when the store does not answer, and what mends it", async () => {
    const { user } = renderAt("/keys", { locked: true });
    expect(await screen.findByText(/The key store is locked\./)).toBeInTheDocument();
    expect((await row("Gmail")).getByText("We cannot tell")).toBeInTheDocument();
    await user.click(await link("What is wrong?"));
    expect(await title("The key store does not answer.")).toHaveFocus();
    expect(screen.getByText("Sign in there once, then look again.")).toBeInTheDocument();
  });
});

describe("pasting a key", () => {
  it("knows whose it is, sends nothing before the yes, and forgets it after", async () => {
    const { user, library, container } = renderAt("/keys");
    await user.click(await link(/^\+?\s*Paste a key/));
    expect(await title("Whose key is it?")).toHaveFocus();
    expect(await button("Save")).toBeDisabled();
    await user.type(await field(), ` ${SECRET} `);
    expect(await button("Save for OpenRouter")).toBeEnabled();
    expect(library.keys.saved.has("voices")).toBe(false);
    await expectNoA11yViolations(container);

    await user.click(await button("Save for OpenRouter"));
    expect(await screen.findByText("OpenRouter works.")).toBeInTheDocument();
    expect(await title("OpenRouter")).toBeInTheDocument();
    expect(library.keys.saved.get("voices")).toBe(SECRET);
    // Not on the screen, not in the address, not in the history, not in the browser's store.
    expect(document.documentElement.outerHTML + window.location.href + JSON.stringify(window.history.state) + JSON.stringify([localStorage, sessionStorage].flatMap((store) => Object.entries(store)))).not.toContain(SECRET);
    for (const input of document.querySelectorAll("input")) expect(input.value).not.toContain(SECRET);
  });

  it("asks what an unknown one is for", async () => {
    const { user, library } = renderAt("/keys/new");
    await user.type(await field(), "nobody-knows");
    expect(await screen.findByText("We do not know this one. Pick what it is for.")).toBeInTheDocument();
    expect(await button("Save")).toBeDisabled();
    await user.click(await button(/^Gmail/));
    await user.click(await button("Save for Gmail"));
    await waitFor(() => { expect(library.keys.saved.get("mail")).toBe("nobody-knows"); });
    expect(await screen.findByText("Gmail is saved. Letterbox can use it.")).toBeInTheDocument();
  });

  it("notices a key that belongs somewhere else", async () => {
    const { user, library } = renderAt("/keys/voices/value");
    await user.type(await field(), "ghp_new");
    expect(await button("Save for OpenRouter anyway")).toBeEnabled();
    await user.click(await button("Save for GitHub"));
    await waitFor(() => { expect(library.keys.saved.get("code")).toBe("ghp_new"); });
    expect(library.keys.saved.has("voices")).toBe(false);
  });

  it("says that a new one was refused, and stays", async () => {
    const { user } = renderAt("/keys/code/value");
    expect(await screen.findByText("It was refused when it was last tried. Paste a new one.")).toBeInTheDocument();
    await user.type(await field(), "ghp_also_old");
    await user.click(await button("Save for GitHub"));
    expect(await screen.findByText(/GitHub was refused\. The key may be old/)).toBeInTheDocument();
    expect(await field()).toHaveValue("");
  });

  it("leads to their own page for a new one", async () => {
    const { user } = renderAt("/keys/voices/value");
    await user.click(await screen.findByText("No key yet?"));
    expect(await link(/Make one on their page/)).toHaveAttribute("href", "https://openrouter.ai/keys");
  });
});

describe("one key", () => {
  it("takes one that no app of theirs wants yet", async () => {
    const { user, library } = renderAt("/keys/openai/api_key");
    expect(await screen.findByRole("heading", { name: "OpenAI" })).toBeInTheDocument();
    await user.type(await field(), "sk-made-up");
    await user.click(await button("Save for OpenAI"));
    await waitFor(() => { expect(library.keys.saved.get("openai")).toBe("sk-made-up"); });
  });

  it("does not take one that nothing asks for", async () => {
    renderAt("/keys/openai/something-else");
    expect(await screen.findByRole("heading", { name: "No key by that name." })).toBeInTheDocument();
    expect(screen.queryByLabelText("Paste it here")).not.toBeInTheDocument();
  });

  it("is shown only after a yes, and hides again", async () => {
    const { user, library } = renderAt("/keys/agent/value");
    await user.click(await button("Show it once"));
    expect(library.keys.revealed).toBe(0);
    await user.click(await button("Keep it hidden"));
    await user.click(await button("Show it once"));
    await user.click(await button("Show it"));
    expect(await screen.findByText("sk-ant-made-up")).toBeInTheDocument();
    expect(library.keys.revealed).toBe(1);
    await user.click(await button("Hide it"));
    expect(screen.queryByText("sk-ant-made-up")).toBeNull();
  });

  it("goes from the screen when the window is put away", async () => {
    const { user } = renderAt("/keys/agent/value");
    await user.click(await button("Show it once"));
    await user.click(await button("Show it"));
    await screen.findByText("sk-ant-made-up");
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
    try {
      fireEvent(document, new Event("visibilitychange"));
      await waitFor(() => { expect(screen.queryByText("sk-ant-made-up")).toBeNull(); });
    } finally {
      hidden.mockRestore();
    }
  });

  it("cannot be changed or shown where a person may only look", async () => {
    renderAt("/keys/agent/value", { lookOnly: true });
    expect(await button("Show it once")).toBeDisabled();
    expect(await button("Put in a new one")).toBeDisabled();
    expect(await button("Try it now")).toBeDisabled();
  });
});

describe("a key another app asks for", () => {
  const from = "?back=%2Fapps%2Frent%3Fstep%3D2";
  const waysBack = async () => { await field(); return screen.getAllByRole("link").map((one) => one.getAttribute("href")).filter((href) => href?.startsWith("/apps/rent")); };

  it("has a plain address, with the slashes of its name", async () => {
    const library = new FakeLibrary();
    const mail = library.keys.keys.find((key) => key.logicalId === "mail");
    if (mail) Object.assign(mail, { logicalId: "vrooli/post-office/imap", field: "look-token", state: KeyState.MISSING });
    renderAt("/keys/vrooli/post-office/imap/look-token", library);
    expect(await title("Gmail")).toBeInTheDocument();
    expect(await field()).toBeInTheDocument();
    // Its own addresses have one part only, so no key can stand in their way.
    for (const { path } of SCREENS) if (/^\/keys\/[a-z]/.test(path)) expect(path.split("/")).toHaveLength(3);
  });

  it("goes back with how it went, and says who waits", async () => {
    const { user } = renderAt(`/keys/voices/value${from}`);
    expect(await waysBack()).toEqual(["/apps/rent?step=2&key=none"]);
    await user.type(await field(), SECRET);
    await user.click(await button("Save for OpenRouter"));
    expect(await link("Back to Pan")).toHaveAttribute("href", "/apps/rent?step=2&key=works");
    expect(document.body.innerHTML + window.location.href).not.toContain(SECRET);
  });

  it("says that it was only saved when it cannot be tried", async () => {
    const library = new FakeLibrary();
    const mail = library.keys.keys.find((key) => key.logicalId === "mail");
    if (mail) mail.state = KeyState.MISSING;
    const { user } = renderAt(`/keys/mail/value${from}`, library);
    await user.type(await field(), "made-up");
    await user.click(await button("Save for Gmail"));
    expect(await link("Back to Letterbox")).toHaveAttribute("href", "/apps/rent?step=2&key=saved");
  });

  it("stays when the key was refused", async () => {
    const { user } = renderAt(`/keys/code/value${from}`);
    await user.type(await field(), "ghp_also_old");
    await user.click(await button("Save for GitHub"));
    expect(await screen.findByText(/GitHub was refused\. The key may be old/)).toBeInTheDocument();
    expect(await field()).toHaveValue("");
    expect(await waysBack()).toEqual(["/apps/rent?step=2&key=none"]);
  });

  it("leads out of our own part of the address, and stands there after a reload", async () => {
    const base = document.head.appendChild(document.createElement("base"));
    base.setAttribute("href", "/embedded/vrooli-onboarding/");
    renderAt(`/embedded/vrooli-onboarding/keys/agent/value${from}`);
    expect(await link("Back to Aquila")).toHaveAttribute("href", "/apps/rent?step=2&key=works");
    base.remove();
  });

  it("asks for the other app's address at the press, and goes there with the answer", async () => {
    const leave = vi.spyOn(window, "open").mockReturnValue(null);
    const { user } = renderAt("/keys/agent/value?from=aquila&back=%2Frules%3Fstep%3D2");
    await user.click(await button("Back to Aquila"));
    await waitFor(() => { expect(leave).toHaveBeenCalledWith("http://localhost:9/aquila/rules?step=2&key=works", "_self"); });
    leave.mockRestore();
  });

  it("says so when the other app cannot be opened from here", async () => {
    const leave = vi.spyOn(window, "open").mockReturnValue(null);
    const { user } = renderAt("/keys/agent/value?from=no-such-app&back=%2F");
    await user.click(await button("Back to Aquila"));
    expect(await screen.findByText(/^We cannot take you back\./)).toBeInTheDocument();
    expect(leave).not.toHaveBeenCalled();
    leave.mockRestore();
  });

  it.each(["//evil.example/x", "/\\evil.example", "https://evil.example", "javascript:alert(1)", "/\t/evil.example", "/.//evil.example", "rent", ""])("never leads to %j", async (back) => {
    renderAt(`/keys/agent/value?back=${encodeURIComponent(back)}`);
    await title("Claude Code");
    expect(screen.queryByRole("link", { name: /^Back/ })).toBeNull();
    expect(document.body.innerHTML).not.toContain("evil");
  });
});

describe("who may use what", () => {
  it("shows what waits for a person first, and leads to where it is answered", async () => {
    vi.spyOn(window, "open").mockReturnValue(null);
    const { user } = renderAt("/keys/who");
    const asked = await line("Letterbox asks you something");
    await user.click(asked.getByRole("button", { name: "Answer" }));
    expect(await screen.findByText("Letterbox is ready.")).toBeInTheDocument();
  });

  it("takes a key back from another computer after a yes, and can send it again", async () => {
    const { user, library, container } = renderAt("/keys/who", { others: [{ id: "mini", name: "Mac mini" }] });
    await user.click(await button(/^Keys on other computers/));
    const sent = await line("Mac mini has it");
    await user.click(sent.getByRole("button", { name: "Take back" }));
    expect(library.keys.written).toEqual([]);
    await expectNoA11yViolations(container);
    await user.click(await button("Take back"));
    expect(await screen.findByText("Mac mini no longer has Gmail.")).toBeInTheDocument();
    expect(library.keys.written).toEqual([{ id: "back-1", revision: "3", value: { operation: "revoke" } }]);
    await user.click(await button("Send it"));
    await waitFor(() => { expect(library.keys.written).toHaveLength(2); });
    expect(library.keys.written[1]).toMatchObject({ id: "send-1", revision: "0", value: { operation: "create", logical_id: "agent", field: "value" } });
  });

  it("explains agents, commands and outside code from their owners' lists", async () => {
    const { user, container } = renderAt("/keys/who");
    await user.click(await button(/^May act without asking/));
    expect(await screen.findByText(/run\.create, on project:\*\. At most \$2\.00 each time\. Ends/)).toBeInTheDocument();
    await user.click(await button(/^What apps say they do/));
    expect((await line("Aquila")).getByText("1 command starts another program and 1 can delete")).toBeInTheDocument();
    await user.click(await button(/^Code from other people/));
    await user.type(await screen.findByRole("searchbox", { name: "Find one of 30" }), "clock-face");
    expect((await line("clock-face")).getByText("With limits")).toBeInTheDocument();
    expect(container.querySelectorAll("main li").length).toBeLessThan(40);
    await expectNoA11yViolations(container);
  });
});

describe("a field of the library", () => {
  it("keeps the pasted key covered", async () => {
    renderAt("/keys/new");
    expect(await field()).toHaveAttribute("type", "password");
    expect(within(document.body).queryByText(SECRET)).toBeNull();
  });
});
