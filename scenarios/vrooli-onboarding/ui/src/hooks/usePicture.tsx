import type { HouseSpec, NoteSpec, RoomSpec, View, World } from "@vrooli/house-world";
import { createContext, type ReactNode, useContext, useEffect, useMemo, useState } from "react";

export type HousePackage = typeof import("@vrooli/house-world") & typeof import("@vrooli/house-world/react");

/** What a screen wants the picture to show. Leaving the screen takes it back. */
export interface Scene {
  view?: View;
  /** Rooms in a gold frame. */
  spot?: string[];
  /** The other rooms go quiet. */
  only?: boolean;
  /** An app that is not here yet, drawn where it would go. */
  preview?: RoomSpec;
  /** Another house than the one that stands here, for as long as this screen is open. */
  house?: Pick<HouseSpec, "shape" | "rooms">;
  /** The stars of the constellation. */
  stars?: boolean;
  /** What the computer itself has, beside the house. */
  annex?: boolean;
  /** What was found, written where it stands. The page says the same. */
  notes?: NoteSpec[];
  /** A balloon goes by. */
  balloon?: boolean;
  /** The doors are shut. */
  closed?: boolean;
  /** No light is on. */
  dark?: boolean;
}

interface PictureApi {
  /** Absent while it loads, and for good when it cannot load. Every screen works without it. */
  house?: HousePackage;
  /** It will not come any more. */
  missing: boolean;
  world: World | null;
  setWorld: (world: World | null) => void;
  scene: Scene;
  setScene: (scene: Scene) => void;
}

const NOTHING: Scene = {};
const PictureContext = createContext<PictureApi | undefined>(undefined);

const loadHouse = async (): Promise<HousePackage> => {
  const [plain, react] = await Promise.all([import("@vrooli/house-world"), import("@vrooli/house-world/react")]);
  return { ...plain, ...react };
};

export function PictureProvider({ children, load = loadHouse }: { children: ReactNode; load?: () => Promise<HousePackage> }) {
  const [house, setHouse] = useState<HousePackage>();
  const [missing, setMissing] = useState(false);
  const [world, setWorld] = useState<World | null>(null);
  const [scene, setScene] = useState<Scene>(NOTHING);
  useEffect(() => {
    let wanted = true;
    load().then((loaded) => { if (wanted) setHouse(loaded); }, () => { if (wanted) setMissing(true); });
    return () => { wanted = false; };
  }, [load]);
  const value = useMemo(() => ({ house, missing, world, setWorld, scene, setScene }), [house, missing, world, scene]);
  return <PictureContext.Provider value={value}>{children}</PictureContext.Provider>;
}

export function usePicture(): PictureApi {
  const picture = useContext(PictureContext);
  if (!picture) throw new Error("usePicture needs a PictureProvider above it");
  return picture;
}

/** Say what the picture should show for as long as this screen is open. */
export function useScene(scene: Scene): void {
  const { setScene } = usePicture();
  const key = JSON.stringify(scene);
  useEffect(() => {
    setScene(JSON.parse(key) as Scene);
    return () => { setScene(NOTHING); };
  }, [key, setScene]);
}
