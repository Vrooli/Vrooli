import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { fetchAIResult } from "../../api/ai";
import {
  createRecipe,
  getRecipe,
  retryRecipeStage,
  serializeRecipeParams,
  type CreateRecipeRequest,
  type Recipe,
} from "../../api/recipes";
import type { AIParamsInput } from "../../api/ai";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { toJsonValue } from "../../api/client";
import type { CreateVariation } from "./useCreate";

const STORAGE_KEY = "image-tools.book-art-recipes.v1";
const HISTORY_LIMIT = 20;

export interface StoredBookArtRecipe {
  request: CreateRecipeRequest;
  recipe_id?: string;
  created_at: string;
}

interface RecipeStorage {
  active_operation_id: string;
  runs: StoredBookArtRecipe[];
}

const emptyStorage = (): RecipeStorage => ({ active_operation_id: "", runs: [] });

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function readStoredRecipe(value: unknown): StoredBookArtRecipe | null {
  if (!isRecord(value) || !isRecord(value.request)) return null;
  const { request } = value;
  if (typeof request.operation_id !== "string" || typeof request.preset_id !== "string"
    || typeof request.width_in !== "number" || typeof request.height_in !== "number"
    || typeof value.created_at !== "string") return null;
  try {
    return {
      request: {
        operation_id: request.operation_id,
        preset_id: request.preset_id,
        params: toJsonValue(request.params),
        width_in: request.width_in,
        height_in: request.height_in,
      },
      ...(typeof value.recipe_id === "string" ? { recipe_id: value.recipe_id } : {}),
      created_at: value.created_at,
    };
  } catch {
    return null;
  }
}

const readStorage = (): RecipeStorage => {
  try {
    const parsed: unknown = JSON.parse(window.localStorage.getItem(STORAGE_KEY) ?? "null");
    if (!isRecord(parsed) || !Array.isArray(parsed.runs)) return emptyStorage();
    const runs = parsed.runs.flatMap((entry) => {
      const run = readStoredRecipe(entry);
      return run ? [run] : [];
    });
    const activeOperationId = typeof parsed.active_operation_id === "string" && runs.some((run) => run.request.operation_id === parsed.active_operation_id)
      ? parsed.active_operation_id
      : runs[0]?.request.operation_id ?? "";
    return { active_operation_id: activeOperationId, runs };
  } catch {
    return emptyStorage();
  }
};

const makeUUID = (): string => {
  const bytes = globalThis.crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = ((bytes[6] ?? 0) & 0x0f) | 0x40;
  bytes[8] = ((bytes[8] ?? 0) & 0x3f) | 0x80;
  const hex = Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
};

export const isBookArtPreset = (operation: string): boolean =>
  operation.startsWith("book_art_");

export interface UseBookArtRecipe {
  runs: StoredBookArtRecipe[];
  activeOperationId: string;
  activeRun: StoredBookArtRecipe | null;
  recipe: Recipe | undefined;
  result: CreateVariation | null;
  isSubmitting: boolean;
  isRunning: boolean;
  error: string | null;
  start: (presetId: string, params: AIParamsInput, widthIn: number, heightIn: number) => void;
  select: (operationId: string) => void;
  retrySubmit: () => void;
  retryStage: (stage: number) => Promise<void>;
}

