import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { create, toJsonString } from "@bufbuild/protobuf";
import {
  ReviewIdentitySchema,
  type ReviewIdentity,
} from "@vrooli/proto-types/deployment-manager/v1/readiness/readiness_pb";
import { readinessApi } from "../../api/readiness";
type Values = Record<string, string>;
type Option = { value: string; name: string; facts: Values };
type Question = { label: string; options: Option[] };
export const inputs = {
  declared_meters: "Usage meters",
  declared_features: "Declared features",
  declared_enforcement: "Access or usage controls",
  persistent_storage: "Persistent data",
  packaged_platform: "Packaged app",
};
const questions: Question[] = [
  {
    label: "Audience",
    options: [
      {
        value: "internal",
        name: "Internal only",
        facts: { customer_facing: "false", storefront_release: "false" },
      },
      {
        value: "direct",
        name: "Customers, no storefront",
        facts: { customer_facing: "true", storefront_release: "false" },
      },
      {
        value: "storefront",
        name: "Customers via storefront",
        facts: { customer_facing: "true", storefront_release: "true" },
      },
    ],
  },
  {
    label: "Payment model",
    options: [
      {
        value: "noncommercial",
        name: "Noncommercial",
        facts: {
          commercial_release: "false",
          paid_release: "false",
          subscription_release: "false",
        },
      },
      {
        value: "free",
        name: "Free commercial product",
        facts: {
          commercial_release: "true",
          paid_release: "false",
          subscription_release: "false",
        },
      },
      {
        value: "paid",
        name: "Paid or credits, no subscription",
        facts: {
          commercial_release: "true",
          paid_release: "true",
          subscription_release: "false",
        },
      },
      {
        value: "subscription",
        name: "Includes subscriptions",
        facts: {
          commercial_release: "true",
          paid_release: "true",
          subscription_release: "true",
        },
      },
    ],
  },
  ...Object.entries(inputs).map(([key, label]) => ({
    label,
    options: [
      { value: "yes", name: "Yes", facts: { [key]: "true" } },
      { value: "no", name: "No", facts: { [key]: "false" } },
    ],
  })),
];

function matches(actual: Values, expected: Values) {
  return Object.entries(expected).every(([key, value]) => actual[key] === value);
}

function readDraft(key: string): Values {
  try {
    const data: unknown = JSON.parse(sessionStorage.getItem(key) ?? "{}");
    if (!data || typeof data !== "object") return {};
    const choices: Values = {};
    for (const [name, value] of Object.entries(data as Record<string, unknown>)) {
      if (value === "true" || value === "false" || value === "") choices[name] = value;
    }
    return choices;
  } catch {
    return {};
  }
}

type IdentityInput = Omit<ReviewIdentity, "$typeName">;
export function useReviewScope(input: IdentityInput | null) {
  const identity: ReviewIdentity | undefined = input
    ? create(ReviewIdentitySchema, input)
    : undefined;
  const key = identity ? toJsonString(ReviewIdentitySchema, identity) : "";
  const query = useQuery({
    queryKey: ["review-scope", key],
    enabled: Boolean(identity),
    queryFn: ({ signal }) => {
      if (!identity) throw new Error("Choose a signed build first.");
      return readinessApi.getReviewScope(identity, signal);
    },
    retry: false,
    staleTime: 30000,
  });
  const storageKey = "deployment-manager:scope:" + key;
  const [local, setLocal] = useState<{ key: string; draft: Values }>();
  const draft = local?.key === key ? local.draft : readDraft(storageKey);
  const verified = query.data?.facts ?? {};
  const selected = { ...query.data?.declarations, ...draft, ...verified };
  const facts: Values = {};
  const fields = questions.flatMap((question) => {
    const locked = question.options.find((option) => matches(verified, option.facts));
    const current =
      locked ?? question.options.find((option) => matches(selected, option.facts));
    if (current) Object.assign(facts, current.facts);
    if (locked) return [];
    return [{ ...question, value: current?.value ?? "" }];
  });
  function change(field: Question, value: string) {
    const update = field.options.find((option) => option.value === value);
    const next = { ...draft };
    for (const k of Object.keys(field.options[0]?.facts ?? {}))
      next[k] = update?.facts[k] ?? "";
    setLocal({ key, draft: next });
    try {
      sessionStorage.setItem(storageKey, JSON.stringify(next));
    } catch {
      /* Memory keeps the in-progress choices. */
    }
  }
  const complete =
    !!identity &&
    !!query.data &&
    !query.error &&
    !query.isFetching &&
    fields.every((field) => field.value);
  return {
    identity: input,
    query,
    verified,
    fields,
    change,
    facts,
    complete,
    matchesReview: (saved?: Values) => complete && !!saved && matches(saved, facts),
  };
}
