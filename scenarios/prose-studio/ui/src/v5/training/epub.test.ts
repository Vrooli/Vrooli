import { describe, expect, it } from "vitest";
import { epubText } from "./epub";
import { importCopy } from "./importCopy";
import { makeEpub, zipBytes } from "./epubTest";

const copy = importCopy("en");
const container = `<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="EPUB/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`;
const opf = (refs: string[]) => `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata/><manifest><item id="c1" href="text/ch1.xhtml" media-type="application/xhtml+xml"/><item id="c2" href="text/ch2.xhtml" media-type="application/xhtml+xml"/></manifest><spine>${refs.map((id) => `<itemref idref="${id}"/>`).join("")}</spine></package>`;

describe("EPUB import safety and extraction", () => {
  it("extracts spine order, nested paragraphs and line breaks", async () => {
    const buffer = await zipBytes([
      { name: "mimetype", text: "application/epub+zip" },
      { name: "META-INF/container.xml", text: container },
      { name: "EPUB/book.opf", text: opf(["c2", "c1"]) },
      {
        name: "EPUB/text/ch1.xhtml",
        text: `<?xml version="1.0"?><html xmlns="http://www.w3.org/1999/xhtml"><body><h1>One</h1><p>First <em>paragraph</em>.<br/>Still one.</p><p>Second</p></body></html>`,
      },
      {
        name: "EPUB/text/ch2.xhtml",
        text: `<?xml version="1.0"?><html xmlns="http://www.w3.org/1999/xhtml"><body><script>ignored()</script><p>Chapter two &amp; more.</p></body></html>`,
      },
    ]);
    await expect(epubText(buffer, copy)).resolves.toBe(
      "Chapter two & more.\n\nOne\n\nFirst paragraph. Still one.\n\nSecond",
    );
  });

  it("reads deflated EPUB parts and plain fixture chapters", async () => {
    const buffer = await makeEpub(["First.\n\nInside one paragraph?", "Second."], {
      deflate: true,
    });
    await expect(epubText(buffer, copy)).resolves.toBe(
      "First. Inside one paragraph?\n\nSecond.",
    );
  });

  it("rejects unreadable, unsafe, empty and oversized archives", async () => {
    await expect(epubText(new Uint8Array([1, 2, 3]).buffer, copy)).rejects.toThrow(
      copy.epubInvalid,
    );
    await expect(
      epubText(
        await zipBytes([
          { name: "../escape", text: "x" },
          { name: "META-INF/container.xml", text: container },
        ]),
        copy,
      ),
    ).rejects.toThrow(copy.epubUnsafe);
    await expect(
      epubText(await zipBytes([{ name: "README", text: "x" }]), copy),
    ).rejects.toThrow(copy.epubInvalid);
    await expect(
      epubText(
        await zipBytes([
          { name: "mimetype", text: "application/epub+zip" },
          { name: "META-INF/container.xml", text: container },
          {
            name: "EPUB/book.opf",
            text: `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf"><metadata/><manifest/><spine/></package>`,
          },
        ]),
        copy,
      ),
    ).rejects.toThrow(copy.epubEmpty);
    const many = Array.from({ length: 513 }, (_, index) => ({
      name: `part-${String(index)}.txt`,
      text: "x",
    }));
    await expect(epubText(await zipBytes(many), copy)).rejects.toThrow(
      copy.epubUnsafe,
    );
    await expect(
      epubText(new ArrayBuffer(20 * 1024 * 1024 + 1), copy),
    ).rejects.toThrow(copy.fileTooLarge);
  });
});
