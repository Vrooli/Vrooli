import { Code, ConnectError } from "@connectrpc/connect";
import type { TFunction } from "i18next";

import { ApiError, DeviceControlApiError } from "../api/client";
import { strings } from "../consts/strings";

const CONNECT_ERROR_KEYS = {
  [Code.Canceled]: strings.errors.canceled,
  [Code.Unknown]: strings.errors.unknown,
  [Code.InvalidArgument]: strings.errors.invalid_argument,
  [Code.DeadlineExceeded]: strings.errors.deadline_exceeded,
  [Code.NotFound]: strings.errors.not_found,
  [Code.AlreadyExists]: strings.errors.already_exists,
  [Code.PermissionDenied]: strings.errors.permission_denied,
  [Code.ResourceExhausted]: strings.errors.resource_exhausted,
  [Code.FailedPrecondition]: strings.errors.failed_precondition,
  [Code.Aborted]: strings.errors.aborted,
  [Code.OutOfRange]: strings.errors.out_of_range,
  [Code.Unimplemented]: strings.errors.unimplemented,
  [Code.Internal]: strings.errors.internal,
  [Code.Unavailable]: strings.errors.unavailable,
  [Code.DataLoss]: strings.errors.data_loss,
  [Code.Unauthenticated]: strings.errors.unauthenticated,
} as const satisfies Record<Code, string>;

type ErrorKey = (typeof CONNECT_ERROR_KEYS)[Code];

const API_ERROR_CODE_KEYS: Record<string, ErrorKey> = {
  canceled: strings.errors.canceled,
  unknown: strings.errors.unknown,
  invalid_argument: strings.errors.invalid_argument,
  invalid_request: strings.errors.invalid_argument,
  deadline_exceeded: strings.errors.deadline_exceeded,
  not_found: strings.errors.not_found,
  already_exists: strings.errors.already_exists,
  permission_denied: strings.errors.permission_denied,
  resource_exhausted: strings.errors.resource_exhausted,
  failed_precondition: strings.errors.failed_precondition,
  aborted: strings.errors.aborted,
  out_of_range: strings.errors.out_of_range,
  unimplemented: strings.errors.unimplemented,
  internal: strings.errors.internal,
  unavailable: strings.errors.unavailable,
  data_loss: strings.errors.data_loss,
  unauthenticated: strings.errors.unauthenticated,
};

const normalizeApiErrorCode = (code: string): ErrorKey => {
  return API_ERROR_CODE_KEYS[code] ?? strings.errors.unknown;
};

// Device drivers can include request parameters or endpoint addresses in
// failures. Map stable codes to recovery actions before showing them in Studio.
function deviceMessage(error: DeviceControlApiError, t: TFunction): string {
  switch (error.code) {
    case "owner_required": return t(strings.access.owner);
    case "grant_required": return t(strings.errors.grant);
    case "guest_capacity": return t(strings.guest.capacity);
    case "guest_closed": return t(strings.guest.ended);
    case "control_busy": return t(strings.errors.controlBusy);
    case "lease_invalid": return t(strings.live.expired);
    case "navigation_unavailable": return t(strings.live.historyEmpty);
    case "frame_changed": return t(strings.live.inputPaused);
    case "origin_changed": return t(strings.errors.originChanged);
    case "desktop_sharing_declined": return t(strings.live.portalDeclined);
    case "input_uncertain": return t(strings.live.commandError);
    case "offline": return t(strings.live.offline);
    case "unsupported": return t(strings.errors.unsupported);
    case "recording_inactive": return t(strings.errors.missingRecording);
    case "creation_conflict": return t(strings.errors.browserConflict);
    case "unlock_required": return t(strings.unlock.required);
    case "unlock_rejected": return t(strings.unlock.rejected);
    case "credential_store_unavailable": return t(strings.errors.credentialStore);
    case "launcher_unavailable": return t(strings.errors.launcherUnavailable);
    case "launcher_action_failed": return t(strings.errors.launcherFailed);
    case "not_found": return t(strings.errors.not_found);
    case "unavailable": case "api_unreachable_or_timeout": return t(strings.errors.unavailable);
  }
  if (error.status === 401) return t(strings.errors.unauthenticated);
  if (error.status === 403) return t(strings.errors.permission_denied);
  if (error.status === 400) return t(strings.errors.checkAction);
  if (error.status === 429) return t(strings.errors.resource_exhausted);
  return t(strings.errors.checkDevice);
}

export function errorMessage(err: unknown, t: TFunction): string {
  if (err instanceof DeviceControlApiError) return deviceMessage(err, t);
  if (err instanceof ConnectError) {
    return t(CONNECT_ERROR_KEYS[err.code], { message: err.rawMessage });
  }
  if (err instanceof ApiError) {
    return t(normalizeApiErrorCode(err.code), { message: err.message });
  }
  if (err instanceof Error) {
    return err.message;
  }
  return String(err);
}
