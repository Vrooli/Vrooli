import { useQuery } from "@tanstack/react-query";
import type { Piece, Project } from "../desk";
import { fetchPiece } from "./data";
export function useVolume(
  p: Piece,
  project: Project,
  whole: boolean,
  purpose: "proof" | "read" = "read",
) {
  const outline = project.pieces.filter((item) => !item.cut);
  const query = useQuery({
    queryKey: [
      "volume",
      project.id,
      outline.map((item) => [item.id, item.generation]),
    ],
    enabled: whole,
    // Updating a shared note bumps both generations. Keep the form mounted
    // while the same outline refreshes, but never hand back stale pages.
    placeholderData:
      purpose === "proof"
        ? (pages: Piece[] | undefined) =>
            pages?.length === outline.length &&
            pages.every(
              (piece, i) =>
                piece.projectId === project.id && piece.id === outline[i]?.id,
            )
              ? pages
              : undefined
        : undefined,
    queryFn: async () => {
      const pages: Piece[] = [];
      for (let i = 0; i < outline.length; i += 8) {
        const batch = await Promise.all(
          outline.slice(i, i + 8).map((item) => fetchPiece(item.id)),
        );
        pages.push(...batch);
      }
      return pages;
    },
  });
  return {
    refresh: query.refetch,
    loading: whole && query.isPending,
    fetching: whole && query.isFetching,
    error: whole ? query.error : null,
    items: whole ? (query.data ?? []) : [p],
  };
}
