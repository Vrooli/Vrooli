import {
  GoogleAccountConnect,
  type GoogleAccountCandidate,
  type GoogleAccountConnectProps,
  type GoogleAccountProfile,
  type GoogleAccountReturn,
  type GoogleAccountStep,
} from "./GoogleAccountConnect";

type StoryArgs = Omit<
  GoogleAccountConnectProps,
  | "onSaveProfile"
  | "onStartAuthorization"
  | "onRefreshCandidates"
  | "onConnectAccount"
  | "onClose"
  | "onDone"
>;

const noop = () => undefined;
const respond = async () => undefined;

/** Story specimen that supplies inert callbacks while preserving caller-provided state. */
export function Connect({ args }: { args: StoryArgs }) {
  return (
    <GoogleAccountConnect
      callbackUri={args.callbackUri}
      profileId={args.profileId}
      profile={args.profile as GoogleAccountProfile | null | undefined}
      profileLoading={args.profileLoading}
      candidates={(args.candidates ?? []) as GoogleAccountCandidate[]}
      candidatesLoading={args.candidatesLoading}
      oauthReturn={args.oauthReturn as GoogleAccountReturn | undefined}
      busy={args.busy}
      pendingAction={args.pendingAction}
      error={args.error}
      notice={args.notice}
      initialStep={args.initialStep as GoogleAccountStep | undefined}
      strings={args.strings}
      className={args.className}
      onSaveProfile={respond}
      onStartAuthorization={respond}
      onRefreshCandidates={respond}
      onConnectAccount={async () => ({
        connectionId: "gmail-demo",
        mailBound: true,
        mailAccountId: "mail-demo",
      })}
      onClose={noop}
      onDone={noop}
    />
  );
}
