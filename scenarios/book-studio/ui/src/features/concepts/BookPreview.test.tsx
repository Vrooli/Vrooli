import { fireEvent, render } from "@testing-library/react";
import { expect, it } from "vitest";

import { BookPreview } from "./BookPreview";

it("prefers attached art, then tries page one, then typesets the title", () => {
  const { container } = render(<BookPreview title="Birding Field Notes" src="/cover.png" editionId="draft" />);
  const image = () => container.querySelector("img")!;
  expect(image().src).toContain("/cover.png");
  fireEvent.error(image());
  expect(image().src).toContain("/editions/draft/preview.jpg");
  fireEvent.error(image());
  expect(image()).toBeNull();
  expect(container.querySelector(".cover-blank")).toHaveTextContent("Birding Field Notes");
});

it("uses a PDF preview immediately without an attached cover", () => {
  const { container } = render(<BookPreview title="Workbook" thumbnail={null} editionId="draft" />);
  expect(container.querySelector("img")?.src).toContain("/editions/draft/preview.jpg");
});
