import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { decodeApiError, makeApiError, restApiUrl } from "../api/client";
import { photoLibraryClient as library, type PhotoAsset } from "../api/photoLibrary";
import { isPhotoAsset, isPhotoAssetListResponse } from "../api/photoLibraryDecoders";
import { explainError } from "../app/problems";
import { useWords } from "../app/words";
import { useWorkspace } from "../app/workspace";

export type Photo = PhotoAsset;

export const libraryPath = (id: string) => "/library/libraries/" + encodeURIComponent(id);
export function photoUrl(libraryId: string, id: string, thumbnail = false) {
  return thumbnail ? library.thumbnailURL(libraryId, id) : library.assetURL(libraryId, id);
}
export function titleOf(photo: Photo) {
  return (
    photo.relative_path
      .split("/")
      .pop()
      ?.replace(/\.[^.]+$/, "")
      .replace(/[_-]+/g, " ") || photo.format
  );
}
export const taken = (photo: Photo) => photo.capture_time_utc || photo.imported_at;
export const isVideo = (p: Photo) => p.media_kind === "video" || p.media_type.startsWith("video/");

// Multi-photo tools can only reuse active stills. A cover is a separate
// decision: the user must explicitly reveal it before it can be chosen.
export const canCombine = (p: Photo) => !p.private && !isVideo(p) && p.lifecycle_state !== "trashed";

export async function jsonRequest<T>(
  path: string,
  method = "GET",
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const form = body instanceof FormData || body instanceof Blob;
  const response = await fetch(restApiUrl(path), {
    method,
    signal,
    cache: "no-store",
    headers: body && !form ? { "Content-Type": "application/json" } : {},
    body: form ? body : JSON.stringify(body),
  });
  if (!response.ok) throw await decodeApiError(response);
  if (response.status === 204) return undefined as T;
  try {
    return await response.json() as T;
  } catch (error) {
    if (!(error instanceof SyntaxError)) throw error;
    throw makeApiError("invalid_response", "Incomplete reply", response.status);
  }
}

export const readLibrary = <T>(
  libraryId: string,
  path: string,
  method = "GET",
  data?: unknown,
  signal?: AbortSignal,
) => jsonRequest<T>(libraryPath(libraryId) + path, method, data, signal);

export async function getPhoto(libraryId: string, id: string, signal?: AbortSignal): Promise<Photo> {
  const value = await readLibrary<unknown>(libraryId, "/assets/" + encodeURIComponent(id) + "/details", "GET", undefined, signal);
  if (!isPhotoAsset(value)) throw new Error("The photo details are incomplete.");
  return value;
}

export async function getPhotos(
  libraryId: string,
  filters: Record<string, string> = {},
  signal?: AbortSignal,
): Promise<{ assets: Photo[]; next_cursor?: string }> {
  const query = new URLSearchParams({ limit: "100", sort: "capture_desc", state: "active", ...filters });
  const value = await readLibrary<unknown>(libraryId, "/assets?" + query.toString(), "GET", undefined, signal);
  if (!isPhotoAssetListResponse(value)) throw new Error("The library returned an incomplete page.");
  return value;
}

export function usePhotos(filters: Record<string, string>, enabled = true) {
  const { libraryId, guest } = useWorkspace();
  return useInfiniteQuery({
    queryKey: ["library", libraryId, "photos", guest, filters],
    initialPageParam: "",
    queryFn: ({ pageParam, signal }) =>
      getPhotos(libraryId, { limit: "200", preview: "true", ...filters, cursor: pageParam }, signal),
    getNextPageParam: (page) => page.next_cursor || undefined,
    staleTime: 15_000,
    enabled: Boolean(libraryId) && enabled,
    retry: false,
  });
}

export function useLibraryData<T>(name: string, read: (id: string) => Promise<T>, enabled = true) {
  const { libraryId, guest } = useWorkspace();
  return useQuery({
    queryKey: ["library", libraryId, name, guest],
    queryFn: () => read(libraryId),
    enabled: !!libraryId && enabled,
    retry: false,
    staleTime: 15_000,
  });
}

export function useChange() {
  const w = useWords();
  const { libraryId, notify } = useWorkspace();
  const client = useQueryClient();
  return useCallback(
    async (operation: () => Promise<unknown>, message?: string, undo?: () => Promise<unknown>) => {
      const refresh = () => client.invalidateQueries({ queryKey: ["library", libraryId] });
      try {
        await operation();
        if (message) notify(message, undo && (() => undo().finally(refresh)));
        await refresh();
        return true;
      } catch (error) {
        await refresh();
        notify(w(explainError(error).message));
        return false;
      }
    },
    [client, libraryId, notify, w],
  );
}

export const favorite = (libraryId: string, ids: string[], value: boolean) =>
  library.updateReviews(libraryId, ids, { favorite: value });

export const setPrivate = (libraryId: string, id: string, value: boolean) =>
  readLibrary<Photo>(libraryId, "/assets/" + encodeURIComponent(id) + "/private", "PUT", { private: value });

export async function eachPhoto(ids: string[], work: (id: string) => Promise<unknown>, signal?: AbortSignal) {
  const missed: string[] = [];
  let next = 0;
  async function worker() {
    while (next < ids.length) {
      signal?.throwIfAborted();
      const id = ids[next++];
      if (id)
        try {
          await work(id);
        } catch {
          missed.push(id);
        }
    }
  }
  await Promise.all(Array.from({ length: Math.min(4, ids.length) }, worker));
  if (missed.length)
    throw new Error(String(missed.length) + " photos could not be changed. Check your connection and try again.");
}
