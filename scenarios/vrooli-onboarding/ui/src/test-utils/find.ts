import { screen, within } from "@testing-library/react";

/** Everything is found by its words, as a person does. */
export const title = (name: string | RegExp) => screen.findByRole("heading", { level: 1, name });
export const button = (name: string | RegExp) => screen.findByRole("button", { name });
export const link = (name: string | RegExp) => screen.findByRole("link", { name });
const itemAround = (element: HTMLElement): HTMLElement => {
  const item = element.closest("li");
  if (!item) throw new Error("This stands in no list");
  return item;
};
/** The row of a list that starts with this name. */
export const row = async (name: string) => within(itemAround(await screen.findByRole("link", { name: new RegExp(`^${name}`) })));
/** A row without a link. */
export const line = async (words: string | RegExp) => within(itemAround(await screen.findByText(words, { ignore: "script, style, [hidden]" })));
