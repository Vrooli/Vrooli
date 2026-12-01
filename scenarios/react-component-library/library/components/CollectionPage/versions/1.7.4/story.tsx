import { CollectionPage, type CollectionPageProps } from "./CollectionPage";

const noop = () => undefined;

/** The filter query and the mobile back button exist only when their handlers do, and args cannot carry handlers. */
export function WithHandlers({ args }: { args: CollectionPageProps }) {
  return (
    <CollectionPage
      {...args}
      onQueryChange={noop}
      onFilterSubmit={noop}
      onMobilePaneChange={noop}
    />
  );
}
