import { houses, kinds, places, type World } from "@vrooli/house-world";
import { type ReactNode, useEffect, useMemo, useState } from "react";
import { type HousePackage, NOTHING, PictureContext, type Scene } from "../hooks/usePicture";

const loadHouse = async (): Promise<HousePackage> => {
  const react = await import("@vrooli/house-world/react");
  return { houses, kinds, places, ...react };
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
