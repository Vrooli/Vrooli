import { MarkdownRenderer } from "@vrooli/react-component-library/markdown-renderer/0";
import { openExternalMarkdownLink } from "@/lib/markdownLinks";
import { GETTING_STARTED_CONTENT } from "./content/gettingStarted";

export function GettingStarted() {
  return (
    <div className="h-full overflow-y-auto">
      <div className="max-w-4xl mx-auto p-6">
        <MarkdownRenderer content={GETTING_STARTED_CONTENT} onLinkClick={openExternalMarkdownLink} />
      </div>
    </div>
  );
}
