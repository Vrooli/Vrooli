import axe from "axe-core";
import { expect } from "vitest";

/** One line for each barrier, so a failure can be read. */
export async function expectNoA11yViolations(container: Element): Promise<void> {
  const { violations } = await axe.run(container);
  expect(violations.flatMap(({ id, nodes }) => nodes.map(({ html }) => `${id}: ${html.slice(0, 160)}`))).toEqual([]);
}
