import { FilePreview, type FilePreviewProps } from "./FilePreview";

const noop = () => undefined;

/** Each action button only exists when the caller supplies its handler, so this forwards args and supplies all three. */
export function WithHandlers({ args }: { args: FilePreviewProps }) {
  return <FilePreview {...args} onOpen={noop} onDownload={noop} onRemove={noop} />;
}
