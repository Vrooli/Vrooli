import { type Key, KeyState } from "@vrooli/proto-types/vrooli-onboarding/v1/keys/keys_pb";
import type { PermissionDescriptor } from "@vrooli/proto-types/vrooli-onboarding/v1/permissions/permissions_pb";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { LOCAL } from "../api/answer";
import { useApi } from "../api/context";
import type { KeyAddress } from "../api/keys";
import { t } from "../i18n";
import { readValue } from "../lib/grants";
import { and } from "../lib/words";
import { refusal } from "./useChange";
import { useKey, useRefresh } from "./useLibrary";
import { useNotice } from "./useNotice";

export function useKeys() {
  const { keys } = useApi();
  return useQuery({ queryKey: useKey("keys"), queryFn: ({ signal }) => keys.list({ signal }) });
}

export function useOneKey(address: KeyAddress) {
  const { keys } = useApi();
  return useQuery({ queryKey: useKey("key", address.logicalId, address.field), queryFn: ({ signal }) => keys.one(address, { signal }) });
}

export function useKeyStore() {
  const { keys } = useApi();
  return useQuery({ queryKey: useKey("store"), queryFn: ({ signal }) => keys.store({ signal }) });
}

export function usePermissions() {
  const { keys, target } = useApi();
  return useQuery({ queryKey: useKey("permissions"), queryFn: ({ signal }) => keys.permissions({ signal }), enabled: target === LOCAL });
}

export function usePermission(one: PermissionDescriptor) {
  const { keys } = useApi();
  return useQuery({ queryKey: useKey("permission", one.id, one.schemaVersion), queryFn: async ({ signal }) => readValue((await keys.permission(one, { signal })).valueJson) });
}

/** Saving and trying a key. The value goes from the field to the one call that stores it, and nowhere else. */
export function useKeyWork() {
  const { keys } = useApi();
  const say = useNotice();
  const refresh = useRefresh();
  const [busy, setBusy] = useState(false);

  const during = async (work: () => Promise<boolean>): Promise<boolean> => {
    setBusy(true);
    try {
      return await work();
    } catch (error) {
      say(refusal(error));
      return false;
    } finally {
      setBusy(false);
      void refresh();
    }
  };

  /** Uses the key once. Says whether it was taken. */
  const check = (key: Key): Promise<boolean> => during(async () => {
    const state = (await keys.check(key))?.state;
    const works = state === KeyState.STORED;
    say({ text: t(works ? "keys.didWork" : state === KeyState.REFUSED ? "keys.didNotWork" : "keys.notKnown", { name: key.name }) });
    return works;
  });

  const save = (key: Key, value: string): Promise<boolean> => during(async () => {
    await keys.save(key, value);
    if (key.canCheck) return check(key);
    say({ text: key.wantedBy.length ? t("keys.didSaveFor", { name: key.name, names: and(key.wantedBy.map((link) => link.name)) }) : t("keys.didSave", { name: key.name }) });
    return true;
  });

  return { busy, check, save };
}
