import { Code, ConnectError, type ConnectRouter } from "@connectrpc/connect";
import { ChangeFeedService } from "@vrooli/proto-types/live-change/v1/change_feed_pb";

export type LiveChangesMode = "unsupported" | "live";

export interface WatchCall {
  after: string;
  aborted: boolean;
  respond(cursor: string): void;
  fail(code: Code, message?: string): void;
  reject(error: Error): void;
}

/** A controllable ChangeFeedService for behavior tests. */
export class FakeLiveChanges {
  mode: LiveChangesMode;
  readonly calls: WatchCall[] = [];

  constructor(mode: LiveChangesMode = "unsupported") {
    this.mode = mode;
  }

  routes = (router: ConnectRouter): void => {
    router.service(ChangeFeedService, {
      watchChanges: ({ after }, context) => {
        let settled = false;
        let resolve!: (value: { cursor: string }) => void;
        let reject!: (error: Error) => void;
        const answer = new Promise<{ cursor: string }>((done, fail) => {
          resolve = done;
          reject = fail;
        });
        const call: WatchCall = {
          after,
          aborted: false,
          respond(cursor) {
            if (settled) return;
            settled = true;
            resolve({ cursor });
          },
          fail(code, message = "The change feed refused.") {
            if (settled) return;
            settled = true;
            reject(new ConnectError(message, code));
          },
          reject(error) {
            if (settled) return;
            settled = true;
            reject(error);
          },
        };
        const abort = (): void => {
          call.aborted = true;
          if (settled) return;
          settled = true;
          reject(new ConnectError("Aborted", Code.Canceled));
        };
        if (context.signal.aborted) abort();
        else context.signal.addEventListener("abort", abort, { once: true });
        this.calls.push(call);
        if (this.mode === "unsupported") call.fail(Code.Unimplemented, "The change feed is not available.");
        return answer;
      },
    });
  };
}
