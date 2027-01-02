import { Code, ConnectError } from "@connectrpc/connect";
import { useRef, useState } from "react";
import { getShoppingPreview, setShoppingPickup, type ShoppingLine } from "../../api/planning";
import { strings } from "../../consts/strings";
import { isOnline } from "../offline/actualDrafts";

const copy = strings.pickup;
type PickupError = typeof copy.changed | typeof copy.failed | typeof copy.invalid;

function pickupIdentity(key: string, signature: string) {
  try {
    const raw = sessionStorage.getItem(key);
    if (raw && raw.length <= 1024) {
      const operation: unknown = JSON.parse(raw);
      if (operation && typeof operation === "object" && "signature" in operation && operation.signature === signature &&
        "id" in operation && typeof operation.id === "string" && operation.id) return operation.id;
    }
  } catch { /* The server still fences the observed pickup. */ }
  return crypto.randomUUID();
}

type FreshShopping = Awaited<ReturnType<typeof getShoppingPreview>>;

export function useMeasuredPickup(workspaceId: string, reload: () => Promise<FreshShopping | undefined>, onError: (error: PickupError) => void) {
  const writing = useRef(new Set<string>());
  const [saving, setSaving] = useState<ReadonlySet<string>>(() => new Set());

  async function stage(line: ShoppingLine, amount: string, unit: string, onSaved?: (shopping: FreshShopping) => void) {
    if (!workspaceId || !isOnline() || writing.current.has(line.key)) return false;
    if (line.pickup?.amount === amount && line.pickup.unit === unit) return true;
    const expectedPickupId = line.pickup?.id ?? "";
    const key = `nooch.pickup-operation.v1:${workspaceId}:${line.key}`;
    const signature = JSON.stringify([expectedPickupId, amount, unit]);
    const id = pickupIdentity(key, signature);
    try { sessionStorage.setItem(key, JSON.stringify({ id, signature })); }
    catch { /* Reconciliation uses the expected pickup even without session storage. */ }
    writing.current.add(line.key);
    setSaving(new Set(writing.current));
    try {
      await setShoppingPickup({ workspaceId, lineKey: line.key, expectedPickupId, pickupId: id, amount, unit });
      const shopping = await reload();
      if (!shopping) {
        onError(copy.failed);
        return false;
      }
      try { sessionStorage.removeItem(key); } catch { /* The live pickup now supplies the saved state. */ }
      const live = shopping.lines.find(({ key }) => key === line.key)?.pickup;
      if (amount === "0" ? Boolean(live) : live?.id !== id) {
        onError(copy.changed);
        return false;
      }
      onSaved?.(shopping);
      return true;
    } catch (error: unknown) {
      if (error instanceof ConnectError && error.code === Code.Aborted) {
        await reload().catch(() => undefined);
        onError(copy.changed);
      } else {
        onError(error instanceof ConnectError && error.code === Code.InvalidArgument ? copy.invalid : copy.failed);
      }
      return false;
    } finally {
      writing.current.delete(line.key);
      setSaving(new Set(writing.current));
    }
  }

  return { saving, stage };
}
