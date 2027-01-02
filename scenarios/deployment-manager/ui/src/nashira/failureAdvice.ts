import { Code, ConnectError } from "@connectrpc/connect";

export function failureAdvice(error: Error, unconfirmed?: string) {
  const code = error instanceof ConnectError ? error.code : undefined;
  switch (code) {
    case Code.Unauthenticated:
      return "Your session needs attention. Sign in to the workspace, then try again.";
    case Code.PermissionDenied:
      return "This account needs permission for this action. Ask your workspace owner for access.";
    case Code.ResourceExhausted:
      return "Capacity is limited. Wait for work to finish before retrying.";
    case Code.Aborted:
      return "This changed elsewhere. Refresh to review the saved version.";
    case Code.DeadlineExceeded:
    case Code.Unavailable:
      return (
        unconfirmed ??
        "The service didn’t confirm the request. Check the connection and refresh the saved status."
      );
    case Code.Internal:
    case Code.Unknown:
      return (
        unconfirmed ??
        "The service couldn’t finish the request. Try again in a moment."
      );
    default:
      return error instanceof ConnectError ? error.rawMessage : error.message;
  }
}

export function needsLinuxSigner(error: unknown) {
  if (error instanceof ConnectError && error.code !== Code.FailedPrecondition)
    return false;
  return (
    error instanceof Error &&
    /no current enabled Linux signing identity|configure a managed Linux signing key|configure the full managed Linux signing fingerprint/i.test(
      error.message,
    )
  );
}

export function needsWindowsSigner(error: unknown) {
  if (error instanceof ConnectError && error.code !== Code.FailedPrecondition)
    return false;
  return (
    error instanceof Error &&
    /no current enabled Windows signing identity|Windows release signing requires|Windows release profile requires|Windows timestamp server|certificate store thumbprint/i.test(
      error.message,
    )
  );
}
