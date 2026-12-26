import type { Dispatch, SetStateAction } from "react";

export type ByAgent<T> = Record<string, T>;

export function setFor<T>(setter: Dispatch<SetStateAction<Record<string, ByAgent<T>>>>, targetId: string, change: (current: ByAgent<T>) => ByAgent<T>) {
  setter((all) => {
    const current = all[targetId] ?? {};
    const next = change(current);
    return next === current ? all : { ...all, [targetId]: next };
  });
}
