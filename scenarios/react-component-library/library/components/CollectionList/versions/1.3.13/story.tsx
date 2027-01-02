import { useState } from "react";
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

// A real bounded host with a toolbar exercises the entire sizing chain,
// including the context-menu host between the list and its scroll region.
const conversations = Array.from({ length: 500 }, (_, index) => ({
  id: String(index),
  title: `Conversation ${index + 1}`,
  description:
    index === 0
      ? "The staging build passed its smoke tests. Two changes still need review before the release can proceed. The desktop installer now signs its update manifest, and the recovery flow checks for a matching session before it opens a terminal. Review the build report and confirm which release channel should receive this update."
      : "Review the release target before continuing",
  meta: "Deployment · 3 minutes ago",
}));

export function BoundedQueue() {
  const [current, setCurrent] = useState(conversations[0]);
  return (
    <div style={{ height: 360 }}>
      <CollectionList
        appearance="rows"
        label="Conversations"
        currentKey={current.id}
        items={conversations}
        onOpen={setCurrent}
        virtualize={{ estimateItemHeight: 92, overscan: 4 }}
        toolbar={
          <article
            aria-label={current.title}
            style={{ maxBlockSize: 112, overflow: "auto" }}
            tabIndex={0}
          >
            <strong>{current.title}</strong>
            <p>{current.description}</p>
          </article>
        }
      />
    </div>
  );
}
