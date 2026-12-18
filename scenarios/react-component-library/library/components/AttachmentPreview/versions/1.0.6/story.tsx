import { AttachmentPreview, type AttachmentPreviewProps } from "./AttachmentPreview";

const noop = () => undefined;

/** Every action button only exists when the caller supplies its handler, so this forwards args and supplies them all. */
export function WithHandlers({ args }: { args: AttachmentPreviewProps }) {
  return (
    <AttachmentPreview
      {...args}
      onOpen={noop}
      onDownload={noop}
      onRemove={noop}
      onRetry={noop}
      onCancel={noop}
    />
  );
}
