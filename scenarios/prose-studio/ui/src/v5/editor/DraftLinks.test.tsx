import { fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import enJson from "../../i18n/locales/en.json";
import { draftLinks } from "./links";
import { LinksInDraft } from "./Sources";
import { change, chapter, launchEditor } from "./editorFixture";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

const editorCss = readFileSync(
  resolve(process.cwd(), "src/v5/editor/editor.css"),
  "utf8",
);

const en = enJson.studioEditor;

const article = `# Why the closing time passed a visibility check from outside the screen

We put that bug in [Vrooli’s website verification sample](https://vrooli.com/services/website-verification/sample/shop.html). It exposes a problem in how we name browser tests.

The [original report](https://vrooli.com/services/website-verification/sample/before/report.json) shows a passing mobile interaction and a failing layout check.

Look at the [before screenshot](https://vrooli.com/services/website-verification/sample/before/evidence/mobile.jpg) before reading on.

The [fixed version](https://vrooli.com/services/website-verification/sample/shop.html?fixed) drops the minimum width. [Both times fit.](https://vrooli.com/services/website-verification/sample/after/evidence/mobile.jpg)

Read the section [again](https://vrooli.com/services/website-verification/sample/shop.html) or the bare https://sqlite.org/atomiccommit.html page.

Inline \`https://inline.example/code\` is not a link.

\`\`\`python
sample = "https://vrooli.com/services/website-verification/sample/shop.html"
other = "https://code.example/ignored"
\`\`\`

Unsafe [script](javascript:alert(1)), [file](file:///notes), https://user:pass@example.org/secret and https://@example.org/empty stay out.

Malformed https://example.org/a). and https://example.org/wiki/Foo_(bar). and https://example.org/tail,
`;

beforeEach(async () => {
  await setLocale("en");
});
afterEach(() => {
  vi.unstubAllGlobals();
});

it("extracts public links from realistic Markdown, skipping code, unsafe schemes, credentials and duplicates", () => {
  const links = draftLinks(article);
  expect(links.map((link) => link.url)).toEqual([
    "https://vrooli.com/services/website-verification/sample/shop.html",
    "https://vrooli.com/services/website-verification/sample/before/report.json",
    "https://vrooli.com/services/website-verification/sample/before/evidence/mobile.jpg",
    "https://vrooli.com/services/website-verification/sample/shop.html?fixed",
    "https://vrooli.com/services/website-verification/sample/after/evidence/mobile.jpg",
    "https://sqlite.org/atomiccommit.html",
    "https://example.org/a",
    "https://example.org/wiki/Foo_(bar)",
    "https://example.org/tail",
  ]);
  expect(links[0]).toMatchObject({
    title: "Vrooli’s website verification sample",
    host: "vrooli.com",
  });
  expect(links[5]).toMatchObject({
    title: "Atomiccommit",
    host: "sqlite.org",
  });
  expect(links.some((link) => link.url.includes("inline.example"))).toBe(false);
  expect(links.some((link) => link.host === "code.example")).toBe(false);
});

it("handles angle autolinks, titles, duplicate title upgrades and trailing punctuation", () => {
  expect(
    draftLinks(
      'See <https://example.org/auto>. Duplicate https://example.org/auto and [Named](https://example.org/auto "Extra").',
    ),
  ).toEqual([
    {
      title: "Named",
      host: "example.org",
      url: "https://example.org/auto",
      href: "https://example.org/auto",
    },
  ]);
  expect(
    draftLinks(
      "[bracket](https://example.org/a(b)). [titled](https://example.org/t \"Report title\")",
    ).map((link) => link.url),
  ).toEqual(["https://example.org/a(b)", "https://example.org/t"]);
});

it("renders clickable links with host and exact copy without automatic requests", async () => {
  const fetch = vi.fn();
  vi.stubGlobal("fetch", fetch);
  const user = userEvent.setup();
  const writeText = vi.fn();
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText },
  });
  renderWithProviders(<LinksInDraft text={article} />);
  expect(
    screen.getByRole("heading", { name: en.draftLinks }),
  ).toBeInTheDocument();
  expect(screen.getByText(en.draftLinksHint)).toBeInTheDocument();
  expect(fetch).not.toHaveBeenCalled();
  const main = screen.getByRole("link", {
    name: /Vrooli’s website verification sample.*vrooli\.com/,
  });
  expect(main).toHaveAttribute(
    "href",
    "https://vrooli.com/services/website-verification/sample/shop.html",
  );
  expect(main).toHaveAttribute("target", "_blank");
  expect(main).toHaveAttribute("rel", "noopener noreferrer");
  const mainUrl =
    "https://vrooli.com/services/website-verification/sample/shop.html";
  expect(screen.getByText(mainUrl, { selector: "code" })).toBeVisible();
  await user.tab();
  expect(main).toHaveFocus();
  await user.tab();
  const copy = screen.getByRole("button", {
    name: /Copy link: Vrooli’s website verification sample/,
  });
  expect(copy).toHaveFocus();
  fireEvent.click(copy);
  await screen.findByText(en.copied);
  expect(writeText).toHaveBeenCalledWith(
    "https://vrooli.com/services/website-verification/sample/shop.html",
  );
  expect(fetch).not.toHaveBeenCalled();
});

