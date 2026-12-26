import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { restApiUrl } from "../api/client";
import { photoLibraryClient as library, type PhotoAsset } from "../api/photoLibrary";
import { isPhotoAsset, isPhotoAssetListResponse } from "../api/photoLibraryDecoders";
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
  if (!response.ok) {
    const text = await response.text();
    let message = text;
    try {
      message = (JSON.parse(text) as { message?: string }).message || text;
    } catch {
      /* Plain-text HTTP error. */
    }
    throw new Error(message.slice(0, 360) || response.statusText);
  }
  return response.status === 204 ? (undefined as T) : (response.json() as Promise<T>);
}

export const readLibrary = <T>(
  libraryId: string,
  path: string,
  method = "GET",
  data?: unknown,
  signal?: AbortSignal,
) => jsonRequest<T>(libraryPath(libraryId) + path, method, data, signal);

export async function getPhoto(libraryId: string, id: string): Promise<Photo> {
  const value = await readLibrary<unknown>(libraryId, "/assets/" + encodeURIComponent(id) + "/details");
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

export function usePhotos(filters: Record<string, string>) {
  const { libraryId, guest } = useWorkspace();
  return useInfiniteQuery({
    queryKey: ["library", libraryId, "photos", guest, filters],
    initialPageParam: "",
    queryFn: ({ pageParam, signal }) =>
      getPhotos(libraryId, { limit: "200", preview: "true", ...filters, cursor: pageParam }, signal),
    getNextPageParam: (page) => page.next_cursor || undefined,
    staleTime: 15_000,
    enabled: Boolean(libraryId),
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
  const { libraryId, notify } = useWorkspace();
  const client = useQueryClient();
  return useCallback(
    async (operation: () => Promise<unknown>, message?: string, undo?: () => Promise<unknown>) => {
      const refresh = () => client.invalidateQueries({ queryKey: ["library", libraryId] });
      try {
        await operation();
        if (message)
          notify(
            message,
            undo &&
              (() => {
                void undo()
                  .then(refresh)
                  .catch((e: unknown) => notify(String(e)));
              }),
          );
        await refresh();
        return true;
      } catch (error) {
        await refresh();
        notify(error instanceof Error ? error.message : String(error));
        return false;
      }
    },
    [client, libraryId, notify],
  );
}

// Changing a heart must not replace a note, review status or star rating.
export async function favorite(libraryId: string, photoId: string, value: boolean) {
  const { rating, review_state, note } = await library.getAssetReview(libraryId, photoId);
  return library.saveAssetReview(libraryId, photoId, { rating, review_state, note, favorite: value });
}

export const setPrivate = (libraryId: string, id: string, value: boolean) =>
  readLibrary<Photo>(libraryId, "/assets/" + encodeURIComponent(id) + "/private", "PUT", { private: value });

export async function eachPhoto(ids: string[], work: (id: string) => Promise<unknown>) {
  const missed: string[] = [];
  let next = 0;
  async function worker() {
    while (next < ids.length) {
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
