import { useState } from "react";
import { StoryPalette, type StoryPaletteItem } from "./StoryPalette";

/** The palette is controlled: a selection only moves when the caller keeps it, so this keeps it. */
export function Selecting({
  args,
}: {
  args: { stories: StoryPaletteItem[]; selectedId?: string };
}) {
  const [selectedId, setSelectedId] = useState(args.selectedId ?? "");
  return <StoryPalette stories={args.stories} selectedId={selectedId} onSelect={setSelectedId} />;
}
