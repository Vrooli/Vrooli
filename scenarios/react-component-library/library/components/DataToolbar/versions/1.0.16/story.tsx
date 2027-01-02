import { DataToolbar, type DataToolbarProps } from "./DataToolbar";

const noop = () => undefined;

/**
 * Refresh, Export and Columns appear only when the toolbar is given handlers for them, and a
 * handler cannot be a story arg. The specimen supplies inert ones and forwards every arg.
 */
export function Toolbar({ args }: { args: DataToolbarProps }) {
  return <DataToolbar onRefresh={noop} onExport={noop} onColumns={noop} {...args} />;
}