export function useBookArtRecipe(): UseBookArtRecipe {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [storage, setStorage] = useState<RecipeStorage>(readStorage);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [result, setResult] = useState<CreateVariation | null>(null);
  const submittedOperationIds = useRef(new Set<string>());
  const activeRun = storage.runs.find((run) => run.request.operation_id === storage.active_operation_id) ?? null;

  useEffect(() => {
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(storage));
    } catch {
      setSubmitError(t(strings.workspace.create.recipe.storageUnavailable));
    }
  }, [storage, t]);

  const updateRun = useCallback((operationId: string, update: (run: StoredBookArtRecipe) => StoredBookArtRecipe) => {
    setStorage((current) => ({
      ...current,
      runs: current.runs.map((run) => run.request.operation_id === operationId ? update(run) : run),
    }));
  }, []);

  const submitSavedRun = useCallback(async (run: StoredBookArtRecipe) => {
    setIsSubmitting(true);
    setSubmitError(null);
    try {
      const recipe = await createRecipe(run.request);
      updateRun(run.request.operation_id, (current) => ({ ...current, recipe_id: recipe.id }));
      queryClient.setQueryData(["book-art-recipe", recipe.id], recipe);
    } catch (cause) {
      setSubmitError(cause instanceof Error ? cause.message : t(strings.workspace.create.recipe.workflowFailed));
    } finally {
      setIsSubmitting(false);
    }
  }, [queryClient, t, updateRun]);

  useEffect(() => {
    if (!activeRun || activeRun.recipe_id || submittedOperationIds.current.has(activeRun.request.operation_id)) return;
    submittedOperationIds.current.add(activeRun.request.operation_id);
    void submitSavedRun(activeRun);
  }, [activeRun, submitSavedRun]);

  const recipeQuery = useQuery({
    queryKey: ["book-art-recipe", activeRun?.recipe_id ?? ""],
    queryFn: () => {
      const id = activeRun?.recipe_id;
      if (!id) throw new Error("No saved recipe is selected.");
      return getRecipe(id);
    },
    enabled: !!activeRun?.recipe_id,
    refetchInterval: (query) => !query.state.data || query.state.data.status === "running" ? 1200 : false,
  });
  const recipe = recipeQuery.data;
  const resultRef = recipe?.final_result_ref ?? "";
  const recipeStatus = recipe?.status;
  const finalStageJobId = recipe?.stages.find((stage) => stage.index === 2)?.job_id ?? "";

  useEffect(() => {
    setResult(null);
    if (!resultRef || recipeStatus !== "completed") return;
    let cancelled = false;
    let url = "";
    void fetchAIResult(resultRef).then((image) => {
      url = image.url;
      if (cancelled) {
        URL.revokeObjectURL(url);
        return;
      }
      setResult({
        index: 0,
        outputFile: image.outputFile,
        result: { kind: "image", url: image.url, width: image.width, height: image.height, format: image.format, jobId: finalStageJobId },
      });
    }).catch((cause: unknown) => {
      if (!cancelled) setSubmitError(cause instanceof Error ? cause.message : t(strings.workspace.create.recipe.outputUnavailable));
    });
    return () => {
      cancelled = true;
      if (url) URL.revokeObjectURL(url);
    };
  }, [recipeStatus, resultRef, finalStageJobId, t]);

  const start = useCallback((presetId: string, params: AIParamsInput, widthIn: number, heightIn: number) => {
    const request: CreateRecipeRequest = {
      operation_id: makeUUID(),
      preset_id: presetId,
      params: serializeRecipeParams(params),
      width_in: widthIn,
      height_in: heightIn,
    };
    const run: StoredBookArtRecipe = { request, created_at: new Date().toISOString() };
    submittedOperationIds.current.add(request.operation_id);
    setSubmitError(null);
    setResult(null);
    setStorage((current) => ({
      active_operation_id: request.operation_id,
      runs: [run, ...current.runs.filter((item) => item.request.operation_id !== request.operation_id)].slice(0, HISTORY_LIMIT),
    }));
    void submitSavedRun(run);
  }, [submitSavedRun]);

  const select = useCallback((operationId: string) => {
    setSubmitError(null);
    setStorage((current) => ({ ...current, active_operation_id: operationId }));
  }, []);

  const retrySubmit = useCallback(() => {
    if (!activeRun || activeRun.recipe_id) return;
    submittedOperationIds.current.delete(activeRun.request.operation_id);
    submittedOperationIds.current.add(activeRun.request.operation_id);
    void submitSavedRun(activeRun);
  }, [activeRun, submitSavedRun]);

  const retryStage = useCallback(async (stage: number) => {
    if (!activeRun?.recipe_id) return;
    setSubmitError(null);
    try {
      const updated = await retryRecipeStage(activeRun.recipe_id, stage);
      queryClient.setQueryData(["book-art-recipe", activeRun.recipe_id], updated);
    } catch (cause) {
      setSubmitError(cause instanceof Error ? cause.message : t(strings.workspace.create.recipe.workflowFailed));
    }
  }, [activeRun, queryClient, t]);

  return useMemo(() => ({
    runs: storage.runs,
    activeOperationId: storage.active_operation_id,
    activeRun,
    recipe,
    result,
    isSubmitting,
    isRunning: isSubmitting || recipe?.status === "running",
    error: submitError ?? (recipeQuery.error instanceof Error ? recipeQuery.error.message : null),
    start,
    select,
    retrySubmit,
    retryStage,
  }), [storage, activeRun, recipe, result, isSubmitting, submitError, recipeQuery.error, start, select, retrySubmit, retryStage]);
}

