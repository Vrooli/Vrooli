import { createContext, useContext } from "react";

import {
  httpChannelSetupStatusProvider,
  type ChannelSetupStatusProvider,
} from "../../api/channelSetup";

/**
 * The provider every setup surface reads from.
 *
 * The default talks to the published status endpoint. Tests, offline demos and
 * any future in-page simulator substitute their own by wrapping the surface:
 *
 *     <ChannelSetupStatusProviderContext.Provider value={provider}>
 *
 * Keeping the seam here (rather than a module-level setter) means a test can
 * never leak its provider into another test's render.
 */
export const ChannelSetupStatusProviderContext = createContext<ChannelSetupStatusProvider>(
  httpChannelSetupStatusProvider,
);

/** The active status provider. */
export function useChannelSetupStatusProvider(): ChannelSetupStatusProvider {
  return useContext(ChannelSetupStatusProviderContext);
}
