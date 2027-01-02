import { create } from "@bufbuild/protobuf";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { WorldChoice } from "@vrooli/house-world";
import { type GetHouseResponse, WorldSchema } from "@vrooli/proto-types/vrooli-onboarding/v1/house/house_pb";
import { type ReactNode, useCallback, useLayoutEffect, useMemo, useState } from "react";
import { useApi } from "../api/context";
import { t } from "../i18n";
import { lightValue, worldChoice } from "../lib/house";
import { reason } from "../lib/refusal";
import { useNotice } from "../hooks/useNotice";
import { type WorldApi, WorldContext } from "../hooks/useWorld";

export function WorldProvider({ children }: { children: ReactNode }) {
  const api = useApi();
  const client = useQueryClient();
  const say = useNotice();
  const [held, hold] = useState<WorldChoice>();
  const queryKey = useMemo(() => ["house", api.target], [api.target]);
  const { data } = useQuery({ queryKey, queryFn: ({ signal }) => api.house({ signal }) });
  const { mutate } = useMutation({
    mutationFn: ({ world, onlyTry }: { world: WorldChoice; onlyTry: boolean }) =>
      api.setWorld(create(WorldSchema, { house: world.house, place: world.place, light: lightValue(world.light) }), onlyTry),
    onMutate: ({ world }) => { hold(world); },
    onError: (error) => { say({ text: t("world.notKept", { reason: reason(error) }) }); },
    onSettled: async (_answer, _error, { world }) => {
      await client.invalidateQueries({ queryKey });
      // Somebody may hold up the next one by now.
      hold((now) => now === world ? undefined : now);
    },
  });

  const saidWentHome = useCallback(() => {
    const now = client.getQueryData<GetHouseResponse>(queryKey);
    if (!now?.wentHome) return;
    client.setQueryData<GetHouseResponse>(queryKey, { ...now, wentHome: undefined });
    // Choosing the own look again is how the house learns that this was said.
    void api.setWorld(create(WorldSchema, now.world), false).catch(() => undefined);
  }, [api, client, queryKey]);

  const value = useMemo<WorldApi>(() => {
    const own = worldChoice(data?.world);
    return {
      data,
      own,
      shown: held ?? (data?.trying ? worldChoice(data.trying) : own),
      overnight: !held && data?.trying !== undefined,
      wentHome: data?.wentHome && worldChoice(data.wentHome),
      saidWentHome,
      hold,
      keep: (world, onlyTry = false) => { mutate({ world, onlyTry }); },
    };
  }, [data, held, mutate, saidWentHome]);

  const { light } = value.shown;
  // The card and the words follow the light outside. The library's controls read the same attribute.
  // So does the bar a phone draws above the page: it goes on where the sky ends.
  useLayoutEffect(() => {
    const page = document.documentElement;
    page.dataset.theme = light === "day" ? "light" : "dark";
    const top = getComputedStyle(page).getPropertyValue("--sky-top").trim();
    if (top) document.querySelector("meta[name=theme-color]")?.setAttribute("content", top);
  }, [light]);

  return <WorldContext.Provider value={value}>{children}</WorldContext.Provider>;
}
