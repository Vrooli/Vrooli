import { renderWithProviders } from "../../test-utils";
import { publicInput } from "./publicInput";
import { strings } from "../../consts/strings";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { it, expect, vi, afterEach } from "vitest";
import { PublicSources } from "./PublicSources";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});
it("separates URL lookups from questions", () => {
  expect(publicInput(" https://example.org/a\nhttps://example.org/b ")).toEqual(
    { urls: ["https://example.org/a", "https://example.org/b"] },
  );
  expect(publicInput("Which release?")).toEqual({ query: "Which release?" });
});
it("sends only the public question and attaches a traceable excerpt on a second action", async () => {
  const change = vi.fn();
  const calls: unknown[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((_url: string, req: RequestInit) => {
      calls.push(JSON.parse(req.body as string));
      return Promise.resolve(
        Response.json({
          citations: [
            {
              title: "Notes",
              url: "https://example.org/a",
              retrievedAt: "2026-11-04",
              receiptId: "abc",
              passageId: "p3",
              excerpt: "Release 21 is available.",
            },
          ],
        }),
      );
    }),
  );
  renderWithProviders(<PublicSources value="Private memo" change={change} />);
  fireEvent.click(screen.getByText(strings.studioEditor.findPublicSources));
  fireEvent.change(screen.getByRole("textbox"), {
    target: { value: "Which release?" },
  });
  fireEvent.click(screen.getByText(strings.studioEditor.lookup));
  const add = await screen.findByText(strings.studioEditor.attachExcerpt);
  expect(calls).toEqual([{ query: "Which release?" }]);
  expect(change).not.toHaveBeenCalled();
  fireEvent.click(add);
  expect(change).toHaveBeenCalledWith(
    "Private memo\n\nNotes\nhttps://example.org/a\n2026-11-04\nabc\np3\n[1] Release 21 is available.",
  );
});