it("stays contained for long links on narrow screens", () => {
  const long =
    "https://example.org/" +
    "segment-".repeat(30) +
    "?q=" +
    "x".repeat(80);
  renderWithProviders(<LinksInDraft text={`Read ${long}.`} />);
  expect(screen.getByText(long, { selector: "code" })).toBeVisible();
  expect(screen.getByRole("link")).toHaveClass("edLinkMain");
  expect(editorCss).toMatch(/\.edLinkItem\s*\{[^}]*min-width:\s*0/s);
  expect(editorCss).toMatch(/\.edLinkUrl\s*\{[^}]*overflow-wrap:\s*anywhere/s);
  expect(editorCss).toMatch(/\.edLinkUrlRow\s*\{[^}]*flex-wrap:\s*wrap/s);
});

it("updates and clears links as the working draft changes, even without attached material", async () => {
  const open = launchEditor(renderWithProviders);
  const { router } = open("write?tab=Sources", undefined, {
    ...chapter,
    source: "",
    text: "Read [Method](https://sqlite.org/atomiccommit.html).",
  });
  expect(
    await screen.findByRole("heading", { name: en.draftLinks }),
  ).toBeInTheDocument();
  expect(screen.getByText(en.noMaterialAttached)).toBeInTheDocument();
  expect(
    screen.getByRole("link", { name: /Method.*sqlite\.org/ }),
  ).toHaveAttribute("href", "https://sqlite.org/atomiccommit.html");
  const manuscript = screen.getByRole("textbox", { name: en.manuscript });
  change(manuscript, "Read [Other](https://example.org/other).");
  expect(
    screen.getByRole("link", { name: /Other.*example\.org/ }),
  ).toBeVisible();
  expect(screen.queryByRole("link", { name: /Method/ })).toBeNull();
  change(manuscript, "No links remain.");
  expect(screen.getByText(en.noDraftLinks)).toBeVisible();
  expect(screen.queryByRole("link", { name: /Other/ })).toBeNull();
  expect(router.state.location.search).toBe("?tab=Sources");
});

it("uses locale conventions for labels, interpolation and direction", async () => {
  await setLocale("ja");
  const { unmount } = renderWithProviders(
    <LinksInDraft text="[方法](https://example.org/method)" />,
  );
  expect(
    screen.getByRole("heading", { name: "この草稿のリンク" }),
  ).toBeInTheDocument();
  expect(
    screen.getByText("未確認。現在の本文から読み取りました。取得は行っていません。"),
  ).toBeVisible();
  expect(
    screen.getByRole("button", { name: "リンクをコピー: 方法" }),
  ).toBeInTheDocument();
  unmount();
  await setLocale("ar");
  const { unmount: unmountAr } = renderWithProviders(
    <LinksInDraft text="[طريقة](https://example.org/method)" />,
  );
  expect(
    screen.getByRole("heading", { name: "الروابط في هذه المسودة" }),
  ).toBeInTheDocument();
  expect(
    screen.getByRole("button", { name: "نسخ الرابط: طريقة" }),
  ).toBeInTheDocument();
  expect(document.documentElement.dir).toBe("rtl");
  unmountAr();
  await setLocale("en");
});
