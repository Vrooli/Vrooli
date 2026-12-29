import { create } from "@bufbuild/protobuf";
import { timestampDate, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { type JoinInvitation, JoinInvitationSchema } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { t } from "../i18n";
import { isRecord, isStrings } from "./values";

const REQUIRED = ["control_plane_url", "controller_public_key", "release_version", "install_base_url", "profile", "limit", "target"] as const;

const text = (row: Record<string, unknown>, key: string): string => {
  const value = row[key] ?? row[key.replace(/_([a-z])/g, (_, letter: string) => letter.toUpperCase())];
  return typeof value === "string" ? value.trim() : "";
};

/** The non-secret details a person carries from the issuing screen. Never a command. */
export function invitationDetails(invitation: JoinInvitation): string {
  return JSON.stringify({
    version: "vrooli-join-invitation/v1",
    control_plane_url: invitation.controlPlaneUrl,
    controller_public_key: invitation.controllerPublicKey,
    release_version: invitation.releaseVersion,
    install_base_url: invitation.installBaseUrl,
    profile: invitation.profile,
    limit: invitation.limit,
    scopes: invitation.scopes,
    components: invitation.components,
    target: invitation.target,
    ...(invitation.expiresAt ? { expires_at: timestampDate(invitation.expiresAt).toISOString() } : {}),
  });
}

/** Reads pasted invitation details as typed data. Command text is refused, never run. */
export function parseInvitation(raw: string): { invitation?: JoinInvitation; error?: string } {
  let value: unknown;
  try {
    value = JSON.parse(raw.trim());
  } catch {
    return { error: t("join.notDetails") };
  }
  if (!isRecord(value) || REQUIRED.some((key) => !text(value, key))) return { error: t("join.notDetails") };
  if (value.scopes !== undefined && !isStrings(value.scopes)) return { error: t("join.notDetails") };
  if (value.components !== undefined && !isStrings(value.components)) return { error: t("join.notDetails") };
  let expiresAt: Date | undefined;
  if (typeof value.expires_at === "string" && value.expires_at.trim() !== "") {
    expiresAt = new Date(value.expires_at);
    if (Number.isNaN(expiresAt.getTime())) return { error: t("join.notDetails") };
  }
  const invitation = create(JoinInvitationSchema, {
    controlPlaneUrl: text(value, "control_plane_url"),
    controllerPublicKey: text(value, "controller_public_key"),
    releaseVersion: text(value, "release_version"),
    installBaseUrl: text(value, "install_base_url"),
    profile: text(value, "profile"),
    limit: text(value, "limit"),
    scopes: Array.isArray(value.scopes) ? value.scopes.filter((one): one is string => typeof one === "string") : [],
    components: Array.isArray(value.components) ? value.components.filter((one): one is string => typeof one === "string") : [],
    target: text(value, "target"),
    expiresAt: expiresAt ? timestampFromDate(expiresAt) : undefined,
  });
  return { invitation };
}

/** The controller's host for a sentence; never a clickable address. */
export function controllerName(invitation?: JoinInvitation): string {
  if (!invitation?.controlPlaneUrl) return t("join.theOther");
  try {
    return new URL(invitation.controlPlaneUrl).host;
  } catch {
    return invitation.controlPlaneUrl;
  }
}
