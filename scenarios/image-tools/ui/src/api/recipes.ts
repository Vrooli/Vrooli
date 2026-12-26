import { create, toJsonString } from "@bufbuild/protobuf";
import { AIParamsSchema } from "@vrooli/proto-types/image-tools/v1/ai/ai_pb";

import { decodeApiError, restApiUrl, toJsonValue, type JsonValue } from "./client";
import type { AIParamsInput } from "./ai";

export interface CreateRecipeRequest {
  operation_id: string;
  preset_id: string;
  params: JsonValue;
  width_in: number;
  height_in: number;
}

export interface RecipeAttempt {
  number: number;
  operation_id: string;
  job_id: string;
  state: string;
  progress: number;
  input_ref?: string;
  output_ref?: string;
  result_meta?: Record<string, string>;
  error?: string;
}

export interface RecipeStage {
  index: number;
  operation: string;
  params: JsonValue;
  input_ref?: string;
  attempt: number;
  operation_id: string;
  job_id?: string;
  state: string;
  progress: number;
  output_ref?: string;
  result_meta?: Record<string, string>;
  error?: string;
  attempts: RecipeAttempt[];
}

export interface Recipe {
  id: string;
  operation_id: string;
  request_fingerprint: string;
  preset_id: string;
  snapshot: JsonValue;
  status: "running" | "completed" | "failed" | "cancelled";
  current_stage: number;
  final_result_ref?: string;
  error?: string;
  stages: RecipeStage[];
}

const recipeParams = (params: AIParamsInput): JsonValue =>
  toJsonValue(JSON.parse(toJsonString(AIParamsSchema, create(AIParamsSchema, params), { useProtoFieldName: true })));

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

const isString = (value: unknown): value is string => typeof value === "string";
const isNumber = (value: unknown): value is number => typeof value === "number" && Number.isFinite(value);
const isStringRecord = (value: unknown): value is Record<string, string> =>
  isRecord(value) && Object.values(value).every(isString);
const isRecipeStatus = (value: unknown): value is Recipe["status"] =>
  value === "running" || value === "completed" || value === "failed" || value === "cancelled";

function parseRecipeAttempt(value: unknown): RecipeAttempt {
  if (!isRecord(value) || !isNumber(value.number) || !isString(value.operation_id) ||
      !isString(value.job_id) || !isString(value.state) || !isNumber(value.progress) ||
      (value.input_ref !== undefined && !isString(value.input_ref)) ||
      (value.output_ref !== undefined && !isString(value.output_ref)) ||
      (value.result_meta !== undefined && !isStringRecord(value.result_meta)) ||
      (value.error !== undefined && !isString(value.error))) {
    throw new TypeError("Recipe API returned an invalid attempt");
  }
  return {
    number: value.number,
    operation_id: value.operation_id,
    job_id: value.job_id,
    state: value.state,
    progress: value.progress,
    ...(value.input_ref === undefined ? {} : { input_ref: value.input_ref }),
    ...(value.output_ref === undefined ? {} : { output_ref: value.output_ref }),
    ...(value.result_meta === undefined ? {} : { result_meta: value.result_meta }),
    ...(value.error === undefined ? {} : { error: value.error }),
  };
}

function parseRecipeStage(value: unknown): RecipeStage {
  if (!isRecord(value) || !isNumber(value.index) || !isString(value.operation) ||
      !Array.isArray(value.attempts) || !isNumber(value.attempt) || !isString(value.operation_id) ||
      !isString(value.state) || !isNumber(value.progress) ||
      (value.input_ref !== undefined && !isString(value.input_ref)) ||
      (value.output_ref !== undefined && !isString(value.output_ref)) ||
      (value.job_id !== undefined && !isString(value.job_id)) ||
      (value.result_meta !== undefined && !isStringRecord(value.result_meta)) ||
      (value.error !== undefined && !isString(value.error))) {
    throw new TypeError("Recipe API returned an invalid stage");
  }
  return {
    index: value.index,
    operation: value.operation,
    params: toJsonValue(value.params),
    ...(value.input_ref === undefined ? {} : { input_ref: value.input_ref }),
    attempt: value.attempt,
    operation_id: value.operation_id,
    ...(value.job_id === undefined ? {} : { job_id: value.job_id }),
    state: value.state,
    progress: value.progress,
    ...(value.output_ref === undefined ? {} : { output_ref: value.output_ref }),
    ...(value.result_meta === undefined ? {} : { result_meta: value.result_meta }),
    ...(value.error === undefined ? {} : { error: value.error }),
    attempts: value.attempts.map(parseRecipeAttempt),
  };
}

function parseRecipe(value: unknown): Recipe {
  if (!isRecord(value) || !isString(value.id) || !isString(value.operation_id) ||
      !isString(value.request_fingerprint) || !isString(value.preset_id) ||
      !isRecipeStatus(value.status) ||
      !isNumber(value.current_stage) || !Array.isArray(value.stages) ||
      (value.final_result_ref !== undefined && !isString(value.final_result_ref)) ||
      (value.error !== undefined && !isString(value.error))) {
    throw new TypeError("Recipe API returned an invalid recipe");
  }
  return {
    id: value.id,
    operation_id: value.operation_id,
    request_fingerprint: value.request_fingerprint,
    preset_id: value.preset_id,
    snapshot: toJsonValue(value.snapshot),
    status: value.status,
    current_stage: value.current_stage,
    ...(value.final_result_ref === undefined ? {} : { final_result_ref: value.final_result_ref }),
    ...(value.error === undefined ? {} : { error: value.error }),
    stages: value.stages.map(parseRecipeStage),
  };
}

const requestJSON = async (path: string, init: RequestInit = {}): Promise<Recipe> => {
  const headers = new Headers(init.headers);
  if (!headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  const response = await fetch(restApiUrl(path), {
    ...init,
    headers,
    cache: "no-store",
  });
  if (!response.ok) throw await decodeApiError(response);
  return parseRecipe(await response.json());
};

export const serializeRecipeParams = recipeParams;

export const createRecipe = (request: CreateRecipeRequest): Promise<Recipe> =>
  requestJSON("/recipes", { method: "POST", body: JSON.stringify(request) });

export const getRecipe = (id: string): Promise<Recipe> =>
  requestJSON(`/recipes/${encodeURIComponent(id)}`);

export const retryRecipeStage = (id: string, stage: number): Promise<Recipe> =>
  requestJSON(`/recipes/${encodeURIComponent(id)}/stages/${stage}/retry`, { method: "POST" });

