// [REQ:SEO-STRATEGY]
// [REQ:SEO-DISCOVERY]
import { describe, expect, it } from "vitest";
import { views, discover, destination } from "./app/strategy.js";
const context = () => ({
  action: () => 1,
  list: () => [],
  projects: [],
  project: { name: "<script>bad()</script>", url: "https://shop.example/v1" },
  strategy: {
    goal: "Try",
    active: 0,
    path: [
      {
        name: "Check",
        open: 1,
        checks: [
          {
            id: "try",
            state: "unknown",
            signal: "journey",
            label: "Try",
            seen: "<img src=x onerror=bad()>",
          },
        ],
      },
    ],
    question: "Ready?",
  },
});
describe("Strategy", () => {
  it("escapes names and evidence across views", () => {
    for (const render of Object.values(views)) {
      const html = render(context());
      expect(html).not.toMatch(/<script>|<img src=x/);
      expect(html.length).toBeGreaterThan(80);
    }
  });
  it("keeps distinct pages and merges anchors and discovered duplicates", () => {
    const c = context();
    c.capture = {
      url: c.project.url,
      links: [
        { href: "/own" },
        { href: "javascript:alert(1)" },
        { href: "https://publisher.example/view#a" },
        { href: "https://publisher.example/view#b" },
        { href: "https://publisher.example/view?id=2" },
      ],
    };
    c.list = () => [
      { key: "saved", data: { url: "https://publisher.example/view" } },
    ];
    expect(discover(c).map((x) => x.url)).toEqual([
      "https://publisher.example/view",
      "https://publisher.example/view?id=2",
    ]);
    expect(() =>
      destination("https://user:secret@publisher.example/"),
    ).toThrow();
  });
});
describe("Publisher discovery", () => {
  it("surfaces relevant citations and limits exploration to the active property and buyer question", () => {
    const c = context();
    c.project.url = "https://classes.example/biology";
    c.strategy.question = "Where can students watch birds?";
    c.capture = {
      url: "https://old.example/",
      links: [{ href: "https://retired.example" }],
    };
    c.list = (kind) =>
      kind === "answer"
        ? [
            {
              updatedAt: "2026-12-10",
              data: {
                question: c.strategy.question,
                citation: "https://field.example/contribute",
                engine: "Bird guide",
              },
            },
            {
              updatedAt: "2026-12-01",
              data: {
                question: "Obsolete question",
                citation: "https://old.example/",
              },
            },
          ]
        : [];
    const leads = discover(c);
    expect(leads).toHaveLength(1);
    expect(leads[0].fit).toContain(c.strategy.question);
    expect(leads[0].next).toContain(c.project.url);
    expect(leads[0].kind).toEqual("Possible contribution");
  });
  it("prioritizes a relevant public contribution path over a paid page and ignores same-site links", () => {
    const c = context();
    c.capture = {
      url: c.project.url,
      links: [
        { href: "https://paper.example/sponsored" },
        { href: "https://board.example/submit" },
        { href: "https://www.shop.example/promotion" },
      ],
    };
    expect(discover(c).map((x) => x.kind)).toEqual([
      "Possible contribution",
      "Paid route · hold",
    ]);
  });
});
