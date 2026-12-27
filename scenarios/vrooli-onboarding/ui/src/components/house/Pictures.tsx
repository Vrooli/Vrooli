import type { KindId, Shape, ThumbSpec, WorldChoice } from "@vrooli/house-world";
import type { App } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import type { Want } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { usePicture } from "../../hooks/usePicture";
import { roomSpec } from "../../lib/house";

interface PictureProps {
  thumb: ThumbSpec;
  width: number;
  height: number;
  /** Stands in while the drawing is missing. */
  letter?: string;
}

/** A small drawing made by the house itself. Decoration: the name always stands next to it. */
function Picture({ thumb, width, height, letter }: PictureProps) {
  const { house, world } = usePicture();
  if (!house) return <span className="picture blank" aria-hidden="true">{letter}</span>;
  return <span className="picture" aria-hidden="true"><house.Thumb world={world} thumb={thumb} width={width} height={height} /></span>;
}

export function RoomPicture({ app, width = 58, height = 44 }: { app: App; width?: number; height?: number }) {
  const { id, kind, iconUrl } = roomSpec(app);
  return <Picture thumb={{ type: "room", room: { id, kind, iconUrl } }} width={width} height={height} letter={app.name.slice(0, 1)} />;
}

export const KindPicture = ({ app, kind }: { app: App; kind: string }) => (
  <Picture thumb={{ type: "room", room: { ...roomSpec(app), kind: kind as ReturnType<typeof roomSpec>["kind"] } }} width={110} height={66} />
);

/** The room a wish would add. */
export const WantPicture = ({ want: { appId, appName, room } }: { want: Want }) => (
  <Picture thumb={{ type: "room", room: { id: appId, kind: (room?.kind || "study") as KindId } }} width={150} height={84} letter={appName.slice(0, 1)} />
);

export const ShapePicture = ({ shape, world }: { shape: Shape; world: WorldChoice }) => <Picture thumb={{ type: "world", world, shape }} width={76} height={52} />;

export const WorldPicture = ({ world, width = 132, height = 92 }: { world: WorldChoice; width?: number; height?: number }) => (
  <Picture thumb={{ type: "world", world }} width={width} height={height} />
);
