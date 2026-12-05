import { CardGrid, type CardGridProps } from "./CardGrid";

/** A grid of cards needs children, and JSON args cannot carry elements: each string in `children` becomes one card, and a single string is one card. */
export function Records({
  args,
}: {
  args: Omit<CardGridProps, "children"> & { children: string | string[] };
}) {
  const { children, ...props } = args;
  return (
    <CardGrid {...props}>
      {[children].flat().map((record, index) => (
        <article key={index}>{record}</article>
      ))}
    </CardGrid>
  );
}
