import { SearchResults } from "./SearchResults";

type Args = Parameters<typeof SearchResults>[0];

/** The retry button only exists when the caller supplies a handler, so this forwards args and adds one. */
export function Retryable({ args }: { args: Args }) {
  return <SearchResults {...args} onRetry={() => undefined} />;
}
