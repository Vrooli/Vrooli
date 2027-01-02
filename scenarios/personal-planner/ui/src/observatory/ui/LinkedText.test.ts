import { describe, expect, it } from "vitest";
import { linkParts } from "./LinkedText";

describe("linkParts", () => {
  it("links full addresses and keeps sentence punctuation as text", () => {
    expect(linkParts("Open https://vrooli.com/pricing?x=1. Then check.")).toEqual([
      { text: "Open " },
      { text: "https://vrooli.com/pricing?x=1", href: "https://vrooli.com/pricing?x=1" },
      { text: ". Then check." },
    ]);
  });

  it("links bare hosts on common domains with https", () => {
    expect(linkParts("Read vrooli.com/sitemap.xml, then www.example.org")).toEqual([
      { text: "Read " },
      { text: "vrooli.com/sitemap.xml", href: "https://vrooli.com/sitemap.xml" },
      { text: ", then " },
      { text: "www.example.org", href: "https://www.example.org" },
    ]);
  });

  it("leaves e-mail addresses, file names and plain text alone", () => {
    expect(linkParts("Mail ops@vrooli.com about LEDGER.md")).toEqual([{ text: "Mail ops@vrooli.com about LEDGER.md" }]);
    expect(linkParts("")).toEqual([]);
  });
});
