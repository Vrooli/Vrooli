import { act } from "@testing-library/react";
import axe from "axe-core";
import { expect } from "vitest";

/** One line for each barrier, so a failure can be read. */
export async function expectNoA11yViolations(container: Element): Promise<void> {
  // Let layout effects position menus and resolve thumbnails before axe
  // takes its snapshot. An animation can also finish during the scan.
  await act(() => new Promise<void>((resolve) => requestAnimationFrame(() => resolve())));
  await act(async () => {
    const { violations } = await axe.run(container);
    expect(violations.flatMap(({ id, nodes }) => nodes.map(({ html }) => `${id}: ${html.slice(0, 160)}`))).toEqual([]);
  });
}
