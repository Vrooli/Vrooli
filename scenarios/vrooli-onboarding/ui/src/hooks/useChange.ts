import type { Mode, PlanChangeResponse, Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { createContext, useContext } from "react";
import { t } from "../i18n";
import { reason, wayOf } from "../lib/refusal";
import { isOurs } from "../lib/router";
import type { Notice } from "./useNotice";

/** What a history entry carries for the plan screen. */
export interface AskedFor {
  wishes: unknown;
  done: string;
  moved?: boolean;
}

export interface Approval {
  /** Go to the page that shows how far it is. */
  watch?: boolean;
  /** What that page should know about it. */
  data?: unknown;
  /** How to plan the same again. Without this, the wishes say it. */
  again?: () => Promise<PlanChangeResponse>;
  /** The plan was too old, and a new one says something else. Without this, the new one is shown. */
  onOld?: () => void;
}

export interface ChangeApi {
  /** Look only: every control that changes something is off. */
  mayChange: boolean;
  busy: boolean;
  /** Ask for something. It happens at once when nothing is lost, else the plan is shown first. */
  ask: (wishes: Wish[], done: string) => Promise<void>;
  /** The same for many at once. An app that needs an answer of its own is left out, and named. */
  askMany: (wishes: Wish[], done: (leftOut: string[]) => string) => Promise<void>;
  /** The yes to one exact plan. */
  approve: (plan: PlanChangeResponse, wishes: Wish[], done: string, how?: Approval) => Promise<void>;
  /** A change of ours is under way. */
  following: boolean;
  /** The mode an app was just asked to have, while that is being done. */
  wished: (appId: string) => Mode | undefined;
  /** An app, part or rule something is being done to. */
  working: (id: string) => boolean;
}

export const ChangeContext = createContext<ChangeApi | undefined>(undefined);

export function useChange(): ChangeApi {
  const api = useContext(ChangeContext);
  if (!api) throw new Error("useChange needs a ChangeProvider above it");
  return api;
}

/** A refusal, and the way on when that is a page of ours. An address anywhere else is not offered. */
export function refusal(error: unknown): Notice {
  const way = wayOf(error);
  return { text: t("change.refused", { reason: reason(error) }), link: isOurs(way) ? { label: t("act.look"), href: way, ours: true } : undefined };
}
