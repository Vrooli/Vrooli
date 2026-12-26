import { Code, ConnectError, type Transport } from "@connectrpc/connect";
import type { OwnerDoor } from "@vrooli/compute-ui";

/**
 * Through the tunnel even looking needs a proof of who it is, and a sign-in's
 * proof lasts minutes. An answer that is refused for want of it renews the proof and asks
 * once more. Without a sign-in to renew, it ends as refused and the page says so.
 */
export function renewing(transport: Transport, door: Pick<OwnerDoor, "session">): Transport {
  // A page asks for several things at once, and one renewal serves them all.
  let asked: Promise<boolean> | undefined;
  const renew = () => {
    asked ??= door.session().then((session) => session?.state === "proven").finally(() => { asked = undefined; });
    return asked;
  };
  return {
    stream: transport.stream.bind(transport),
    unary: async (...call) => {
      try {
        return await transport.unary(...call);
      } catch (error) {
        if (!(error instanceof ConnectError) || error.code !== Code.Unauthenticated || !await renew()) throw error;
        return transport.unary(...call);
      }
    },
  };
}
