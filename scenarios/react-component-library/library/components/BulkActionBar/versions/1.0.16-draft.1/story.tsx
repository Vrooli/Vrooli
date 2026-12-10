import { BulkActionBar, type BulkActionBarProps } from "./BulkActionBar";

const noop = () => undefined;

/**
 * Callbacks cannot be story args. The bar renders Select all and Clear only when it is given
 * handlers for them, so the specimen supplies inert ones and forwards every arg unchanged.
 */
export function Bar({ args }: { args: BulkActionBarProps }) {
  return <BulkActionBar onClear={noop} onSelectAll={noop} {...args} />;
}
