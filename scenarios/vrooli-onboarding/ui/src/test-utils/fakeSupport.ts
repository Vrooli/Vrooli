import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError, type ConnectRouter } from "@connectrpc/connect";
import { AccountService, GetAccountResponseSchema, GetSupportResponseSchema, SignInState, SupportService } from "@vrooli/proto-types/vrooli-onboarding/v1/support/support_pb";
import type { Computer } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";

export interface FakeSupportOptions {
  /** There is something to pay for. */
  amounts?: boolean;
  /** Paid already, once or with a plan. */
  supporter?: "support" | "plan";
  /** The website has a payment that this computer has not seen yet. */
  paid?: boolean;
  balloon?: boolean;
  signedIn?: boolean;
  /** The website or the key store does not answer. */
  accountTrouble?: string;
  /** The website gives a code, for any device. */
  code?: boolean;
  /** What a person does on the website. Nothing, unless told otherwise. */
  signIn?: "yes" | "no" | "late";
  /** The person needs a moment for that. */
  slow?: boolean;
}

const ANSWERS = { yes: SignInState.DONE, no: SignInState.REFUSED, late: SignInState.EXPIRED };
export const SIGN_IN_PAGE = "https://site.example/sign-in/made-up";

/** The one account of this computer, and what was paid with it. */
export class FakeSupport {
  signedIn: boolean;
  supporter: string;
  mayInvite: boolean;
  /** Everything the balloon was told. */
  readonly invitations: { seen: boolean; neverAgain: boolean }[] = [];
  readonly started: { browserHere: boolean }[] = [];

  private looks = 0;

  constructor(private readonly options: FakeSupportOptions, private readonly computer: () => Computer) {
    this.signedIn = options.signedIn ?? options.supporter !== undefined;
    this.supporter = options.supporter ?? "";
    this.mayInvite = options.balloon ?? false;
  }

  private account = () => create(GetAccountResponseSchema, { computer: this.computer(), signedIn: this.signedIn, email: this.signedIn ? "dana@example.com" : "", trouble: this.options.accountTrouble });
  private support = () => create(GetSupportResponseSchema, {
    computer: this.computer(), supporter: this.supporter !== "", through: this.supporter, mayInvite: this.mayInvite, signedIn: this.signedIn,
    amounts: this.options.amounts || this.options.balloon ? ["$5", "$12", "$25"].map((label, i) => ({ id: `amount-${i}`, label, payUrl: `https://site.example/pay/${i}` })) : [],
  });

  routes = (router: ConnectRouter): void => {
    router.service(AccountService, {
      getAccount: this.account,
      startSignIn: ({ browserHere }) => {
        if (this.signedIn) throw new ConnectError("this computer is already signed in. Sign out first", Code.AlreadyExists);
        this.started.push({ browserHere });
        return { computer: this.computer(), attemptId: "attempt-1", signInUrl: SIGN_IN_PAGE, code: browserHere && !this.options.code ? "" : "KITE-4821", expiresAt: timestampFromDate(new Date(Date.now() + 600_000)) };
      },
      getSignIn: () => {
        const waits = this.options.slow && this.looks < 2;
        this.looks += 1;
        const state = !waits && this.options.signIn ? ANSWERS[this.options.signIn] : SignInState.WAITING;
        if (state === SignInState.DONE) this.signedIn = true;
        return { computer: this.computer(), state };
      },
      signOut: () => { this.signedIn = false; return this.account(); },
    });
    router.service(SupportService, {
      getSupport: this.support,
      refreshSupport: () => {
        if (this.signedIn && this.options.paid) this.supporter = "support";
        return this.support();
      },
      setInvitation: ({ seen, neverAgain }) => {
        this.invitations.push({ seen, neverAgain });
        this.mayInvite = false;
        return this.support();
      },
    });
  };
}
