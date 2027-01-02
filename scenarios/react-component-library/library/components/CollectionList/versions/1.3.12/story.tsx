import { CollectionList, type CollectionListProps } from "./CollectionList";

type Row = Record<string, unknown>;
type CollectionStoryArgs = Omit<CollectionListProps<Row, readonly Row[]>, "items" | "error"> & {
  items: readonly Row[];
  /** The failure message; the specimen adds the retry handler a story cannot carry. */
  error?: string;
};

const noop = () => undefined;

/**
 * Callbacks cannot be story args, so the specimen supplies the inert ones the list needs: an
 * `onChange` that makes the selection controlled, a `run` for each action, and the retry of the
 * error whose message the story gives. Every other arg is forwarded unchanged.
 */
export function Collection({ args }: { args: CollectionStoryArgs }) {
  const { items, selection, actions, error, ...props } = args;
  return (
    <CollectionList
      {...props}
      items={items as never}
      selection={selection && { ...selection, onChange: noop }}
      actions={actions?.map((action) => ({ ...action, run: noop }))}
      error={error ? { message: error, onRetry: noop } : undefined}
    />
  );
}
