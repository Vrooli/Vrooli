import type { WorldChoice } from "@vrooli/house-world";
import type { GetHouseResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/house/house_pb";
import { createContext, useContext } from "react";

export interface WorldApi {
  data?: GetHouseResponse;
  /** The look that is kept. */
  own: WorldChoice;
  /** The look on screen: one being held up, one staying for the night, or your own. */
  shown: WorldChoice;
  overnight: boolean;
  /** A look that stayed for a night and is gone since. */
  wentHome?: WorldChoice;
  /** That was said now, so nobody says it again. */
  saidWentHome: () => void;
  /** Hold a look up without keeping it. Nothing puts it down again. */
  hold: (world: WorldChoice | undefined) => void;
  /** Keep a look, or let it stay until morning. */
  keep: (world: WorldChoice, onlyTry?: boolean) => void;
}

export const WorldContext = createContext<WorldApi | undefined>(undefined);

export function useWorld(): WorldApi {
  const world = useContext(WorldContext);
  if (!world) throw new Error("useWorld needs a WorldProvider above it");
  return world;
}
