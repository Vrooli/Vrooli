import { useSearchParams } from "react-router-dom";
import { useQueries } from "@tanstack/react-query";
import { automaticStop, stopDetail, trialOptions } from "./trial";
import { reviewSignal, reviewUpdateSignal, nextStep } from "./storeReview";
import { questionDeadline } from "./questionDeadline";
import { usePendingMessages } from "./pendingMessages";
import { appName, appNames } from "./appNames";
import { useOffice } from "./officeState";
import { preparation, preparationWork } from "./preparation";
import { status, type Shop } from "./shops";
import type { Row } from "./storefront";
export interface TaskActions {
  reviewRows?: { app: string; profile: string; shops: Shop[] }[];
  rows: Row[];
  selected: string;
  visit: (id: string, app: string, profile?: string) => void;
  people?: (app: string) => void;
  office: (turn: boolean) => void;
  seller?: () => void;
  versions?: (app: string, profile: string) => void;
  answers?: (app: string) => void;
}

export function useStreetTasks({
  rows,
  selected,
  reviewRows,
  office,
  visit,
  seller,
  people,
  versions,
  answers,
}: TaskActions) {
  const [, navigate] = useSearchParams();
  const names = appNames(rows);
  const scope = rows.filter((row) => !selected || row.app === selected);
  const settings = useOffice();
  const tasks = preparationWork(scope);
  const needs: {
    title: string;
    detail: string;
    tone: string;
    button: string;
    run: () => void;
    question?: string;
  }[] = scope.flatMap((row) =>
    row.shops
      .filter((shop) => ["bad", "go"].includes(status(shop.state).tone))
      .map((shop) => ({
        title:
          appName(names, row.app) +
          " · " +
          (shop.id === "website" ? "Downloads" : shop.name),
        detail: status(shop.state).label,
        tone: status(shop.state).tone,
        button: "Look",
        run: () => visit(shop.id, row.app),
      })),
  );
  if (settings.isError)
    needs.unshift({
      title: "Couldn’t check your papers",
      detail: "Open the office to try again.",
      tone: "bad",
      button: "Office",
      run: () => office(false),
    });
  else if (
    settings.data &&
    !settings.data.seller.kind &&
    scope.some((r) => preparation(r).length)
  )
    needs.unshift({
      title: "Who’s selling, you or a company?",
      detail: "Compare the paperwork and testing time for each choice.",
      tone: "go",
      button: "Choose",
      run: seller ?? (() => office(true)),
    });
  else if (tasks.count)
    needs.unshift({
      title: "Do your part, in one sitting",
      detail: `${tasks.count} tasks · ${tasks.minutes} minutes`,
      tone: "go",
      button: "Start",
      run: () => office(true),
    });
  for (const paper of settings.data?.papers ?? []) {
    if (paper.state === "soon" || paper.state === "expired")
      needs.unshift({
        title:
          paper.name +
          (paper.state === "expired"
            ? " expired"
            : ` ends in ${paper.days} days`),
        detail: paper.shops
          .map(
            (id) =>
              scope.flatMap((row) => row.shops).find((shop) => shop.id === id)
                ?.name ?? id,
          )
          .join(" · "),
        tone: "bad",
        button: "Renew",
        run: () => office(false),
      });
  }
  // A second deployment can have a separate deadline at the same store.
  for (const { app, shops, profile } of reviewRows ??
    scope.map((row) => ({
      app: row.app,
      shops: preparation(row),
      profile: undefined,
    }))) {
    for (const shop of shops) {
      const review = shop.mac_app_store ?? shop.store_review;
      const signal = shop.mac_app_store
        ? reviewUpdateSignal(shop.mac_app_store)
        : reviewSignal(shop);
      if (review && signal?.action) {
        const entry = review.latest;
        needs.unshift({
          title: [
            appName(names, app),
            profile &&
            reviewRows?.some((p) => p.app === app && p.profile !== profile)
              ? profile
              : "",
            shop.mac_app_store ? "Mac App Store" : shop.name,
            entry?.version,
            signal.label,
          ]
            .filter(Boolean)
            .join(" · "),
          detail: nextStep(review),
          tone: signal.tone,
          button: "Review",
          run: () => {
            if (shop.mac_app_store) {
              const target = profile || shop.profile;
              navigate({
                page: "stores",
                app,
                shop: "mac",
                ...(target ? { profile: target } : {}),
              });
            } else if (profile) visit(shop.id, app, profile);
            else visit(shop.id, app);
          },
        });
      }
    }
  }
  for (const row of scope)
    for (const shop of preparation(row)) {
      const test = shop.opening?.play;
      if (test?.pending && test.checked && test.checked !== test.today)
        needs.unshift({
          title: `${appName(names, row.app)} · Google Play · Check testers`,
          detail: test.reason,
          tone: "go",
          button: "Review",
          run: () => visit(shop.id, row.app),
        });
      for (const change of shop.changes ?? []) {
        const n = Object.keys(change.questions).length;
        if (n)
          needs.unshift({
            title: `${appName(names, row.app)} · ${shop.name} · ${n} new question${n === 1 ? "" : "s"}`,
            detail: questionDeadline(change.due),
            question: change.source,
            tone: "bad",
            button: n === 1 ? "Read it" : "Read them",
            run: () => (answers ? answers(row.app) : visit(shop.id, row.app)),
          });
      }
    }
  const tracked = scope.flatMap((row) => {
    const shop = row.shops.find((s) => s.trial_profile);
    return shop?.trial_profile
      ? [{ row, profile: shop.trial_profile, id: shop.id }]
      : [];
  });
  const trials = useQueries({
    queries: tracked.map(({ row, profile, id }) =>
      trialOptions(row.app, profile, id),
    ),
  });
  const inbox = usePendingMessages();
  if (people) {
    if (inbox.isError)
      needs.unshift({
        title: "Couldn’t check messages",
        detail: "Open People to try again.",
        tone: "bad",
        button: "Read",
        run: () => people(selected),
      });
    else
      for (const item of [...(inbox.data ?? [])].reverse()) {
        if (selected && selected !== item.app) continue;
        needs.unshift({
          title:
            appName(names, item.app) +
            " · " +
            (item.count === 1
              ? "One message needs an answer"
              : String(item.count) + " messages need an answer"),
          detail: item.due
            ? "Refund reply due " +
              new Date(item.due).toLocaleString(undefined, {
                dateStyle: "medium",
                timeStyle: "short",
              })
            : item.refusals
              ? "A shop refused a change."
              : "Check the draft before replying.",
          tone: item.refunds || item.refusals ? "bad" : "go",
          button: "Read messages",
          run: () => people(item.app),
        });
      }
  }
  trials.forEach(({ data, isError }, i) => {
    const entry = tracked[i];
    if (!entry) return;
    const { row, profile, id } = entry;
    if (isError || data?.state === "unconnected") {
      needs.unshift({
        title: `${appName(names, row.app)} · Trial status unavailable`,
        detail: "Check the website connection.",
        tone: "bad",
        button: "Check",
        run: () => visit(id, row.app),
      });
    } else if (data?.state === "stopped") {
      needs.unshift({
        title: `${appName(names, row.app)} ${data.version} ${automaticStop(data) ? "stopped itself" : "is stopped"}`,
        detail: stopDetail(data),
        tone: "bad",
        button: "See why",
        run: () => (versions ? versions(row.app, profile) : visit(id, row.app)),
      });
    }
  });
  return { needs, tasks, scope, names };
}
