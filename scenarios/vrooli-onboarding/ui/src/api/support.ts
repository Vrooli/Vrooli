import { type CallOptions, createClient, type Transport } from "@connectrpc/connect";
import { AccountService, SupportService } from "@vrooli/proto-types/vrooli-onboarding/v1/support/support_pb";
import { LOCAL, ownAnswer } from "./answer";

/** The one sign-in to vrooli.com, and what was paid with it. Both belong to the computer this product runs on. */
export function supportApi(transport: Transport) {
  const account = createClient(AccountService, transport);
  const support = createClient(SupportService, transport);
  const own = ownAnswer(LOCAL);
  const target = LOCAL;
  return {
    account: async (options?: CallOptions) => own(await account.getAccount({ target }, options)),
    /** The sign-in itself happens on the website. Nothing a person types there passes through here. */
    startSignIn: async (browserHere: boolean) => own(await account.startSignIn({ target, browserHere })),
    signIn: async (attemptId: string, options?: CallOptions) => own(await account.getSignIn({ target, attemptId }, options)).state,
    signOut: async () => own(await account.signOut({ target })),
    support: async (options?: CallOptions) => own(await support.getSupport({ target }, options)),
    refresh: async () => own(await support.refreshSupport({ target })),
    invitation: async (answer: { seen?: boolean; neverAgain?: boolean }) => own(await support.setInvitation({ target, ...answer })),
  };
}
