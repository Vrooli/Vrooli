import { useQueryClient } from "@tanstack/react-query";
import { screen } from "@testing-library/react";
import { expect, it } from "vitest";
import { renderWithProviders } from "./index";

function CachedTitle({ draft }: { draft: string }) {
  const title = useQueryClient().getQueryData<string>(["title", draft]);
  return <h1>{title ?? "Untitled"}</h1>;
}

it("retains the scenario query client when rerendering a different draft", () => {
  const { queryClient, rerender } = renderWithProviders(
    <CachedTitle draft="first" />,
  );
  queryClient.setQueryData(["title", "second"], "Review copy");
  rerender(<CachedTitle draft="second" />);
  expect(screen.getByRole("heading")).toHaveTextContent("Review copy");
});
