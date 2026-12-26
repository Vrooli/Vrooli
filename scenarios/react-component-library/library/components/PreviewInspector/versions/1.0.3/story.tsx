import { PreviewInspector } from "./PreviewInspector";

type StoryProps = { args: { title?: string; description?: string; children?: string } };

/** An inspector the reader can dismiss: the close callback cannot travel in args. */
export function Closable({ args }: StoryProps) {
  return <PreviewInspector {...args} onClose={() => undefined} />;
}
