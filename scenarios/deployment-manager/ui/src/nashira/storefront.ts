import { reviewSignal } from "./storeReview";
import type { Front } from "./illustration";
import { status, type Shop } from "./shops";
import { preparation, type PreparationScope } from "./preparation";

export interface Row extends PreparationScope {
  name: string;
}

const addShop = { ...status("none"), label: "Add" };

// A missing account is actionable only within the app's opening plan.
export function streetStatus(receipt: Shop | undefined, row?: Row) {
  const signal = reviewSignal(receipt);
  if (signal) return signal;
  if (receipt?.state === "none") {
    if (
      row &&
      preparation(row).includes(receipt) &&
      receipt.parts.some((part) => part.office_id?.startsWith("paper:"))
    ) {
      return { pose: "work" as const, label: "Setup", tone: "calm" };
    }
    return addShop;
  }
  return status(receipt?.state);
}

export function summarize(shop: Shop, rows: Row[]) {
  const entries = rows.map((row) => {
    const receipt = row.shops.find((s) => s.id === shop.id);
    const receiptState = receipt?.state;
    return {
      row,
      history: receipt?.walk_history,
      state: streetStatus(receipt, row),
      open: receiptState === "open",
    };
  });
  const active = entries.filter((e) => e.open);
  const needs = entries.find((e) => e.state.tone === "bad");
  const visible = active.length
    ? active
    : entries.filter((e) => e.state.pose !== "none");
  const primary = needs ?? visible[0];
  const state = primary?.state ?? entries[0]?.state ?? addShop;
  const front: Front = {
    pose: active.length ? "open" : state.pose,
    apps: visible.map((e) => e.row.app),
  };
  const label =
    !needs && active.length && rows.length > 1
      ? `${active.length} ${active.length === 1 ? "app" : "apps"}`
      : state.label;
  return {
    shop,
    untried: rows.length === 1 && active[0]?.history === "untried",
    front,
    open: active.length > 0,
    label,
    tone: state.tone,
    app: rows.length === 1 ? (rows[0]?.app ?? "") : "",
  };
}

export function downloadStatus(row: Row) {
  const shop = row.shops.find((s) => s.id === "website");
  if (shop?.state === "none") return "No verified installer";
  return shop ? status(shop.state).label : "No download information";
}
