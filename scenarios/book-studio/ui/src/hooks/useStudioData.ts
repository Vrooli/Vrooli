/**
 * Query and mutation hooks over `api/studio`. Every write invalidates the
 * projections it can change, so a list row, the review queue and the shelf
 * never show a decision the detail view has already replaced.
 */
import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";

import {
  addAnalyticsSource,
  addListing,
  completeConcept,
  createFinding,
  fetchBook,
  fetchBooks,
  fetchCauses,
  fetchConcept,
  fetchConcepts,
  fetchFindings,
  fetchFlags,
  fetchPortfolioConfig,
  fetchProof,
  fetchQualityCheck,
  fetchQualityConfig,
  fetchSnapshot,
  fetchTrust,
  patchBook,
  patchFinding,
  patchFlag,
  recordBookEvent,
  removeAnalyticsSource,
  removeListing,
  reopenConcept,
  setPreferredCover,
  studioKeys,
  type BookDetail,
  type BookEventInput,
  type ConceptDetail,
  type FindingInput,
  type FindingPatch,
} from "../api/studio";

const STALE_VOCABULARY_MS = 10 * 60 * 1000;

export const useConcepts = () =>
  useQuery({ queryKey: studioKeys.concepts, queryFn: ({ signal }) => fetchConcepts(signal) });

export const useConcept = (key: string | undefined) =>
  useQuery({
    queryKey: studioKeys.concept(key ?? ""),
    queryFn: ({ signal }) => fetchConcept(key ?? "", signal),
    enabled: Boolean(key),
  });

export const useBooks = () => useQuery({ queryKey: studioKeys.books, queryFn: ({ signal }) => fetchBooks(signal) });

export const useBook = (key: string | undefined) =>
  useQuery({
    queryKey: studioKeys.book(key ?? ""),
    queryFn: ({ signal }) => fetchBook(key ?? "", signal),
    enabled: Boolean(key),
  });

export const usePortfolioConfig = () =>
  useQuery({
    queryKey: studioKeys.portfolioConfig,
    queryFn: ({ signal }) => fetchPortfolioConfig(signal),
    staleTime: STALE_VOCABULARY_MS,
  });

export const useProof = (proofId: string | undefined, enabled = true) =>
  useQuery({
    queryKey: studioKeys.proof(proofId ?? ""),
    queryFn: ({ signal }) => fetchProof(proofId ?? "", signal),
    enabled: Boolean(proofId) && enabled,
    staleTime: STALE_VOCABULARY_MS,
  });

export const useQualityConfig = () =>
  useQuery({
    queryKey: studioKeys.qualityConfig,
    queryFn: ({ signal }) => fetchQualityConfig(signal),
    staleTime: STALE_VOCABULARY_MS,
  });

export const useSnapshot = (editionId: string | undefined, enabled = true) =>
  useQuery({
    queryKey: studioKeys.snapshot(editionId ?? ""),
    queryFn: ({ signal }) => fetchSnapshot(editionId ?? "", signal),
    enabled: Boolean(editionId) && enabled,
    staleTime: STALE_VOCABULARY_MS,
  });

export const useFindings = (editionId: string | null, enabled = true) =>
  useQuery({
    queryKey: studioKeys.findings(editionId),
    queryFn: ({ signal }) => fetchFindings(editionId, signal),
    enabled,
  });

export const useFlags = () => useQuery({ queryKey: studioKeys.flags, queryFn: ({ signal }) => fetchFlags(signal) });

export const useQualityCheck = (editionId: string | undefined, enabled = true) =>
  useQuery({
    queryKey: studioKeys.check(editionId ?? ""),
    queryFn: ({ signal }) => fetchQualityCheck(editionId ?? "", signal),
    enabled: Boolean(editionId) && enabled,
  });

export const useCauses = () => useQuery({ queryKey: studioKeys.causes, queryFn: ({ signal }) => fetchCauses(signal) });

export const useTrust = () => useQuery({ queryKey: studioKeys.trust, queryFn: ({ signal }) => fetchTrust(signal) });

function storeConcept(client: QueryClient, concept: ConceptDetail) {
  client.setQueryData(studioKeys.concept(concept.key), concept);
  void client.invalidateQueries({ queryKey: studioKeys.concepts });
  void client.invalidateQueries({ queryKey: studioKeys.books });
  if (concept.book) client.setQueryData(studioKeys.book(concept.key), concept.book);
  else client.removeQueries({ queryKey: studioKeys.book(concept.key) });
}

function storeBook(client: QueryClient, book: BookDetail) {
  client.setQueryData(studioKeys.book(book.key), book);
  void client.invalidateQueries({ queryKey: studioKeys.books });
  void client.invalidateQueries({ queryKey: studioKeys.concept(book.concept_key) });
}

/** Feedback changes review state everywhere a concept is listed, and can flag other books. */
function invalidateReview(client: QueryClient) {
  for (const prefix of ["findings", "check", "concept"]) {
    void client.invalidateQueries({ queryKey: ["studio", prefix] });
  }
  for (const queryKey of [studioKeys.flags, studioKeys.concepts, studioKeys.causes, studioKeys.trust]) {
    void client.invalidateQueries({ queryKey });
  }
}

export function usePreferCover(conceptKey: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ editionId, coverSlug }: { editionId: string; coverSlug: string | null }) =>
      setPreferredCover(conceptKey, editionId, coverSlug),
    onSuccess: (concept) => { storeConcept(client, concept); },
  });
}

export function useCompleteConcept(conceptKey: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ editionId, note }: { editionId: string; note?: string }) => completeConcept(conceptKey, editionId, note),
    onSuccess: (concept) => { storeConcept(client, concept); },
  });
}

export function useReopenConcept(conceptKey: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (note?: string) => reopenConcept(conceptKey, note),
    onSuccess: (concept) => { storeConcept(client, concept); },
  });
}

export function useCreateFinding() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (input: FindingInput) => createFinding(input),
    onSuccess: () => { invalidateReview(client); },
  });
}

export function usePatchFinding() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ id, patch }: { id: string; patch: FindingPatch }) => patchFinding(id, patch),
    onSuccess: () => { invalidateReview(client); },
  });
}

export function usePatchFlag() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ id, patch }: { id: string; patch: { status?: string; note?: string; resolution_note?: string } }) =>
      patchFlag(id, patch),
    onSuccess: () => { invalidateReview(client); },
  });
}

export function useBookMutations(bookKey: string) {
  const client = useQueryClient();
  const onSuccess = (book: BookDetail) => { storeBook(client, book); };
  return {
    patch: useMutation({
      mutationFn: (patch: { lifecycle?: string; category?: string | null; note?: string }) => patchBook(bookKey, patch),
      onSuccess,
    }),
    addListing: useMutation({
      mutationFn: (listing: { channel: string; url: string; label?: string }) => addListing(bookKey, listing),
      onSuccess,
    }),
    removeListing: useMutation({ mutationFn: (id: string) => removeListing(bookKey, id), onSuccess }),
    addSource: useMutation({
      mutationFn: (source: { kind: string; channel?: string; label: string; url?: string }) => addAnalyticsSource(bookKey, source),
      onSuccess,
    }),
    removeSource: useMutation({ mutationFn: (id: string) => removeAnalyticsSource(bookKey, id), onSuccess }),
    recordEvent: useMutation({ mutationFn: (event: BookEventInput) => recordBookEvent(bookKey, event), onSuccess }),
  };
}
