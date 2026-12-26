import { lazy, Suspense, useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";
import { SelectControl } from "../../components/ui/select-control";
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Form as RclForm } from "@vrooli/react-component-library/Form/1";
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";

import { Button } from "@vrooli/react-component-library/Button/2";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { photoLibraryClient, PhotoLibraryHTTPError, type PhotoAsset, type PhotoAssetReview, type PhotoAssetReviewFilters, type PhotoAssetStructuralFilters, type PhotoAssetViewState, type PhotoFaceDetection, type PhotoFolderReconciliationScanItem, type PhotoFolderSettings, type PhotoImportRepairItem, type PhotoImportRun, type PhotoImportRunItem, type PhotoPetDetection, type PhotoSubject, type PhotoTag, type PhotoUserTagSummary } from "../../api/photoLibrary";
import { JobState, jobsClient } from "../../api/jobs";
import type { PhotoCategory, PhotoCategorySuggestion } from "../../api/photoLibrary";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { choosePhotoDirectory, directoryPickerAvailable, forgetPhotoDirectory, hasRememberedPhotoDirectory, loadRememberedPhotoDirectory, readPhotoDirectoryFiles, rememberPhotoDirectory, requestPhotoDirectoryPermission } from "./photoDirectoryAccess";

const MetadataReindexPanel = lazy(() => import("./MetadataReindexPanel").then(({ MetadataReindexPanel: panel }) => ({ default: panel })));
const ThumbnailIndexPanel = lazy(() => import("./ThumbnailIndexPanel").then(({ ThumbnailIndexPanel: panel }) => ({ default: panel })));
const PhotoDataExportPanel = lazy(() => import("./PhotoDataExportPanel").then(({ PhotoDataExportPanel: panel }) => ({ default: panel })));
const PhotoDataImportPanel = lazy(() => import("./PhotoDataImportPanel").then(({ PhotoDataImportPanel: panel }) => ({ default: panel })));

function PhotoThumbnail({ libraryId, assetId, alt }: { libraryId: string; assetId: string; alt: string }) {
  const [src, setSrc] = useState("");
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let cancelled = false;
    let objectURL = "";
    const load = async () => {
      while (!cancelled) {
        try {
          const response = await fetch(photoLibraryClient.thumbnailURL(libraryId, assetId), { cache: "no-store" });
          if (response.status === 202) {
            const seconds = Number(response.headers.get("Retry-After") || "2");
            await new Promise((resolve) => window.setTimeout(resolve, Math.max(500, seconds * 1000)));
            continue;
          }
          if (!response.ok) throw new Error("preview unavailable");
          objectURL = URL.createObjectURL(await response.blob());
          if (!readFlag(() => cancelled)) setSrc(objectURL);
          return;
        } catch {
          if (!readFlag(() => cancelled)) setFailed(true);
          return;
        }
      }
    };
    void load();
    return () => {
      cancelled = true;
      if (objectURL) URL.revokeObjectURL(objectURL);
    };
  }, [libraryId, assetId]);
  if (src) return <img src={src} alt={alt} loading="lazy" className="h-full w-full object-contain" />;
  return <div className={`h-full w-full bg-app-border/30 ${failed ? "" : "animate-pulse"}`} role="status" aria-label={failed ? alt : `${alt} preview pending`} />;
}

const librariesKey = ["photo-libraries"];
const assetsKey = (libraryId: string, subjectId = "", search = "", sort = "newest", albumId = "", reviewFilters: PhotoAssetReviewFilters = {}, state: PhotoAssetViewState = "active", structuralFilters: PhotoAssetStructuralFilters = {}) => ["photo-assets", libraryId, subjectId, albumId, search, sort, reviewFilters, state, structuralFilters];
const assetsPrefix = (libraryId: string) => ["photo-assets", libraryId];
const foldersKey = (libraryId: string) => ["photo-folders", libraryId];
const removedFoldersKey = (libraryId: string) => ["photo-removed-folders", libraryId];
const savedSearchesKey = (libraryId: string) => ["photo-saved-searches", libraryId];
const albumsKey = (libraryId: string) => ["photo-albums", libraryId];
const tagsKey = (libraryId: string, assetId: string) => ["photo-tags", libraryId, assetId];
const assetReviewKey = (libraryId: string, assetId: string) => ["photo-asset-review", libraryId, assetId];
const categoriesKey = (libraryId: string, assetId: string) => ["photo-categories", libraryId, assetId];
const categoryOverrideKey = (libraryId: string, assetId: string) => ["photo-category-override", libraryId, assetId];
const categoryOverridesPrefix = (libraryId: string) => ["photo-category-override", libraryId];
const assetSubjectsKey = (libraryId: string, assetId: string) => ["photo-asset-subjects", libraryId, assetId];
const subjectGroupsKey = (libraryId: string) => ["photo-subject-groups", libraryId];
const facePolicyKey = (libraryId: string) => ["photo-face-policy", libraryId];
const petPolicyKey = (libraryId: string) => ["photo-pet-policy", libraryId];
const importRunsKey = (libraryId: string) => ["photo-import-runs", libraryId];
const importRepairQueueKey = (libraryId: string) => ["photo-import-repair-queue", libraryId];

function folderAvailabilityFailureCode(cause: unknown): "permission_denied" | "unavailable" {
  return cause instanceof DOMException && (cause.name === "NotAllowedError" || cause.name === "SecurityError")
    ? "permission_denied"
    : "unavailable";
}
const auditEventsKey = (libraryId: string) => ["photo-audit-events", libraryId];
const tagCatalogKey = (libraryId: string, query = "") => ["photo-tag-catalog", libraryId, query];
const importRunItemsKey = (libraryId: string, runId: string) => ["photo-import-run-items", libraryId, runId];
const faceDetectionsKey = (libraryId: string, assetId: string) => ["photo-face-detections", libraryId, assetId];
const petDetectionsKey = (libraryId: string, assetId: string) => ["photo-pet-detections", libraryId, assetId];
const assetLocationsKey = (libraryId: string, assetId: string) => ["photo-asset-locations", libraryId, assetId];
const folderReconciliationsKey = (libraryId: string, folderId: string) => ["photo-folder-reconciliations", libraryId, folderId];
const allPhotoCategories: PhotoCategory[] = ["documents", "people", "animals", "nature", "food", "architecture", "travel", "vehicles", "objects", "screenshots"];
const reviewStates: PhotoAssetReview["review_state"][] = ["unreviewed", "keep", "reject"];

function isOneOf<const Values extends readonly string[]>(values: Values, value: string): value is Values[number] {
  return values.includes(value);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function errorMessage(value: unknown): string {
  return value instanceof Error ? value.message : String(value);
}

function readFlag(value: () => boolean): boolean {
  return value();
}
const defaultFolderSettings: PhotoFolderSettings = {
  recursive: true,
  max_depth: 64,
  preserve_hierarchy: true,
  suggest_categories_on_import: false,
  include_patterns: [],
  exclude_patterns: [],
  accepted_formats: [],
  default_tags: [],
  duplicate_handling: "merge",
  metadata_policy: "none",
};
const newFolderSettings = (): PhotoFolderSettings => ({ ...defaultFolderSettings, metadata_policy: "" });

const maxPhotoFileBytes = 64 * 1024 * 1024;
type ImportOutcomeCode = NonNullable<PhotoImportRunItem["outcome_code"]>;

function headerText(header: Uint8Array, start: number, length: number): string {
  return String.fromCharCode(...header.slice(start, start + length));
}

function supportedPhotoFormat(header: Uint8Array): "jpeg" | "png" | "gif" | "webp" | "avif" | "heic" | "tiff" | "bmp" | "" {
  if (header[0] === 0xff && header[1] === 0xd8 && header[2] === 0xff) return "jpeg";
  if (header.length >= 8 && header[0] === 0x89 && header[1] === 0x50 && header[2] === 0x4e && header[3] === 0x47
    && header[4] === 0x0d && header[5] === 0x0a && header[6] === 0x1a && header[7] === 0x0a) return "png";
  if (header.length >= 6 && String.fromCharCode(...header.slice(0, 6)) === "GIF87a") return "gif";
  if (header.length >= 6 && String.fromCharCode(...header.slice(0, 6)) === "GIF89a") return "gif";
  if (header.length >= 16 && headerText(header, 0, 4) === "RIFF" && headerText(header, 8, 4) === "WEBP" && headerText(header, 12, 3) === "VP8") return "webp";
  if (header.length >= 12 && headerText(header, 4, 4) === "ftyp") {
    const brand = headerText(header, 8, 4);
    if (brand === "avif" || brand === "avis") return "avif";
    if (brand === "heic") return "heic";
  }
  if (header.length >= 4 && ((headerText(header, 0, 4) === "II*\0") || (headerText(header, 0, 4) === "MM\0*"))) return "tiff";
  if (header.length >= 2 && headerText(header, 0, 2) === "BM") return "bmp";
  return "";
}

function photoAdmissionOutcome(file: File, header: Uint8Array, acceptedFormats: string[] = []): ImportOutcomeCode | "" {
  const format = supportedPhotoFormat(header);
  if (!format) {
    const looksLikeImage = file.type.startsWith("image/") || /\.(avif|bmp|cr2|dng|heic|heif|jpe?g|nef|png|gif|raw|tiff?|webp)$/i.test(file.name);
    return looksLikeImage ? "unsupported_format" : "unsupported_media";
  }
  if (acceptedFormats.length > 0 && !acceptedFormats.includes(format)) return "excluded_by_settings";
  return file.size > maxPhotoFileBytes ? "too_large" : "";
}

function watchImportLease(libraryId: string, runId: string, leaseToken: string, onLost: () => void): () => void {
  let active = true;
  let heartbeatPending = false;
  const timer = window.setInterval(() => {
    if (!active || heartbeatPending) return;
    heartbeatPending = true;
    void photoLibraryClient.heartbeatImportRun(libraryId, runId, leaseToken)
      .catch(() => {
        if (!active) return;
        active = false;
        window.clearInterval(timer);
        onLost();
      })
      .finally(() => { heartbeatPending = false; });
  }, 10_000);
  return () => {
    active = false;
    window.clearInterval(timer);
  };
}

function basicMetadata(asset: PhotoAsset): Record<string, string> {
  if (!asset.metadata_json) return {};
  try {
    const value: unknown = JSON.parse(asset.metadata_json);
    if (!value || typeof value !== "object" || Array.isArray(value)) return {};
    return Object.fromEntries(Object.entries(value).filter((entry): entry is [string, string] => entry[0] !== "metadata_policy" && typeof entry[1] === "string" && entry[1].length > 0));
  } catch {
    return {};
  }
}

interface DescriptiveMetadataValue {
  value: string;
  source: "iptc_iim" | "xmp";
}

function descriptiveMetadata(asset: PhotoAsset): Record<string, DescriptiveMetadataValue[]> {
  if (!asset.metadata_json) return {};
  try {
    const root: unknown = JSON.parse(asset.metadata_json);
    if (!isRecord(root) || !isRecord(root.descriptive_metadata) || !isRecord(root.descriptive_metadata.fields)) return {};
    const fields: Record<string, DescriptiveMetadataValue[]> = {};
    for (const [field, rawValues] of Object.entries(root.descriptive_metadata.fields)) {
      if (!Array.isArray(rawValues)) continue;
      const values = rawValues.flatMap((raw): DescriptiveMetadataValue[] => {
        if (!isRecord(raw)) return [];
        const value = raw;
        if (typeof value.value !== "string" || !value.value || (value.source !== "xmp" && value.source !== "iptc_iim")) return [];
        return [{ value: value.value, source: value.source }];
      });
      if (values.length) fields[field] = values;
    }
    return fields;
  } catch {
    return {};
  }
}

function captureDateGroup(asset: PhotoAsset, timezone: string): { key: string; label: string } {
  const value = basicMetadata(asset).capture_time_utc;
  if (!value) return { key: "unknown", label: "" };
  const date = new Date(value);
  if (!Number.isFinite(date.getTime())) return { key: "unknown", label: "" };
  try {
    const formatter = new Intl.DateTimeFormat(undefined, { timeZone: timezone, year: "numeric", month: "2-digit", day: "2-digit" });
    const parts = Object.fromEntries(formatter.formatToParts(date).map(({ type, value: part }) => [type, part]));
    const key = `${parts.year ?? ""}-${parts.month ?? ""}-${parts.day ?? ""}`;
    return { key, label: new Intl.DateTimeFormat(undefined, { timeZone: timezone, dateStyle: "full" }).format(date) };
  } catch {
    return { key: "unknown", label: "" };
  }
}

function parsePatterns(value: string): string[] {
  return value.split(/\r?\n/).map((pattern) => pattern.trim()).filter(Boolean);
}

function matchesPattern(pattern: string, value: string): boolean {
  let expression = "^";
  for (let index = 0; index < pattern.length; index += 1) {
    const character = pattern[index];
    if (character === "*" && pattern[index + 1] === "*") {
      if (pattern[index + 2] === "/") {
        expression += "(?:.*/)?";
        index += 2;
      } else {
        expression += ".*";
        index += 1;
      }
    } else if (character === "*") {
      expression += "[^/]*";
    } else if (character === "?") {
      expression += "[^/]";
    } else {
      expression += ".^$+?()[]{}|\\".includes(character ?? "") ? `\\${character ?? ""}` : character ?? "";
    }
  }
  expression += "$";
  return new RegExp(expression).test(value);
}

function allowedByFolderSettings(relativePath: string, settings: PhotoFolderSettings): boolean {
  const depth = relativePath.split("/").length;
  if (!settings.recursive && depth > 1) return false;
  if (settings.recursive && settings.max_depth > 0 && depth > settings.max_depth) return false;
  const includes = settings.include_patterns ?? [];
  const excludes = settings.exclude_patterns ?? [];
  if (includes.length > 0 && !includes.some((pattern) => matchesPattern(pattern, relativePath))) return false;
  return !excludes.some((pattern) => matchesPattern(pattern, relativePath));
}

function faceOverlayStyle(face: PhotoFaceDetection, asset: PhotoAsset): CSSProperties {
  const scale = Math.min(1 / asset.width, 1 / asset.height);
  const offsetX = (1 - asset.width * scale) / 2;
  const offsetY = (1 - asset.height * scale) / 2;
  return {
    left: `${(offsetX + face.x * asset.width * scale) * 100}%`,
    top: `${(offsetY + face.y * asset.height * scale) * 100}%`,
    width: `${face.width * asset.width * scale * 100}%`,
    height: `${face.height * asset.height * scale * 100}%`,
  };
}

function petOverlayStyle(detection: PhotoPetDetection, asset: PhotoAsset): CSSProperties {
  const scale = Math.min(1 / asset.width, 1 / asset.height);
  const offsetX = (1 - asset.width * scale) / 2;
  const offsetY = (1 - asset.height * scale) / 2;
  return {
    left: `${(offsetX + detection.x * asset.width * scale) * 100}%`,
    top: `${(offsetY + detection.y * asset.height * scale) * 100}%`,
    width: `${detection.width * asset.width * scale * 100}%`,
    height: `${detection.height * asset.height * scale * 100}%`,
  };
}

async function suggestAssetCategories(
  asset: Pick<PhotoAsset, "id" | "library_id">,
  onProgress: (progress: number) => void,
): Promise<void> {
  const submitted = await photoLibraryClient.startCategorySuggestion(asset.library_id, asset.id, crypto.randomUUID());
  for await (const event of jobsClient.watchJob({ id: submitted.job_id })) onProgress(event.progress);
  const terminal = await jobsClient.getJob({ id: submitted.job_id });
  const job = terminal.job;
  if (!job || job.state !== JobState.SUCCEEDED || !job.resultRef) {
    throw new Error(job?.error || "Category suggestion job failed.");
  }
  await photoLibraryClient.saveCategorySuggestions(asset.library_id, asset.id, submitted.model_id, job.id);
}

function categoryLabelKey(category: PhotoCategory): keyof typeof strings.photoLibrary.category {
  const labels: Record<PhotoCategory, keyof typeof strings.photoLibrary.category> = {
    documents: "documents",
    people: "people",
    animals: "animals",
    nature: "nature",
    food: "food",
    architecture: "architecture",
    travel: "travel",
    vehicles: "vehicles",
    objects: "objects",
    screenshots: "screenshots",
  };
  return labels[category];
}

function selectedRootName(files: File[]): string {
  const relativePath = files[0]?.webkitRelativePath || files[0]?.name || "Selected folder";
  return relativePath.split("/").filter(Boolean)[0] || "Selected folder";
}

function pathWithinFolder(file: File): string {
  const parts = (file.webkitRelativePath || file.name).split("/").filter(Boolean);
  return parts.length > 1 ? parts.slice(1).join("/") : file.name;
}

async function flattenedPath(file: File): Promise<string> {
  const relativePath = pathWithinFolder(file);
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(relativePath));
  const suffix = Array.from(new Uint8Array(digest).slice(0, 6), (byte) => byte.toString(16).padStart(2, "0")).join("");
  const slash = relativePath.lastIndexOf("/");
  const parent = slash >= 0 ? `${relativePath.slice(0, slash).split("/").join("_")}__` : "";
  const basename = slash >= 0 ? relativePath.slice(slash + 1) : relativePath;
  const dot = basename.lastIndexOf(".");
  const stem = dot > 0 ? basename.slice(0, dot) : basename;
  const extension = dot > 0 ? basename.slice(dot) : "";
  return `${parent}${stem}~${suffix}${extension}`;
}

function PhotoAssetCard({
  asset,
  subjects,
  selected,
  disabled,
  selectionDisabled,
  faceDetectionEnabled,
  petDetectionEnabled,
  petDetectionRevision,
  viewState,
  onToggleSelected,
  onToggleTrash,
}: {
  asset: PhotoAsset;
  subjects: PhotoSubject[];
  selected: boolean;
  disabled: boolean;
  selectionDisabled: boolean;
  faceDetectionEnabled: boolean;
  petDetectionEnabled: boolean;
  petDetectionRevision: number;
  viewState: PhotoAssetViewState;
  onToggleSelected: () => void;
  onToggleTrash: () => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [showTags, setShowTags] = useState(false);
  const [showReview, setShowReview] = useState(false);
  const [showCategories, setShowCategories] = useState(false);
  const [showSubjects, setShowSubjects] = useState(false);
  const [showFaces, setShowFaces] = useState(false);
  const [showPetDetections, setShowPetDetections] = useState(false);
  const [showSourceLocations, setShowSourceLocations] = useState(false);
  const [showSourceStateEvidence, setShowSourceStateEvidence] = useState(false);
  const [selectedSubjectId, setSelectedSubjectId] = useState("");
  const [newTag, setNewTag] = useState("");
  const [error, setError] = useState("");
  const [reviewDraft, setReviewDraft] = useState<Pick<PhotoAssetReview, "rating" | "favorite" | "review_state" | "note">>({ rating: 0, favorite: false, review_state: "unreviewed", note: "" });
  const [categoryProgress, setCategoryProgress] = useState("");
  const [categoryOverrideDraft, setCategoryOverrideDraft] = useState<PhotoCategory[]>([]);
  const [faceProgress, setFaceProgress] = useState("");
  const [petProgress, setPetProgress] = useState("");
  const tagQuery = useQuery({
    queryKey: tagsKey(asset.library_id, asset.id),
    queryFn: () => photoLibraryClient.listTags(asset.library_id, asset.id),
    enabled: showTags,
  });
  const tags = tagQuery.data?.tags ?? [];
  const importedTagEvidence = tagQuery.data?.imported_evidence ?? [];
  const reviewQuery = useQuery({
    queryKey: assetReviewKey(asset.library_id, asset.id),
    queryFn: () => photoLibraryClient.getAssetReview(asset.library_id, asset.id),
    enabled: showReview,
  });
  useEffect(() => {
    if (!reviewQuery.data) return;
    const { rating, favorite, review_state, note } = reviewQuery.data;
    setReviewDraft({ rating, favorite, review_state, note });
  }, [reviewQuery.data]);
  const activeTags = tags.filter((tag) => !tag.removed_at);
  const removedTags = tags.filter((tag) => tag.assignment_source === "user" && tag.removed_at);
  const categoryQuery = useQuery({
    queryKey: categoriesKey(asset.library_id, asset.id),
    queryFn: () => photoLibraryClient.listCategorySuggestions(asset.library_id, asset.id),
    enabled: showCategories,
  });
  const categorySuggestions = categoryQuery.data?.suggestions ?? [];
  const importedCategoryEvidence = categoryQuery.data?.imported_evidence ?? [];
  const categoryOverrideQuery = useQuery({
    queryKey: categoryOverrideKey(asset.library_id, asset.id),
    queryFn: () => photoLibraryClient.getCategoryOverride(asset.library_id, asset.id),
    enabled: showCategories,
  });
  const categoryOverride = categoryOverrideQuery.data?.override;
  useEffect(() => {
    if (!categoryOverride || categoryQuery.isLoading) return;
    setCategoryOverrideDraft(categoryOverride.override_set
      ? categoryOverride.categories
      : categorySuggestions.filter((suggestion) => suggestion.review_state !== "rejected").map((suggestion) => suggestion.category));
  }, [categoryOverride, categoryQuery.isLoading, categorySuggestions]);
  const effectiveCategories = categoryOverride?.override_set
    ? categoryOverride.categories
    : categorySuggestions.filter((suggestion) => suggestion.review_state !== "rejected").map((suggestion) => suggestion.category);
  const subjectQuery = useQuery({
    queryKey: assetSubjectsKey(asset.library_id, asset.id),
    queryFn: () => photoLibraryClient.listAssetSubjects(asset.library_id, asset.id),
    enabled: showSubjects,
  });
  const assignedSubjects = subjectQuery.data?.subjects ?? [];
  const faceQuery = useQuery({
    queryKey: faceDetectionsKey(asset.library_id, asset.id),
    queryFn: () => photoLibraryClient.listFaceDetections(asset.library_id, asset.id),
    enabled: showFaces,
  });
  const faces = faceQuery.data?.faces ?? [];
  const importedFaceEvidence = faceQuery.data?.imported_evidence ?? [];
  const petQuery = useQuery({
    queryKey: petDetectionsKey(asset.library_id, asset.id),
    queryFn: () => photoLibraryClient.listPetDetections(asset.library_id, asset.id),
    enabled: showPetDetections,
  });
  const petDetections = petQuery.data?.detections ?? [];
  const importedPetEvidence = petQuery.data?.imported_evidence ?? [];
  const sourceLocationsQuery = useInfiniteQuery({
    queryKey: assetLocationsKey(asset.library_id, asset.id),
    queryFn: ({ pageParam }) => photoLibraryClient.listAssetLocations(asset.library_id, asset.id, pageParam),
    initialPageParam: "",
    getNextPageParam: (page) => page.next_cursor || undefined,
    enabled: showSourceLocations,
  });
  const sourceLocations = sourceLocationsQuery.data?.pages.flatMap((page) => page.locations) ?? [];
  const sourceStateEvidenceQuery = useQuery({
    queryKey: ["photo-imported-asset-state-evidence", asset.library_id, asset.id],
    queryFn: () => photoLibraryClient.listImportedAssetStateEvidence(asset.library_id, asset.id),
    enabled: showSourceStateEvidence,
  });
  const sourceStateEvidence = sourceStateEvidenceQuery.data?.evidence ?? [];
  const people = subjects.filter((subject) => subject.kind === "person");
  const pets = subjects.filter((subject) => subject.kind === "pet");
  const metadata = basicMetadata(asset);
  const descriptive = descriptiveMetadata(asset);
  const metadataSources = (values: DescriptiveMetadataValue[]) => [...new Set(values.map((value) => value.source))]
    .map((source) => source === "xmp" ? t(strings.photoLibrary.metadataSourceXMP) : t(strings.photoLibrary.metadataSourceIPTC))
    .join(", ");

  const runFaceDetection = async () => {
    setError("");
    setFaceProgress(t(strings.photoLibrary.faceDetectionRunning));
    try {
      await photoLibraryClient.detectFaces(asset.library_id, asset.id);
      setShowFaces(true);
      await queryClient.invalidateQueries({ queryKey: faceDetectionsKey(asset.library_id, asset.id) });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.faceDetectionFailed));
    } finally {
      setFaceProgress("");
    }
  };

  const assignFace = async (face: PhotoFaceDetection, subjectId: string) => {
    setError("");
    try {
      if (subjectId) await photoLibraryClient.assignFaceSubject(asset.library_id, asset.id, face.id, subjectId);
      else if (face.subject_id) await photoLibraryClient.removeFaceSubject(asset.library_id, asset.id, face.id);
      await queryClient.invalidateQueries({ queryKey: faceDetectionsKey(asset.library_id, asset.id) });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.faceAssignmentFailed));
    }
  };

  const runPetDetection = async () => {
    setError("");
    setPetProgress(t(strings.photoLibrary.petDetectionRunning));
    try {
      if (petDetectionRevision <= 0) throw new Error(t(strings.photoLibrary.petDetectionFailed));
      const submitted = await photoLibraryClient.startPetDetectionJob(asset.library_id, asset.id, crypto.randomUUID());
      for await (const event of jobsClient.watchJob({ id: submitted.job_id })) {
        setPetProgress(t(strings.photoLibrary.petDetectionProgress, { progress: event.progress }));
      }
      const terminal = await jobsClient.getJob({ id: submitted.job_id });
      const job = terminal.job;
      if (!job || job.state !== JobState.SUCCEEDED || !job.resultRef) throw new Error(job?.error || t(strings.photoLibrary.petDetectionFailed));
      await photoLibraryClient.savePetDetections(asset.library_id, asset.id, submitted.revision, submitted.model_id, job.id);
      setShowPetDetections(true);
      await queryClient.invalidateQueries({ queryKey: petDetectionsKey(asset.library_id, asset.id) });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.petDetectionFailed));
    } finally {
      setPetProgress("");
    }
  };

  const assignPet = async (detection: PhotoPetDetection, subjectId: string) => {
    setError("");
    try {
      if (subjectId) await photoLibraryClient.assignPetSubject(asset.library_id, asset.id, detection.id, subjectId);
      else if (detection.subject_id) await photoLibraryClient.removePetSubject(asset.library_id, asset.id, detection.id);
      await queryClient.invalidateQueries({ queryKey: petDetectionsKey(asset.library_id, asset.id) });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.petAssignmentFailed));
    }
  };

  const suggestCategories = async () => {
    setError("");
    setCategoryProgress(t(strings.photoLibrary.categoryStarting));
    try {
      await suggestAssetCategories(
        asset,
        (value) => setCategoryProgress(t(strings.photoLibrary.categoryRunning, { progress: value })),
      );
      setShowCategories(true);
      await queryClient.invalidateQueries({ queryKey: categoriesKey(asset.library_id, asset.id) });
      setCategoryProgress("");
    } catch (cause) {
      setCategoryProgress("");
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.categoryFailed));
    }
  };

  const reviewCategory = async (suggestion: PhotoCategorySuggestion, reviewState: "accepted" | "rejected") => {
    setError("");
    try {
      await photoLibraryClient.reviewCategorySuggestion(asset.library_id, asset.id, suggestion.id, reviewState);
      await queryClient.invalidateQueries({ queryKey: categoriesKey(asset.library_id, asset.id) });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.categoryReviewFailed));
    }
  };

  const saveCategoryOverride = async () => {
    setError("");
    try {
      await photoLibraryClient.setCategoryOverride(asset.library_id, asset.id, categoryOverrideDraft);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: categoryOverrideKey(asset.library_id, asset.id) }),
        queryClient.invalidateQueries({ queryKey: assetsPrefix(asset.library_id) }),
      ]);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.categoryOverrideFailed));
    }
  };

  const clearCategoryOverride = async () => {
    setError("");
    try {
      await photoLibraryClient.clearCategoryOverride(asset.library_id, asset.id);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: categoryOverrideKey(asset.library_id, asset.id) }),
        queryClient.invalidateQueries({ queryKey: assetsPrefix(asset.library_id) }),
      ]);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.categoryOverrideFailed));
    }
  };

  const addTag = async () => {
    const label = newTag.trim();
    if (!label) return;
    setError("");
    try {
      await photoLibraryClient.addTag(asset.library_id, asset.id, label);
      setNewTag("");
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: tagsKey(asset.library_id, asset.id) }),
        queryClient.invalidateQueries({ queryKey: tagCatalogKey(asset.library_id) }),
      ]);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.tagFailed));
    }
  };

  const saveReview = async () => {
    setError("");
    try {
      const review = await photoLibraryClient.saveAssetReview(asset.library_id, asset.id, reviewDraft);
      setReviewDraft({ rating: review.rating, favorite: review.favorite, review_state: review.review_state, note: review.note });
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: assetReviewKey(asset.library_id, asset.id) }),
        queryClient.invalidateQueries({ queryKey: assetsPrefix(asset.library_id) }),
      ]);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.reviewSaveFailed));
    }
  };

  const removeTag = async (tag: PhotoTag) => {
    setError("");
    try {
      await photoLibraryClient.removeTag(asset.library_id, asset.id, tag.id);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: tagsKey(asset.library_id, asset.id) }),
        queryClient.invalidateQueries({ queryKey: tagCatalogKey(asset.library_id) }),
      ]);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.tagFailed));
    }
  };

  const restoreTag = async (tag: PhotoTag) => {
    setError("");
    try {
      await photoLibraryClient.restoreTag(asset.library_id, asset.id, tag.id);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: tagsKey(asset.library_id, asset.id) }),
        queryClient.invalidateQueries({ queryKey: tagCatalogKey(asset.library_id) }),
      ]);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.tagFailed));
    }
  };

  const assignSubject = async () => {
    if (!selectedSubjectId) return;
    setError("");
    try {
      await photoLibraryClient.assignSubject(asset.library_id, asset.id, selectedSubjectId);
      await queryClient.invalidateQueries({ queryKey: assetSubjectsKey(asset.library_id, asset.id) });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.subjectFailed));
    }
  };

  const removeSubject = async (subject: PhotoSubject) => {
    setError("");
    try {
      await photoLibraryClient.removeSubject(asset.library_id, asset.id, subject.id);
      await queryClient.invalidateQueries({ queryKey: assetSubjectsKey(asset.library_id, asset.id) });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.subjectFailed));
    }
  };

  return (
    <li className="overflow-hidden rounded-panel border border-app-border bg-app-surface">
      <div className="relative aspect-square w-full overflow-hidden bg-black/5">
        <a
          href={photoLibraryClient.assetURL(asset.library_id, asset.id)}
          target="_blank"
          rel="noreferrer"
          aria-label={t(strings.photoLibrary.openOriginalPhoto)}
          className="block h-full w-full"
        >
          <PhotoThumbnail key={`${asset.library_id}:${asset.id}`} libraryId={asset.library_id} assetId={asset.id} alt={asset.relative_path} />
        </a>
        {faceDetectionEnabled && showFaces && faces.map((face) => (
          <span
            key={face.id}
            className={`absolute border-2 ${face.subject_id ? "border-emerald-500" : "border-amber-400"}`}
            style={faceOverlayStyle(face, asset)}
            title={face.subject_label || t(strings.photoLibrary.faceUnassigned, { index: face.index + 1 })}
            aria-hidden="true"
          />
        ))}
        {petDetectionEnabled && showPetDetections && petDetections.map((detection) => (
          <span
            key={detection.id}
            className={`absolute border-2 ${detection.subject_id ? "border-sky-500" : "border-amber-400"}`}
            style={petOverlayStyle(detection, asset)}
            title={detection.subject_label || `${detection.label} · ${detection.model_id}`}
            aria-hidden="true"
          />
        ))}
      </div>
      <div className="flex flex-col gap-2 p-2">
        <p className="truncate text-xs text-app-muted-foreground" title={asset.relative_path}>{asset.relative_path}</p>
        {asset.location_count > 0 && (
          <>
            <Button size="sm" variant="ghost" onClick={() => setShowSourceLocations((value) => !value)} aria-expanded={showSourceLocations}>
              {t(showSourceLocations ? strings.photoLibrary.hideSourceLocations : strings.photoLibrary.showSourceLocations, { count: asset.location_count })}
            </Button>
            {showSourceLocations && (
              <div className="flex flex-col gap-2 rounded-control border border-app-border p-2" aria-label={t(strings.photoLibrary.sourceLocations)}>
                {sourceLocationsQuery.isLoading && <p role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loadingSourceLocations)}</p>}
                {sourceLocationsQuery.error && <p role="alert" className="text-xs text-app-danger">{t(strings.photoLibrary.sourceLocationsFailed)}</p>}
                <ul className="flex flex-col gap-2">
                  {sourceLocations.map((location) => (
                    <li key={`${location.source_folder_id}:${location.relative_path}`} className="break-all text-xs text-app-muted-foreground">
                      <span className="font-medium text-app-foreground">{location.source_folder_label}{location.source_folder_removed ? ` · ${t(strings.photoLibrary.sourceFolderArchived)}` : ""}</span>
                      <span className="block">{location.relative_path}</span>
                      <time className="block" dateTime={location.imported_at}>{new Date(location.imported_at).toLocaleString()}</time>
                    </li>
                  ))}
                </ul>
                {sourceLocationsQuery.hasNextPage && (
                  <Button size="sm" variant="ghost" onClick={() => void sourceLocationsQuery.fetchNextPage()} disabled={sourceLocationsQuery.isFetchingNextPage}>
                    {t(strings.photoLibrary.loadMoreSourceLocations)}
                  </Button>
                )}
              </div>
            )}
          </>
        )}
        {(Object.keys(metadata).length > 0 || Object.keys(descriptive).length > 0 || asset.orientation > 1) && (
          <dl className="grid grid-cols-[auto_1fr] gap-x-2 gap-y-1 text-xs text-app-muted-foreground" aria-label={t(strings.photoLibrary.metadataDetails)}>
            {metadata.capture_time && <><dt>{t(strings.photoLibrary.metadataCaptureTime)}</dt><dd>{metadata.capture_time}</dd></>}
            {(metadata.camera_make || metadata.camera_model) && <><dt>{t(strings.photoLibrary.metadataCamera)}</dt><dd>{[metadata.camera_make, metadata.camera_model].filter(Boolean).join(" ")}</dd></>}
            {metadata.lens && <><dt>{t(strings.photoLibrary.metadataLens)}</dt><dd>{metadata.lens}</dd></>}
            {metadata.exposure && <><dt>{t(strings.photoLibrary.metadataExposure)}</dt><dd>{metadata.exposure}</dd></>}
            {metadata.f_number && <><dt>{t(strings.photoLibrary.metadataFNumber)}</dt><dd>{metadata.f_number}</dd></>}
            {metadata.iso && <><dt>{t(strings.photoLibrary.metadataISO)}</dt><dd>{metadata.iso}</dd></>}
            {metadata.focal_length && <><dt>{t(strings.photoLibrary.metadataFocalLength)}</dt><dd>{metadata.focal_length}</dd></>}
            {descriptive.title && <><dt>{t(strings.photoLibrary.metadataTitle)}</dt><dd>{descriptive.title.map((value) => value.value).join(" · ")} <span>({metadataSources(descriptive.title)})</span></dd></>}
            {descriptive.description && <><dt>{t(strings.photoLibrary.metadataDescription)}</dt><dd>{descriptive.description.map((value) => value.value).join(" · ")} <span>({metadataSources(descriptive.description)})</span></dd></>}
            {descriptive.headline && <><dt>{t(strings.photoLibrary.metadataHeadline)}</dt><dd>{descriptive.headline.map((value) => value.value).join(" · ")} <span>({metadataSources(descriptive.headline)})</span></dd></>}
            {descriptive.keywords && <><dt>{t(strings.photoLibrary.metadataKeywords)}</dt><dd>{descriptive.keywords.map((value) => value.value).join(", ")} <span>({metadataSources(descriptive.keywords)})</span></dd></>}
            {asset.orientation > 1 && <><dt>{t(strings.photoLibrary.metadataOrientation)}</dt><dd>{asset.orientation}</dd></>}
          </dl>
        )}
        <Button size="sm" variant="ghost" onClick={() => setShowSourceStateEvidence((value) => !value)} aria-expanded={showSourceStateEvidence}>
          {t(showSourceStateEvidence ? strings.photoLibrary.hideSourceStateEvidence : strings.photoLibrary.showSourceStateEvidence)}
        </Button>
        {showSourceStateEvidence && (
          <div className="rounded-control border border-app-border p-2">
            <p className="mb-1 text-xs font-medium text-app-foreground">{t(strings.photoLibrary.sourceStateEvidenceHeading)}</p>
            <p className="mb-2 text-xs text-app-muted-foreground">{t(strings.photoLibrary.sourceStateEvidenceHelp)}</p>
            {sourceStateEvidenceQuery.isLoading ? <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p> : sourceStateEvidence.length === 0
              ? <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.noSourceStateEvidence)}</p>
              : sourceStateEvidence.map((evidence) => <div key={`${evidence.source_package_fingerprint}:${evidence.source_record_sequence}`} className="mb-2 border-t border-app-border pt-2 text-xs text-app-muted-foreground">
                <p>{evidence.source_lifecycle_state} · {evidence.source_media_type} · {evidence.source_width}×{evidence.source_height} · {evidence.evidence_status}</p>
                <p>{evidence.source_imported_at}{evidence.source_capture_time_utc ? ` · ${evidence.source_capture_time_utc}` : ""}</p>
                <pre className="mt-1 max-h-40 overflow-auto whitespace-pre-wrap break-words">{JSON.stringify(evidence.source_metadata, null, 2)}</pre>
              </div>)}
            {sourceStateEvidenceQuery.data?.truncated && <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.sourceStateEvidenceTruncated)}</p>}
          </div>
        )}
        <label className="flex items-center gap-2 text-xs text-app-muted-foreground">
          <RclCheckbox checked={selected} onChange={onToggleSelected} disabled={disabled || selectionDisabled || Boolean(categoryProgress)} className="h-4 w-4 accent-app-primary" />
          {t(selected ? strings.photoLibrary.deselectPhoto : strings.photoLibrary.selectPhoto)}
        </label>
        <Button size="sm" variant="ghost" onClick={onToggleTrash} disabled={disabled}>
          {t(viewState === "trash" ? strings.photoLibrary.restorePhoto : strings.photoLibrary.movePhotoToTrash)}
        </Button>
        <Button size="sm" variant="ghost" onClick={() => setShowReview((value) => !value)} aria-expanded={showReview}>
          {t(showReview ? strings.photoLibrary.hideReview : strings.photoLibrary.editReview)}
        </Button>
        {showReview && (
          reviewQuery.isLoading ? <p role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p> : (
            <RclForm onSubmit={() => void saveReview()} aria-label={t(strings.photoLibrary.assetReview)}>
              <div className="flex flex-col gap-2 rounded-control border border-app-border p-2">
              <label className="flex items-center gap-2 text-xs text-app-muted-foreground">
                {t(strings.photoLibrary.rating)}
                <SelectControl value={reviewDraft.rating} onChange={(event) => setReviewDraft((value) => ({ ...value, rating: Number(event.target.value) }))} className="h-8 rounded-control border border-app-border bg-app-surface px-2 text-xs text-app-foreground">
                  {[0, 1, 2, 3, 4, 5].map((rating) => <option key={rating} value={rating}>{rating === 0 ? t(strings.photoLibrary.unrated) : rating}</option>)}
                </SelectControl>
              </label>
              <label className="flex items-center gap-2 text-xs text-app-muted-foreground">
                <RclCheckbox checked={reviewDraft.favorite} onChange={(event) => setReviewDraft((value) => ({ ...value, favorite: event.target.checked }))} className="h-4 w-4 accent-app-primary" />
                {t(strings.photoLibrary.favorite)}
              </label>
              <label className="flex items-center gap-2 text-xs text-app-muted-foreground">
                {t(strings.photoLibrary.reviewState)}
                <SelectControl value={reviewDraft.review_state} onChange={(event) => {
                  const reviewState = event.target.value;
                  if (isOneOf(reviewStates, reviewState)) setReviewDraft((value) => ({ ...value, review_state: reviewState }));
                }} className="h-8 rounded-control border border-app-border bg-app-surface px-2 text-xs text-app-foreground">
                  <option value="unreviewed">{t(strings.photoLibrary.unreviewed)}</option>
                  <option value="keep">{t(strings.photoLibrary.keepPhoto)}</option>
                  <option value="reject">{t(strings.photoLibrary.rejectPhoto)}</option>
                </SelectControl>
              </label>
              <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
                {t(strings.photoLibrary.note)}
                <RclTextarea value={reviewDraft.note} onChange={(event) => setReviewDraft((value) => ({ ...value, note: event.target.value }))} maxLength={2000} rows={3} className="rounded-control border border-app-border bg-app-surface p-2 text-xs text-app-foreground" />
              </label>
              <Button size="sm" type="submit" disabled={disabled || reviewQuery.isFetching}>{t(strings.photoLibrary.saveReview)}</Button>
              </div>
            </RclForm>
          )
        )}
        <Button size="sm" onClick={() => void suggestCategories()} disabled={disabled || Boolean(categoryProgress)}>
          {t(strings.photoLibrary.suggestCategories)}
        </Button>
        {categoryProgress && <p role="status" className="text-xs text-app-muted-foreground">{categoryProgress}</p>}
        <Button size="sm" onClick={() => setShowCategories((value) => !value)} aria-expanded={showCategories}>
          {t(showCategories ? strings.photoLibrary.hideCategories : strings.photoLibrary.viewCategories)}
        </Button>
        {showCategories && (
          <div className="flex flex-col gap-2" aria-label={t(strings.photoLibrary.categorySuggestions)}>
            {categoryOverrideQuery.isLoading ? <p role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p> : (
              <div className="rounded-control border border-app-border p-2">
                <p className="text-xs font-medium text-app-foreground">{t(strings.photoLibrary.effectiveCategories)}</p>
                <p className="mt-1 text-xs text-app-muted-foreground">{t(categoryOverride?.override_set ? strings.photoLibrary.categoryOverrideSet : strings.photoLibrary.categoryOverrideUnset)}</p>
                <p className="mt-1 text-xs text-app-muted-foreground">{t(strings.photoLibrary.categoryOverrideHelp)}</p>
                {effectiveCategories.length > 0 && (
                  <div className="mt-1 flex flex-wrap gap-1">
                    {effectiveCategories.map((category) => <span key={category} className="rounded-control bg-app-surface-muted px-2 py-1 text-xs">{t(strings.photoLibrary.category[categoryLabelKey(category)])}</span>)}
                  </div>
                )}
                <fieldset className="mt-2 flex flex-col gap-1 text-xs text-app-muted-foreground">
                  <legend>{t(strings.photoLibrary.effectiveCategories)}</legend>
                  {allPhotoCategories.map((category) => (
                    <RclCheckbox
                      key={category}
                      label={t(strings.photoLibrary.category[categoryLabelKey(category)])}
                      checked={categoryOverrideDraft.includes(category)}
                      onCheckedChange={(checked) => setCategoryOverrideDraft((current) => checked ? [...current, category] : current.filter((item) => item !== category))}
                    />
                  ))}
                </fieldset>
                <div className="mt-2 flex flex-wrap gap-2">
                  <Button size="sm" onClick={() => void saveCategoryOverride()} disabled={categoryOverrideQuery.isFetching}>{t(strings.photoLibrary.saveCategoryOverride)}</Button>
                  {categoryOverride?.override_set && <Button size="sm" variant="secondary" onClick={() => void clearCategoryOverride()} disabled={categoryOverrideQuery.isFetching}>{t(strings.photoLibrary.clearCategoryOverride)}</Button>}
                </div>
              </div>
            )}
            {categoryQuery.isLoading ? <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p> : (
              <>
                {categorySuggestions.length === 0 && importedCategoryEvidence.length === 0 && <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.noCategorySuggestions)}</p>}
                {categorySuggestions.map((suggestion) => (
                  <div key={suggestion.id} className="flex flex-wrap items-center gap-1 rounded-control border border-app-border px-2 py-1 text-xs">
                    <span className="font-medium">{t(strings.photoLibrary.category[categoryLabelKey(suggestion.category)])}</span>
                    <span className="text-app-muted-foreground">{t(strings.photoLibrary.categoryReviewState[suggestion.review_state])}</span>
                    <span className="text-app-muted-foreground" title={`${suggestion.model_id} ${suggestion.model_version ?? ""}${suggestion.artifact_identity_status === "verified" ? ` · ${suggestion.artifact_id}@${suggestion.artifact_revision} · ${suggestion.artifact_digest_kind}:${suggestion.artifact_digest}` : " · artifact identity unavailable"}`}>{suggestion.model_id}</span>
                    {suggestion.evidence_labels.length > 0 && <span className="text-app-muted-foreground">· {suggestion.evidence_labels.join(", ")}</span>}
                    {suggestion.review_state === "suggested" && (
                      <>
                        <RclButton type="button" onClick={() => void reviewCategory(suggestion, "accepted")} aria-label={t(strings.photoLibrary.acceptCategory, { category: t(strings.photoLibrary.category[categoryLabelKey(suggestion.category)]) })}>
                          {t(strings.photoLibrary.acceptCategoryShort)}
                        </RclButton>
                        <RclButton type="button" onClick={() => void reviewCategory(suggestion, "rejected")} aria-label={t(strings.photoLibrary.rejectCategory, { category: t(strings.photoLibrary.category[categoryLabelKey(suggestion.category)]) })}>
                          {t(strings.photoLibrary.rejectCategoryShort)}
                        </RclButton>
                      </>
                    )}
                  </div>
                ))}
                {importedCategoryEvidence.length > 0 && <div className="flex flex-col gap-1 rounded-control border border-app-border p-2">
                  <p className="text-xs font-medium text-app-foreground">{t(strings.photoLibrary.importedCategoryEvidenceHeading)}</p>
                  <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.importedCategoryEvidenceHelp)}</p>
                  {importedCategoryEvidence.map((evidence) => (
                    <div key={`${evidence.source_package_fingerprint}:${evidence.source_record_sequence}`} className="flex flex-wrap items-center gap-1 border-t border-app-border pt-1 text-xs">
                      <span className="font-medium">{t(strings.photoLibrary.category[categoryLabelKey(evidence.category)])}</span>
                      <span className="text-app-muted-foreground">{t(strings.photoLibrary.categoryReviewState[evidence.source_review_state])}</span>
                      <span className="text-app-muted-foreground" title={`${evidence.source_model_id} ${evidence.source_model_version ?? ""} · claimed artifact identity: ${evidence.source_artifact_identity_claim || "unspecified"}; unverified source`}>{evidence.source_model_id}</span>
                      {evidence.evidence_labels.length > 0 && <span className="text-app-muted-foreground">· {evidence.evidence_labels.join(", ")}</span>}
                    </div>
                  ))}
                  {categoryQuery.data?.imported_evidence_truncated && <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.importedCategoryEvidenceTruncated)}</p>}
                </div>}
              </>
            )}
          </div>
        )}
        <div className="flex flex-col gap-2">
            <div className="flex gap-1">
              {faceDetectionEnabled && <Button size="sm" onClick={() => void runFaceDetection()} disabled={disabled || Boolean(faceProgress)}>
                {t(strings.photoLibrary.detectFaces)}
              </Button>}
              <Button size="sm" onClick={() => setShowFaces((value) => !value)} aria-expanded={showFaces}>
                {t(showFaces ? strings.photoLibrary.hideFaces : strings.photoLibrary.showFaces)}
              </Button>
            </div>
            {faceProgress && <p role="status" className="text-xs text-app-muted-foreground">{faceProgress}</p>}
            {showFaces && (
              <div className="flex flex-col gap-2" aria-label={t(strings.photoLibrary.faceRegions)}>
                {faceQuery.isLoading && <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p>}
                {faceDetectionEnabled && faces.length === 0 && importedFaceEvidence.length === 0 && <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.noFaces)}</p>}
                {faceDetectionEnabled && faces.map((face) => (
                  <label key={face.id} className="flex items-center gap-2 text-xs text-app-muted-foreground">
                    <span className="shrink-0">{face.subject_label || t(strings.photoLibrary.faceUnassigned, { index: face.index + 1 })}</span>
                    <SelectControl
                      value={face.subject_id ?? ""}
                      onChange={(event) => void assignFace(face, event.target.value)}
                      disabled={disabled || people.length === 0}
                      aria-label={t(strings.photoLibrary.nameFace, { index: face.index + 1 })}
                      className="h-8 min-w-0 flex-1 rounded-control border border-app-border bg-app-surface px-2 text-xs text-app-foreground"
                    >
                      <option value="">{t(strings.photoLibrary.faceUnassigned, { index: face.index + 1 })}</option>
                      {people.map((person) => <option key={person.id} value={person.id}>{person.label}</option>)}
                    </SelectControl>
                  </label>
                ))}
                {faceDetectionEnabled && faces.length > 0 && people.length === 0 && <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.createPersonForFace)}</p>}
                {importedFaceEvidence.length > 0 && <div className="rounded-control border border-app-border p-2">
                  <p className="mb-1 text-xs font-medium text-app-foreground">{t(strings.photoLibrary.importedRegionEvidenceHeading)}</p>
                  <p className="mb-2 text-xs text-app-muted-foreground">{t(strings.photoLibrary.importedRegionEvidenceHelp)}</p>
                  <div className="flex flex-col gap-1">
                    {importedFaceEvidence.map((evidence) => <span key={`${evidence.source_package_fingerprint}:${evidence.source_record_sequence}`} className="text-xs text-app-muted-foreground">
                      #{evidence.source_index + 1} · {evidence.source_subject_label || t(strings.photoLibrary.faceUnassigned, { index: evidence.source_index + 1 })} · {Math.round(evidence.x * 100)}%, {Math.round(evidence.y * 100)}% · {evidence.evidence_status}
                    </span>)}
                  </div>
                  {faceQuery.data?.imported_evidence_truncated && <p className="mt-1 text-xs text-app-muted-foreground">{t(strings.photoLibrary.importedRegionEvidenceTruncated)}</p>}
                </div>}
              </div>
            )}
        </div>
        <div className="flex flex-col gap-2">
            <div className="flex gap-1">
              {petDetectionEnabled && <Button size="sm" onClick={() => void runPetDetection()} disabled={disabled || Boolean(petProgress)}>
                {t(strings.photoLibrary.detectPetRegions)}
              </Button>}
              <Button size="sm" onClick={() => setShowPetDetections((value) => !value)} aria-expanded={showPetDetections}>
                {t(showPetDetections ? strings.photoLibrary.hidePetRegions : strings.photoLibrary.showPetRegions)}
              </Button>
            </div>
            {petProgress && <p role="status" className="text-xs text-app-muted-foreground">{petProgress}</p>}
            {showPetDetections && (
              <div className="flex flex-col gap-2" aria-label={t(strings.photoLibrary.petRegions)}>
                {petQuery.isLoading && <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p>}
                {petDetectionEnabled && petDetections.length === 0 && importedPetEvidence.length === 0 && <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.noPetRegions)}</p>}
                {petDetectionEnabled && petDetections.map((detection) => (
                  <label key={detection.id} className="flex items-center gap-2 text-xs text-app-muted-foreground">
                    <span className="shrink-0" title={`${detection.model_id} ${detection.model_version}`}>{detection.subject_label || `${detection.label} · ${detection.model_id}`}</span>
                    <SelectControl
                      value={detection.subject_id ?? ""}
                      onChange={(event) => void assignPet(detection, event.target.value)}
                      disabled={disabled || pets.length === 0}
                      aria-label={t(strings.photoLibrary.namePetRegion, { index: detection.index + 1 })}
                      className="h-8 min-w-0 flex-1 rounded-control border border-app-border bg-app-surface px-2 text-xs text-app-foreground"
                    >
                      <option value="">{t(strings.photoLibrary.petRegionUnassigned, { index: detection.index + 1 })}</option>
                      {pets.map((pet) => <option key={pet.id} value={pet.id}>{pet.label}</option>)}
                    </SelectControl>
                  </label>
                ))}
                {petDetectionEnabled && petDetections.length > 0 && pets.length === 0 && <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.createPetForRegion)}</p>}
                {importedPetEvidence.length > 0 && <div className="rounded-control border border-app-border p-2">
                  <p className="mb-1 text-xs font-medium text-app-foreground">{t(strings.photoLibrary.importedRegionEvidenceHeading)}</p>
                  <p className="mb-2 text-xs text-app-muted-foreground">{t(strings.photoLibrary.importedRegionEvidenceHelp)}</p>
                  <div className="flex flex-col gap-1">
                    {importedPetEvidence.map((evidence) => <span key={`${evidence.source_package_fingerprint}:${evidence.source_record_sequence}`} className="text-xs text-app-muted-foreground">
                      #{evidence.source_index + 1} · {evidence.source_subject_label || evidence.source_label || t(strings.photoLibrary.petRegionUnassigned, { index: evidence.source_index + 1 })} · {Math.round(evidence.x * 100)}%, {Math.round(evidence.y * 100)}% · {evidence.evidence_status}
                    </span>)}
                  </div>
                  {petQuery.data?.imported_evidence_truncated && <p className="mt-1 text-xs text-app-muted-foreground">{t(strings.photoLibrary.importedRegionEvidenceTruncated)}</p>}
                </div>}
              </div>
            )}
        </div>
        <Button size="sm" onClick={() => setShowTags((value) => !value)} aria-expanded={showTags}>
          {t(showTags ? strings.photoLibrary.hideTags : strings.photoLibrary.manageTags)}
        </Button>
        <Button size="sm" onClick={() => setShowSubjects((value) => !value)} aria-expanded={showSubjects}>
          {t(showSubjects ? strings.photoLibrary.hideSubjects : strings.photoLibrary.assignSubjects)}
        </Button>
        {showSubjects && (
          <div className="flex flex-col gap-2" aria-label={t(strings.photoLibrary.assignedSubjects)}>
            <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.subjectManualOnly)}</p>
            {subjectQuery.isLoading ? <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p> : (
              <div className="flex flex-wrap gap-1">
                {assignedSubjects.map((subject) => (
                  <span key={subject.id} className="inline-flex items-center gap-1 rounded-control bg-app-surface-muted px-2 py-1 text-xs text-app-foreground">
                    {subject.label}
                    <RclButton type="button" onClick={() => void removeSubject(subject)} disabled={disabled} aria-label={t(strings.photoLibrary.removeSubject, { subject: subject.label })}>×</RclButton>
                  </span>
                ))}
                {assignedSubjects.length === 0 && <span className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.noAssignedSubjects)}</span>}
              </div>
            )}
            <div className="flex gap-1">
              <SelectControl
                value={selectedSubjectId}
                onChange={(event) => setSelectedSubjectId(event.target.value)}
                disabled={disabled || subjects.length === 0}
                aria-label={t(strings.photoLibrary.chooseSubject)}
                className="h-9 min-w-0 flex-1 rounded-control border border-app-border bg-app-surface px-2 text-xs text-app-foreground"
              >
                <option value="">{t(strings.photoLibrary.chooseSubject)}</option>
                {subjects.map((subject) => <option key={subject.id} value={subject.id}>{subject.kind === "person" ? t(strings.photoLibrary.subjectPerson) : t(strings.photoLibrary.subjectPet)}: {subject.label}</option>)}
              </SelectControl>
              <Button size="sm" onClick={() => void assignSubject()} disabled={disabled || !selectedSubjectId}>
                {t(strings.photoLibrary.assignSubject)}
              </Button>
            </div>
            {subjects.length === 0 && <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.noSubjects)}</p>}
          </div>
        )}
        {showTags && (
          <>
            {tagQuery.isLoading ? <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p> : (
              <div className="flex flex-wrap gap-1" aria-label={t(strings.photoLibrary.tags)}>
                {activeTags.map((tag) => (
                  <span key={tag.id} className="inline-flex items-center gap-1 rounded-control bg-app-surface-muted px-2 py-1 text-xs text-app-foreground">
                    {tag.label}
                    {tag.assignment_source === "user" && (
                      <RclButton type="button" onClick={() => void removeTag(tag)} aria-label={t(strings.photoLibrary.removeTag, { tag: tag.label })}>
                        ×
                      </RclButton>
                    )}
                  </span>
                ))}
              </div>
            )}
            {removedTags.length > 0 && (
              <div className="mt-2 rounded-control border border-app-border p-2" aria-label={t(strings.photoLibrary.removedTags)}>
                <p className="mb-1 text-xs text-app-muted-foreground">{t(strings.photoLibrary.removedTags)}</p>
                <div className="flex flex-wrap gap-1">
                  {removedTags.map((tag) => (
                    <span key={tag.id} className="inline-flex items-center gap-1 rounded-control bg-app-surface-muted px-2 py-1 text-xs text-app-muted-foreground">
                      {tag.label}
                      <Button size="sm" variant="secondary" onClick={() => void restoreTag(tag)} aria-label={t(strings.photoLibrary.restoreTag, { tag: tag.label })}>
                        {t(strings.photoLibrary.restoreTagAction)}
                      </Button>
                    </span>
                  ))}
                </div>
              </div>
            )}
            {importedTagEvidence.length > 0 && (
              <div className="mt-2 rounded-control border border-app-border p-2">
                <p className="mb-1 text-xs font-medium text-app-foreground">{t(strings.photoLibrary.importedTagEvidenceHeading)}</p>
                <p className="mb-2 text-xs text-app-muted-foreground">{t(strings.photoLibrary.importedTagEvidenceHelp)}</p>
                <div className="flex flex-wrap gap-1">
                  {importedTagEvidence.map((evidence) => (
                    <span key={`${evidence.source_package_fingerprint}:${evidence.source_record_sequence}`} className="rounded-control bg-app-surface-muted px-2 py-1 text-xs text-app-muted-foreground">
                      {evidence.label} · {evidence.source_assignment_source} · {evidence.source_review_state}{evidence.source_removed_at ? ` · ${t(strings.photoLibrary.removedTags)}` : ""}{evidence.source_model_id ? ` · ${evidence.source_model_id}` : ""} · {evidence.evidence_status}
                    </span>
                  ))}
                </div>
                {tagQuery.data?.imported_evidence_truncated && <p className="mt-1 text-xs text-app-muted-foreground">{t(strings.photoLibrary.importedTagEvidenceTruncated)}</p>}
              </div>
            )}
            <RclForm onSubmit={() => void addTag()}>
              <div className="flex gap-1">
              <Input
                value={newTag}
                onChange={(event) => setNewTag(event.target.value)}
                maxLength={64}
                aria-label={t(strings.photoLibrary.addTag)}
                placeholder={t(strings.photoLibrary.addTag)}
                className="min-w-0"
               />
              <Button size="sm" type="submit" disabled={!newTag.trim()} aria-label={t(strings.photoLibrary.addTag)}>+</Button>
              </div>
            </RclForm>
            {error && <p role="alert" className="text-xs text-app-danger">{error}</p>}
          </>
        )}
      </div>
    </li>
  );
}

export function PhotoLibraryPanel() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const directoryInput = useRef<HTMLInputElement>(null);
  const cancelImportRef = useRef(false);
  const resumeImportRunIdRef = useRef("");
  const repairImportPathRef = useRef("");
  const [libraryName, setLibraryName] = useState("");
  const [libraryTimezone, setLibraryTimezone] = useState(() => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC");
  const [editLibraryName, setEditLibraryName] = useState("");
  const [editLibraryTimezone, setEditLibraryTimezone] = useState("UTC");
  const [editLibraryDefaultMetadataPolicy, setEditLibraryDefaultMetadataPolicy] = useState<"none" | "basic" | "descriptive">("none");
  const [activeLibraryId, setActiveLibraryId] = useState("");
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState("");
  const [error, setError] = useState("");
  const [selectedFolderId, setSelectedFolderId] = useState("");
  const [folderLabel, setFolderLabel] = useState("");
  const [folderSettings, setFolderSettings] = useState<PhotoFolderSettings>(newFolderSettings);
  const [includePatternsText, setIncludePatternsText] = useState("");
  const [excludePatternsText, setExcludePatternsText] = useState("");
  const [defaultTagsText, setDefaultTagsText] = useState("");
  const [selectedAssetIds, setSelectedAssetIds] = useState<Set<string>>(() => new Set());
  const [showTrash, setShowTrash] = useState(false);
  const [bulkTag, setBulkTag] = useState("");
  const [bulkCategoryDraft, setBulkCategoryDraft] = useState<PhotoCategory[]>([]);
  const [bulkReviewDraft, setBulkReviewDraft] = useState<Pick<PhotoAssetReview, "rating" | "favorite" | "review_state" | "note">>({ rating: 0, favorite: false, review_state: "unreviewed", note: "" });
  const [renameTagFrom, setRenameTagFrom] = useState("");
  const [renameTagTo, setRenameTagTo] = useState("");
  const [tagCatalogQueryText, setTagCatalogQueryText] = useState("");
  const [showTagCatalog, setShowTagCatalog] = useState(false);
  const [notice, setNotice] = useState("");
  const [confirmation, setConfirmation] = useState<{ message: string; action: () => void } | null>(null);
  const requestConfirmation = (message: string, action: () => void) => setConfirmation({ message, action });
  const [selectedFolderReconciliationId, setSelectedFolderReconciliationId] = useState("");
  const [bulkSubjectId, setBulkSubjectId] = useState("");
  const [subjectKind, setSubjectKind] = useState<PhotoSubject["kind"]>("person");
  const [subjectLabel, setSubjectLabel] = useState("");
  const [splitSourceSubjectId, setSplitSourceSubjectId] = useState("");
  const [splitSubjectLabel, setSplitSubjectLabel] = useState("");
  const [mergeTargetBySubject, setMergeTargetBySubject] = useState<Record<string, string>>({});
  const [filterSubjectId, setFilterSubjectId] = useState("");
  const [searchText, setSearchText] = useState("");
  const [searchTerm, setSearchTerm] = useState("");
  const [savedSearchLabel, setSavedSearchLabel] = useState("");
  const [albumLabel, setAlbumLabel] = useState("");
  const [albumTargetId, setAlbumTargetId] = useState("");
  const [activeAlbumId, setActiveAlbumId] = useState("");
  const [assetSort, setAssetSort] = useState<"newest" | "oldest" | "largest" | "smallest" | "path_asc" | "path_desc" | "capture_asc" | "capture_desc">("newest");
  const [groupByCaptureDate, setGroupByCaptureDate] = useState(false);
  const [favoriteFilter, setFavoriteFilter] = useState<"any" | "true" | "false">("any");
  const [reviewStateFilter, setReviewStateFilter] = useState<"" | "unreviewed" | "keep" | "reject">("");
  const [minimumRatingFilter, setMinimumRatingFilter] = useState("");
  const [minWidthFilter, setMinWidthFilter] = useState("");
  const [maxWidthFilter, setMaxWidthFilter] = useState("");
  const [minHeightFilter, setMinHeightFilter] = useState("");
  const [maxHeightFilter, setMaxHeightFilter] = useState("");
  const [formatFilter, setFormatFilter] = useState("");
  const [mediaTypeFilter, setMediaTypeFilter] = useState("");
  const [orientationStateFilter, setOrientationStateFilter] = useState<"" | "known" | "unknown">("");
  const [activeImportRunId, setActiveImportRunId] = useState("");
  const [expandedImportRunId, setExpandedImportRunId] = useState("");
  const [showRepairQueue, setShowRepairQueue] = useState(false);
  const [showAuditHistory, setShowAuditHistory] = useState(false);
  const [rememberedDirectoryAvailable, setRememberedDirectoryAvailable] = useState(false);
  const configurationFileInput = useRef<HTMLInputElement | null>(null);
  const [configurationFile, setConfigurationFile] = useState<File | null>(null);
  const [applyConfigurationDetectionPolicies, setApplyConfigurationDetectionPolicies] = useState(false);

  useEffect(() => {
    const timer = window.setTimeout(() => setSearchTerm(searchText.trim()), 250);
    return () => window.clearTimeout(timer);
  }, [searchText]);

  useEffect(() => {
    directoryInput.current?.setAttribute("webkitdirectory", "");
    directoryInput.current?.setAttribute("directory", "");
  }, []);

  const librariesQuery = useQuery({
    queryKey: librariesKey,
    queryFn: photoLibraryClient.listLibraries,
  });
  const libraries = librariesQuery.data?.libraries ?? [];
  const activeLibrary = libraries.find((library) => library.id === activeLibraryId);
  const activeLibraryTimezone = activeLibrary?.timezone || "UTC";

  useEffect(() => {
    setEditLibraryName(activeLibrary?.name ?? "");
    setEditLibraryTimezone(activeLibrary?.timezone ?? "UTC");
    setEditLibraryDefaultMetadataPolicy(activeLibrary?.default_metadata_policy ?? "none");
  }, [activeLibrary?.id, activeLibrary?.name, activeLibrary?.timezone, activeLibrary?.default_metadata_policy]);

  useEffect(() => {
    setConfigurationFile(null);
    setApplyConfigurationDetectionPolicies(false);
    if (configurationFileInput.current) configurationFileInput.current.value = "";
  }, [activeLibraryId]);

  useEffect(() => {
    if (!activeLibraryId && libraries.length > 0) setActiveLibraryId(libraries[0]?.id ?? "");
    if (activeLibraryId && !libraries.some((library) => library.id === activeLibraryId)) setActiveLibraryId(libraries[0]?.id ?? "");
  }, [activeLibraryId, libraries]);

  const albumsQuery = useQuery({
    queryKey: albumsKey(activeLibraryId),
    queryFn: () => photoLibraryClient.listAlbums(activeLibraryId),
    enabled: Boolean(activeLibraryId),
  });
  const albums = albumsQuery.data?.albums ?? [];
  useEffect(() => {
    if (activeAlbumId && !albums.some((album) => album.id === activeAlbumId)) setActiveAlbumId("");
    if (albumTargetId && !albums.some((album) => album.id === albumTargetId)) setAlbumTargetId("");
  }, [activeAlbumId, albumTargetId, albums]);

  const reviewFilters: PhotoAssetReviewFilters = {
    ...(favoriteFilter === "any" ? {} : { favorite: favoriteFilter === "true" }),
    ...(reviewStateFilter ? { review_state: reviewStateFilter } : {}),
    ...(minimumRatingFilter ? { min_rating: Number(minimumRatingFilter) } : {}),
  };
  const structuralFilters: PhotoAssetStructuralFilters = {
    ...(minWidthFilter ? { min_width: Number(minWidthFilter) } : {}),
    ...(maxWidthFilter ? { max_width: Number(maxWidthFilter) } : {}),
    ...(minHeightFilter ? { min_height: Number(minHeightFilter) } : {}),
    ...(maxHeightFilter ? { max_height: Number(maxHeightFilter) } : {}),
    ...(formatFilter.trim() ? { format: formatFilter.trim() } : {}),
    ...(mediaTypeFilter.trim() ? { media_type: mediaTypeFilter.trim() } : {}),
    ...(orientationStateFilter ? { orientation_state: orientationStateFilter } : {}),
  };
  const assetViewState: PhotoAssetViewState = showTrash ? "trash" : "active";

  const assetsQuery = useInfiniteQuery({
    queryKey: assetsKey(activeLibraryId, filterSubjectId, searchTerm, assetSort, activeAlbumId, reviewFilters, assetViewState, structuralFilters),
    queryFn: ({ pageParam }) => filterSubjectId
      ? photoLibraryClient.listSubjectAssets(activeLibraryId, filterSubjectId, pageParam, searchTerm, assetSort, reviewFilters, assetViewState, structuralFilters)
      : activeAlbumId
        ? photoLibraryClient.listAlbumAssets(activeLibraryId, activeAlbumId, pageParam, searchTerm, assetSort, reviewFilters, assetViewState, structuralFilters)
      : photoLibraryClient.listAssets(activeLibraryId, pageParam, searchTerm, assetSort, reviewFilters, assetViewState, structuralFilters),
    initialPageParam: "",
    getNextPageParam: (page) => page.next_cursor || undefined,
    enabled: Boolean(activeLibraryId),
  });
  const foldersQuery = useQuery({
    queryKey: foldersKey(activeLibraryId),
    queryFn: () => photoLibraryClient.listFolders(activeLibraryId),
    enabled: Boolean(activeLibraryId),
  });
  const removedFoldersQuery = useQuery({
    queryKey: removedFoldersKey(activeLibraryId),
    queryFn: () => photoLibraryClient.listFolders(activeLibraryId, "removed"),
    enabled: Boolean(activeLibraryId),
  });
  const savedSearchesQuery = useQuery({
    queryKey: savedSearchesKey(activeLibraryId),
    queryFn: () => photoLibraryClient.listSavedSearches(activeLibraryId),
    enabled: Boolean(activeLibraryId),
  });
  const subjectsQuery = useQuery({
    queryKey: subjectGroupsKey(activeLibraryId),
    queryFn: () => photoLibraryClient.listSubjects(activeLibraryId),
    enabled: Boolean(activeLibraryId),
  });
  const facePolicyQuery = useQuery({
    queryKey: facePolicyKey(activeLibraryId),
    queryFn: () => photoLibraryClient.getFacePolicy(activeLibraryId),
    enabled: Boolean(activeLibraryId),
  });
  const petPolicyQuery = useQuery({
    queryKey: petPolicyKey(activeLibraryId),
    queryFn: () => photoLibraryClient.getPetPolicy(activeLibraryId),
    enabled: Boolean(activeLibraryId),
  });
  const importRunsQuery = useQuery({
    queryKey: importRunsKey(activeLibraryId),
    queryFn: () => photoLibraryClient.listImportRuns(activeLibraryId),
    enabled: Boolean(activeLibraryId),
    refetchInterval: (query) => query.state.data?.runs.some((run) => run.status === "running" || run.status === "preparing") ? 15_000 : false,
  });
  const importRunItemsQuery = useInfiniteQuery({
    queryKey: importRunItemsKey(activeLibraryId, expandedImportRunId),
    queryFn: ({ pageParam }) => photoLibraryClient.listImportRunItems(activeLibraryId, expandedImportRunId, pageParam),
    initialPageParam: "",
    getNextPageParam: (page) => page.next_cursor || undefined,
    enabled: Boolean(activeLibraryId && expandedImportRunId),
  });
  const importRepairQueueQuery = useInfiniteQuery({
    queryKey: importRepairQueueKey(activeLibraryId),
    queryFn: ({ pageParam }) => photoLibraryClient.listImportRepairQueue(activeLibraryId, pageParam),
    initialPageParam: "",
    getNextPageParam: (page) => page.next_cursor || undefined,
    enabled: Boolean(activeLibraryId && showRepairQueue),
  });
  const auditEventsQuery = useInfiniteQuery({
    queryKey: auditEventsKey(activeLibraryId),
    queryFn: ({ pageParam }) => photoLibraryClient.listAuditEvents(activeLibraryId, pageParam),
    initialPageParam: "",
    getNextPageParam: (page) => page.next_cursor || undefined,
    enabled: Boolean(activeLibraryId && showAuditHistory),
  });
  const tagCatalogQuery = useInfiniteQuery({
    queryKey: tagCatalogKey(activeLibraryId, tagCatalogQueryText.trim()),
    queryFn: ({ pageParam }) => photoLibraryClient.listCollectionTags(activeLibraryId, pageParam, tagCatalogQueryText.trim()),
    initialPageParam: "",
    getNextPageParam: (page) => page.next_cursor || undefined,
    enabled: Boolean(activeLibraryId && showTagCatalog),
  });
  const sourceFolders = foldersQuery.data?.folders ?? [];
  const subjects = subjectsQuery.data?.subjects ?? [];
  const faceDetectionEnabled = facePolicyQuery.data?.face_detection_enabled ?? false;
  const petDetectionEnabled = petPolicyQuery.data?.pet_detection_enabled ?? false;
  const petDetectionRevision = petPolicyQuery.data?.revision ?? 0;
  const petPendingJobCount = petPolicyQuery.data?.pending_job_count ?? 0;
  const importRuns = importRunsQuery.data?.runs ?? [];
  const repairQueueItems = importRepairQueueQuery.data?.pages.flatMap((page) => page.items) ?? [];
  const auditEvents = auditEventsQuery.data?.pages.flatMap((page) => page.events) ?? [];
  const tagCatalog = tagCatalogQuery.data?.pages.flatMap((page) => page.tags) ?? [];
  const selectedFolder = sourceFolders.find((folder) => folder.id === selectedFolderId);
  const folderReconciliationsQuery = useQuery({
    queryKey: folderReconciliationsKey(activeLibraryId, selectedFolderId),
    queryFn: () => photoLibraryClient.listFolderReconciliations(activeLibraryId, selectedFolderId),
    enabled: Boolean(activeLibraryId && selectedFolderId),
  });
  const latestFolderReconciliation = folderReconciliationsQuery.data?.reconciliations[0];
  const selectedFolderReconciliation = folderReconciliationsQuery.data?.reconciliations.find((run) => run.id === selectedFolderReconciliationId) ?? latestFolderReconciliation;
  useEffect(() => {
    if (!selectedFolderReconciliationId || !folderReconciliationsQuery.data?.reconciliations.some((run) => run.id === selectedFolderReconciliationId)) {
      setSelectedFolderReconciliationId(latestFolderReconciliation?.id ?? "");
    }
  }, [folderReconciliationsQuery.data, latestFolderReconciliation?.id, selectedFolderReconciliationId]);
  const folderReconciliationItemsQuery = useInfiniteQuery({
    queryKey: [...folderReconciliationsKey(activeLibraryId, selectedFolderId), selectedFolderReconciliation?.id ?? "", "items"],
    queryFn: ({ pageParam }) => selectedFolderReconciliation
      ? photoLibraryClient.listFolderReconciliationItems(activeLibraryId, selectedFolderId, selectedFolderReconciliation.id, pageParam)
      : Promise.resolve({ items: [], next_cursor: "" }),
    initialPageParam: "",
    getNextPageParam: (page) => page.next_cursor || undefined,
    enabled: Boolean(activeLibraryId && selectedFolderId && selectedFolderReconciliation?.id),
  });
  const folderReconciliationItems = folderReconciliationItemsQuery.data?.pages.flatMap((page) => page.items) ?? [];
  const assets = useMemo(() => assetsQuery.data?.pages.flatMap((page) => page.assets) ?? [], [assetsQuery.data]);

  const retryImportCategoryTask = async (runId: string, item: Pick<PhotoImportRunItem, "relative_path" | "asset_id" | "blob_ref">) => {
    if (!item.asset_id || !item.blob_ref) return;
    setError("");
    let leaseToken = "";
    let stopHeartbeat = () => {};
    let leaseLost = false;
    try {
      const lease = await photoLibraryClient.claimImportCategoryLease(activeLibraryId, runId);
      leaseToken = lease.lease_token;
      stopHeartbeat = watchImportLease(activeLibraryId, runId, leaseToken, () => {
        leaseLost = true;
        setError(t(strings.photoLibrary.importRunLeaseLost));
      });
      await photoLibraryClient.updateImportCategoryTasks(activeLibraryId, runId, leaseToken, [{ relative_path: item.relative_path, state: "running" }]);
      try {
        await suggestAssetCategories({ id: item.asset_id, library_id: activeLibraryId }, () => {});
        await photoLibraryClient.updateImportCategoryTasks(activeLibraryId, runId, leaseToken, [{ relative_path: item.relative_path, state: "completed" }]);
      } catch (cause) {
        const message = cause instanceof Error ? cause.message : t(strings.photoLibrary.categoryFailed);
        try {
          await photoLibraryClient.updateImportCategoryTasks(activeLibraryId, runId, leaseToken, [{ relative_path: item.relative_path, state: "failed", error: message }]);
        } catch { /* The task remains running or pending for the next retry. */ }
        throw cause;
      }
    } catch (cause) {
      if (!readFlag(() => leaseLost)) {
        setError(cause instanceof PhotoLibraryHTTPError && cause.status === 409
          ? t(strings.photoLibrary.importRunClaimConflict)
          : cause instanceof Error ? cause.message : t(strings.photoLibrary.categoryFailed));
      }
    } finally {
      stopHeartbeat();
      if (leaseToken && !readFlag(() => leaseLost)) {
        try {
          await photoLibraryClient.finishImportRun(activeLibraryId, runId, leaseToken, "completed");
        } catch (cause) {
          if (!readFlag(() => leaseLost)) setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.importFailed));
        }
      }
      await queryClient.invalidateQueries({ queryKey: importRunItemsKey(activeLibraryId, runId) });
      await queryClient.invalidateQueries({ queryKey: importRepairQueueKey(activeLibraryId) });
      await queryClient.invalidateQueries({ queryKey: categoriesKey(activeLibraryId, item.asset_id) });
    }
  };

  useEffect(() => {
    setSelectedFolderId("");
    setFolderLabel("");
    setFilterSubjectId("");
    setActiveAlbumId("");
    setAlbumTargetId("");
    setSearchText("");
    setSearchTerm("");
    setSelectedAssetIds(new Set());
    setBulkSubjectId("");
    setMergeTargetBySubject({});
    setFolderSettings(newFolderSettings());
    setIncludePatternsText("");
    setExcludePatternsText("");
    setDefaultTagsText("");
  }, [activeLibraryId]);

  useEffect(() => {
    if (selectedFolder) {
      const next = { ...defaultFolderSettings, ...selectedFolder.settings };
      setFolderLabel(selectedFolder.label);
      setFolderSettings(next);
      setIncludePatternsText((next.include_patterns ?? []).join("\n"));
      setExcludePatternsText((next.exclude_patterns ?? []).join("\n"));
      setDefaultTagsText((next.default_tags ?? []).join("\n"));
    }
  }, [selectedFolder, sourceFolders]);

  useEffect(() => {
    setSelectedAssetIds(new Set());
  }, [filterSubjectId]);

  useEffect(() => {
    let active = true;
    setRememberedDirectoryAvailable(false);
    if (activeLibraryId && selectedFolderId && directoryPickerAvailable()) {
      void hasRememberedPhotoDirectory(activeLibraryId, selectedFolderId)
        .then((available) => { if (active) setRememberedDirectoryAvailable(available); })
        .catch(() => { if (active) setRememberedDirectoryAvailable(false); });
    }
    return () => { active = false; };
  }, [activeLibraryId, selectedFolderId]);

  const createLibrary = async () => {
    const name = libraryName.trim();
    if (!name) return;
    setError("");
    setNotice("");
    cancelImportRef.current = false;
    setBusy(true);
    try {
      const library = await photoLibraryClient.createLibrary(name, libraryTimezone.trim());
      await queryClient.invalidateQueries({ queryKey: librariesKey });
      setActiveLibraryId(library.id);
      setLibraryName("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.importFailed));
    } finally {
      setBusy(false);
    }
  };

  const updateLibrary = async () => {
    if (!activeLibraryId || !editLibraryName.trim() || !editLibraryTimezone.trim()) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      await photoLibraryClient.updateLibrary(activeLibraryId, editLibraryName.trim(), editLibraryTimezone.trim(), editLibraryDefaultMetadataPolicy);
      await queryClient.invalidateQueries({ queryKey: librariesKey });
      setNotice(t(strings.photoLibrary.collectionUpdated));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.collectionUpdateFailed));
    } finally {
      setBusy(false);
    }
  };

  const exportLibraryConfiguration = async () => {
    if (!activeLibraryId) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const blob = await photoLibraryClient.exportConfiguration(activeLibraryId);
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = "image-tools-photo-configuration.json";
      document.body.appendChild(link);
      link.click();
      link.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
      setNotice(t(strings.photoLibrary.configurationExported));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.configurationImportFailed));
    } finally {
      setBusy(false);
    }
  };

  const importLibraryConfiguration = async () => {
    if (!activeLibraryId || !configurationFile) return;
    if (configurationFile.size === 0 || configurationFile.size > 8 * 1024 * 1024) {
      setError(t(strings.photoLibrary.configurationFileSizeInvalid));
      return;
    }
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const config: unknown = JSON.parse(await configurationFile.text());
      const result = await photoLibraryClient.importConfiguration(activeLibraryId, config, applyConfigurationDetectionPolicies);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: librariesKey }),
        queryClient.invalidateQueries({ queryKey: foldersKey(activeLibraryId) }),
        queryClient.invalidateQueries({ queryKey: removedFoldersKey(activeLibraryId) }),
        queryClient.invalidateQueries({ queryKey: savedSearchesKey(activeLibraryId) }),
        queryClient.invalidateQueries({ queryKey: albumsKey(activeLibraryId) }),
        queryClient.invalidateQueries({ queryKey: subjectGroupsKey(activeLibraryId) }),
        queryClient.invalidateQueries({ queryKey: ["photo-tag-catalog", activeLibraryId] }),
        ...(result.detection_policies_applied ? [
          queryClient.invalidateQueries({ queryKey: facePolicyKey(activeLibraryId) }),
          queryClient.invalidateQueries({ queryKey: petPolicyKey(activeLibraryId) }),
        ] : []),
      ]);
      setNotice(t(strings.photoLibrary.configurationImported, {
        folders: result.folders,
        tags: result.tags,
        albums: result.albums,
        subjects: result.subjects,
        views: result.saved_views,
      }));
      if (result.pet_job_cancellation_failures > 0) {
        setError(t(strings.photoLibrary.configurationPetCancellationFailures, { count: result.pet_job_cancellation_failures }));
      }
      setConfigurationFile(null);
      setApplyConfigurationDetectionPolicies(false);
      if (configurationFileInput.current) configurationFileInput.current.value = "";
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.configurationImportFailed));
    } finally {
      setBusy(false);
    }
  };

  const recordFolderUnavailable = async (reasonCode: "permission_denied" | "unavailable"): Promise<"recorded" | "failed" | "skipped"> => {
    if (!activeLibraryId || !selectedFolder) return "skipped";
    try {
      const run = await photoLibraryClient.recordFolderReconciliationUnavailable(activeLibraryId, selectedFolder.id, reasonCode);
      setSelectedFolderReconciliationId(run.id);
      await queryClient.invalidateQueries({ queryKey: folderReconciliationsKey(activeLibraryId, selectedFolder.id) });
      return "recorded";
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.folderScanUnavailableSaveFailed));
      return "failed";
    }
  };

  const chooseAndImportRememberedDirectory = async () => {
    if (!activeLibraryId) return;
    setError("");
    setNotice("");
    let handle: FileSystemDirectoryHandle | null = null;
    try {
      handle = await choosePhotoDirectory();
      if (!handle) {
        directoryInput.current?.click();
        return;
      }
    } catch (cause) {
      if (cause instanceof DOMException && cause.name === "AbortError") return;
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.rememberedFolderFailed));
      return;
    }
    let files: File[];
    try {
      files = await readPhotoDirectoryFiles(handle, folderSettings.recursive, folderSettings.max_depth);
    } catch (cause) {
      if (cause instanceof DOMException && cause.name === "AbortError") return;
      if (selectedFolder) {
        const recordState = await recordFolderUnavailable(folderAvailabilityFailureCode(cause));
        if (recordState !== "failed") setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.rememberedFolderFailed));
        return;
      }
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.rememberedFolderFailed));
      return;
    }
    await importFolder(files, handle);
  };

  const importFromRememberedDirectory = async () => {
    if (!activeLibraryId || !selectedFolder) return;
    setError("");
    setNotice("");
    let handle: FileSystemDirectoryHandle | null;
    try {
      handle = await loadRememberedPhotoDirectory(activeLibraryId, selectedFolder.id);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.rememberedFolderFailed));
      return;
    }
    if (!handle) {
      setRememberedDirectoryAvailable(false);
      const recordState = await recordFolderUnavailable("unavailable");
      if (recordState !== "failed") setError(t(strings.photoLibrary.rememberedFolderUnavailable));
      return;
    }
    try {
      const permissionState = await requestPhotoDirectoryPermission(handle);
      if (permissionState !== "granted") {
        const reasonCode = permissionState === "denied" ? "permission_denied" : "unavailable";
        const recordState = await recordFolderUnavailable(reasonCode);
        if (recordState !== "failed") setError(t(permissionState === "denied"
          ? strings.photoLibrary.rememberedFolderPermissionDenied
          : strings.photoLibrary.rememberedFolderFailed));
        return;
      }
    } catch (cause) {
      const recordState = await recordFolderUnavailable(folderAvailabilityFailureCode(cause));
      if (recordState !== "failed") setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.rememberedFolderFailed));
      return;
    }
    let files: File[];
    try {
      files = await readPhotoDirectoryFiles(handle, folderSettings.recursive, folderSettings.max_depth);
    } catch (cause) {
      const recordState = await recordFolderUnavailable(folderAvailabilityFailureCode(cause));
      if (recordState !== "failed") setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.rememberedFolderFailed));
      return;
    }
    await importFolder(files, handle);
  };

  const forgetRememberedDirectory = async () => {
    if (!activeLibraryId || !selectedFolder) return;
    try {
      await forgetPhotoDirectory(activeLibraryId, selectedFolder.id);
      setRememberedDirectoryAvailable(false);
      setNotice(t(strings.photoLibrary.rememberedFolderForgotten));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.rememberedFolderFailed));
    }
  };

  const createSubject = async () => {
    const label = subjectLabel.trim();
    if (!activeLibraryId || !label) return;
    setError("");
    setBusy(true);
    try {
      await photoLibraryClient.createSubject(activeLibraryId, subjectKind, label);
      setSubjectLabel("");
      await queryClient.invalidateQueries({ queryKey: subjectGroupsKey(activeLibraryId) });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.subjectFailed));
    } finally {
      setBusy(false);
    }
  };

  const updateFacePolicy = async (enabled: boolean) => {
    if (!activeLibraryId) return;
    if (!enabled) {
      requestConfirmation(t(strings.photoLibrary.confirmDisableFaceDetection), () => void updateFacePolicyConfirmed(false));
      return;
    }
    await updateFacePolicyConfirmed(enabled);
  };

  const updateFacePolicyConfirmed = async (enabled: boolean) => {
    if (!activeLibraryId) return;
    setError("");
    setBusy(true);
    try {
      const policy = await photoLibraryClient.setFaceDetectionEnabled(activeLibraryId, enabled);
      queryClient.setQueryData(facePolicyKey(activeLibraryId), policy);
      if (!enabled) queryClient.removeQueries({ queryKey: ["photo-face-detections", activeLibraryId] });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.facePolicyFailed));
    } finally {
      setBusy(false);
    }
  };

  const updatePetPolicy = async (enabled: boolean) => {
    if (!activeLibraryId) return;
    if (!enabled) {
      requestConfirmation(t(strings.photoLibrary.confirmDisablePetDetection), () => void savePetPolicy(false));
      return;
    }
    await savePetPolicy(enabled);
  };

  const savePetPolicy = async (enabled: boolean) => {
    if (!activeLibraryId) return;
    setError("");
    setBusy(true);
    try {
      const policy = await photoLibraryClient.setPetDetectionEnabled(activeLibraryId, enabled);
      queryClient.setQueryData(petPolicyKey(activeLibraryId), policy);
      if (!enabled) queryClient.removeQueries({ queryKey: ["photo-pet-detections", activeLibraryId] });
      if (policy.cancellation_failure_count) {
        setError(t(strings.photoLibrary.petCancellationPending, { count: policy.pending_job_count }));
      }
    } catch (cause) {
      await queryClient.invalidateQueries({ queryKey: petPolicyKey(activeLibraryId) });
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.petPolicyFailed));
    } finally {
      setBusy(false);
    }
  };

  const deleteSubject = async (subject: PhotoSubject) => {
    if (!activeLibraryId) return;
    requestConfirmation(t(strings.photoLibrary.confirmDeleteSubject, { subject: subject.label }), () => void deleteSubjectConfirmed(subject));
  };

  const deleteSubjectConfirmed = async (subject: PhotoSubject) => {
    if (!activeLibraryId) return;
    setError("");
    setBusy(true);
    try {
      await photoLibraryClient.deleteSubject(activeLibraryId, subject.id);
      if (filterSubjectId === subject.id) setFilterSubjectId("");
      await queryClient.invalidateQueries({ queryKey: subjectGroupsKey(activeLibraryId) });
      await queryClient.invalidateQueries({ queryKey: ["photo-asset-subjects", activeLibraryId] });
      await queryClient.invalidateQueries({ queryKey: ["photo-face-detections", activeLibraryId] });
      await queryClient.invalidateQueries({ queryKey: ["photo-pet-detections", activeLibraryId] });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.subjectFailed));
    } finally {
      setBusy(false);
    }
  };

  const mergeSubject = async (source: PhotoSubject) => {
    const targetId = mergeTargetBySubject[source.id] ?? "";
    const target = subjects.find((subject) => subject.id === targetId && subject.kind === source.kind);
    if (!activeLibraryId || !target) return;
    requestConfirmation(t(strings.photoLibrary.confirmMergeSubject, { source: source.label, target: target.label }), () => void mergeSubjectConfirmed(source, target));
  };

  const mergeSubjectConfirmed = async (source: PhotoSubject, target: PhotoSubject) => {
    if (!activeLibraryId) return;
    setError("");
    setBusy(true);
    try {
      await photoLibraryClient.mergeSubjects(activeLibraryId, source.id, target.id);
      if (filterSubjectId === source.id) setFilterSubjectId(target.id);
      setMergeTargetBySubject((current) => {
        return Object.fromEntries(Object.entries(current).filter(([subjectId]) => subjectId !== source.id));
      });
      await queryClient.invalidateQueries({ queryKey: subjectGroupsKey(activeLibraryId) });
      await queryClient.invalidateQueries({ queryKey: assetsPrefix(activeLibraryId) });
      await queryClient.invalidateQueries({ queryKey: ["photo-asset-subjects", activeLibraryId] });
      await queryClient.invalidateQueries({ queryKey: ["photo-face-detections", activeLibraryId] });
      await queryClient.invalidateQueries({ queryKey: ["photo-pet-detections", activeLibraryId] });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.subjectFailed));
    } finally {
      setBusy(false);
    }
  };

  const splitSelectedSubject = async () => {
    const source = subjects.find((subject) => subject.id === splitSourceSubjectId);
    const assetIds = Array.from(selectedAssetIds);
    const label = splitSubjectLabel.trim();
    if (!activeLibraryId || !source || !label || assetIds.length === 0) return;
    requestConfirmation(t(strings.photoLibrary.confirmSplitSubject, { source: source.label, target: label, count: assetIds.length }), () => void splitSelectedSubjectConfirmed(source, label, assetIds));
  };

  const splitSelectedSubjectConfirmed = async (source: PhotoSubject, label: string, assetIds: string[]) => {
    if (!activeLibraryId) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const result = await photoLibraryClient.splitSubject(activeLibraryId, source.id, label, assetIds);
      setNotice(t(strings.photoLibrary.splitSubjectSuccess, {
        subject: result.subject.label,
        photos: result.moved_photo_count,
        regions: result.moved_region_count,
      }));
      setSplitSubjectLabel("");
      setSelectedAssetIds(new Set());
      await queryClient.invalidateQueries({ queryKey: subjectGroupsKey(activeLibraryId) });
      await queryClient.invalidateQueries({ queryKey: assetsPrefix(activeLibraryId) });
      await queryClient.invalidateQueries({ queryKey: ["photo-asset-subjects", activeLibraryId] });
      await queryClient.invalidateQueries({ queryKey: ["photo-face-detections", activeLibraryId] });
      await queryClient.invalidateQueries({ queryKey: ["photo-pet-detections", activeLibraryId] });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.subjectFailed));
    } finally {
      setBusy(false);
    }
  };

  const saveFolderSettings = async () => {
    const label = folderLabel.trim();
    if (!activeLibraryId || !label) return;
    setError("");
    setBusy(true);
    try {
      const settings = {
        ...folderSettings,
        include_patterns: parsePatterns(includePatternsText),
        exclude_patterns: parsePatterns(excludePatternsText),
        default_tags: parsePatterns(defaultTagsText),
      };
      const folder = selectedFolder
        ? await photoLibraryClient.updateSourceFolder(activeLibraryId, selectedFolder.id, label, settings)
        : await photoLibraryClient.saveSourceFolder(activeLibraryId, label, settings);
      setSelectedFolderId(folder.id);
      setFolderLabel(folder.label);
      await queryClient.invalidateQueries({ queryKey: foldersKey(activeLibraryId) });
    } catch (cause) {
      setError(cause instanceof PhotoLibraryHTTPError && cause.status === 409
        ? t(strings.photoLibrary.sourceFolderNameConflict)
        : cause instanceof Error ? cause.message : t(strings.photoLibrary.folderSettingsFailed));
    } finally {
      setBusy(false);
    }
  };

  const removeFolderSettings = async () => {
    if (!activeLibraryId || !selectedFolder) return;
    requestConfirmation(t(strings.photoLibrary.confirmForgetFolder), () => void removeFolderSettingsConfirmed());
  };

  const removeFolderSettingsConfirmed = async () => {
    if (!activeLibraryId || !selectedFolder) return;
    setError("");
    setBusy(true);
    try {
      await photoLibraryClient.removeSourceFolder(activeLibraryId, selectedFolder.id);
      try { await forgetPhotoDirectory(activeLibraryId, selectedFolder.id); } catch { /* Archiving remains successful even when local browser storage is unavailable. */ }
      setRememberedDirectoryAvailable(false);
      setSelectedFolderId("");
      setFolderLabel("");
      setFolderSettings(newFolderSettings());
      setIncludePatternsText("");
      setExcludePatternsText("");
      setDefaultTagsText("");
      await queryClient.invalidateQueries({ queryKey: foldersKey(activeLibraryId) });
      await queryClient.invalidateQueries({ queryKey: removedFoldersKey(activeLibraryId) });
      await queryClient.invalidateQueries({ queryKey: assetsPrefix(activeLibraryId) });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.folderSettingsFailed));
    } finally {
      setBusy(false);
    }
  };

  const restoreFolderSettings = async (folderId: string) => {
    if (!activeLibraryId) return;
    setError("");
    setBusy(true);
    try {
      await photoLibraryClient.restoreSourceFolder(activeLibraryId, folderId);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: foldersKey(activeLibraryId) }),
        queryClient.invalidateQueries({ queryKey: removedFoldersKey(activeLibraryId) }),
      ]);
      setNotice(t(strings.photoLibrary.folderRestored));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.folderSettingsFailed));
    } finally {
      setBusy(false);
    }
  };

  const saveCurrentSearch = async () => {
    if (!activeLibraryId || !savedSearchLabel.trim()) return;
    setError("");
    setBusy(true);
    try {
      await photoLibraryClient.createSavedSearch(activeLibraryId, savedSearchLabel, searchText.trim(), assetSort, filterSubjectId, reviewFilters, structuralFilters);
      await queryClient.invalidateQueries({ queryKey: savedSearchesKey(activeLibraryId) });
      setSavedSearchLabel("");
      setNotice(t(strings.photoLibrary.savedSearchCreated));
    } catch (cause) {
      setError(cause instanceof PhotoLibraryHTTPError && cause.status === 409
        ? t(strings.photoLibrary.savedSearchNameConflict)
        : cause instanceof Error ? cause.message : t(strings.photoLibrary.savedSearchFailed));
    } finally {
      setBusy(false);
    }
  };

  const applySavedSearch = (saved: NonNullable<typeof savedSearchesQuery.data>["saved_searches"][number]) => {
    setShowTrash(false);
    setActiveAlbumId("");
    setFilterSubjectId(saved.subject_id ?? "");
    setSearchText(saved.query);
    setSearchTerm(saved.query);
    setAssetSort(saved.sort);
    setFavoriteFilter(saved.review_filters.favorite === undefined ? "any" : saved.review_filters.favorite ? "true" : "false");
    setReviewStateFilter(saved.review_filters.review_state ?? "");
    setMinimumRatingFilter(saved.review_filters.min_rating ? String(saved.review_filters.min_rating) : "");
    setMinWidthFilter(saved.structural_filters.min_width ? String(saved.structural_filters.min_width) : "");
    setMaxWidthFilter(saved.structural_filters.max_width ? String(saved.structural_filters.max_width) : "");
    setMinHeightFilter(saved.structural_filters.min_height ? String(saved.structural_filters.min_height) : "");
    setMaxHeightFilter(saved.structural_filters.max_height ? String(saved.structural_filters.max_height) : "");
    setFormatFilter(saved.structural_filters.format ?? "");
    setMediaTypeFilter(saved.structural_filters.media_type ?? "");
    setOrientationStateFilter(saved.structural_filters.orientation_state ?? "");
    setSelectedAssetIds(new Set());
  };

  const createAlbum = async () => {
    if (!activeLibraryId || !albumLabel.trim()) return;
    setError("");
    setBusy(true);
    try {
      const album = await photoLibraryClient.createAlbum(activeLibraryId, albumLabel.trim());
      await queryClient.invalidateQueries({ queryKey: albumsKey(activeLibraryId) });
      setAlbumTargetId(album.id);
      setAlbumLabel("");
      setNotice(t(strings.photoLibrary.albumCreated, { label: album.label }));
    } catch (cause) {
      setError(cause instanceof PhotoLibraryHTTPError && cause.status === 409
        ? t(strings.photoLibrary.albumNameConflict)
        : cause instanceof Error ? cause.message : t(strings.photoLibrary.albumFailed));
    } finally {
      setBusy(false);
    }
  };

  const applyAlbum = (albumId: string) => {
    setActiveAlbumId(albumId);
    setFilterSubjectId("");
    setSelectedAssetIds(new Set());
  };

  const deleteAlbum = async (album: NonNullable<typeof albumsQuery.data>["albums"][number]) => {
    if (!activeLibraryId) return;
    requestConfirmation(t(strings.photoLibrary.confirmDeleteAlbum, { label: album.label }), () => void deleteAlbumConfirmed(album));
  };

  const deleteAlbumConfirmed = async (album: NonNullable<typeof albumsQuery.data>["albums"][number]) => {
    if (!activeLibraryId) return;
    setError("");
    setBusy(true);
    try {
      await photoLibraryClient.deleteAlbum(activeLibraryId, album.id);
      if (activeAlbumId === album.id) setActiveAlbumId("");
      if (albumTargetId === album.id) setAlbumTargetId("");
      await queryClient.invalidateQueries({ queryKey: albumsKey(activeLibraryId) });
      setNotice(t(strings.photoLibrary.albumDeleted, { label: album.label }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.albumFailed));
    } finally {
      setBusy(false);
    }
  };

  const updateSelectedAlbum = async (remove: boolean) => {
    const albumId = remove ? activeAlbumId : albumTargetId;
    const assetIds = Array.from(selectedAssetIds);
    if (!activeLibraryId || !albumId || assetIds.length === 0) return;
    setError("");
    setBusy(true);
    try {
      const changed = remove
        ? (await photoLibraryClient.removeAlbumAssets(activeLibraryId, albumId, assetIds)).removed_count
        : (await photoLibraryClient.addAlbumAssets(activeLibraryId, albumId, assetIds)).added_count;
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: albumsKey(activeLibraryId) }),
        queryClient.invalidateQueries({ queryKey: assetsPrefix(activeLibraryId) }),
      ]);
      setSelectedAssetIds(new Set());
      setNotice(remove
        ? t(strings.photoLibrary.albumRemoved, { count: changed })
        : t(strings.photoLibrary.albumAdded, { count: changed }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.albumFailed));
    } finally {
      setBusy(false);
    }
  };

  const confirmSourcePathRelink = async (move: { from: string; to: string; sha256: string; size_bytes: number; source_modified_at: string }) => {
    const report = activeLibraryId && selectedFolderId ? { libraryId: activeLibraryId, folderId: selectedFolderId } : null;
    if (!report || !move.sha256 || !move.source_modified_at) return;
    requestConfirmation(t(strings.photoLibrary.confirmSourcePathRelink, { from: move.from, to: move.to }), () => void confirmSourcePathRelinkConfirmed(move, report));
  };

  const confirmSourcePathRelinkConfirmed = async (move: { from: string; to: string; sha256: string; size_bytes: number; source_modified_at: string }, report: { libraryId: string; folderId: string }) => {
    setError("");
    setBusy(true);
    try {
      await photoLibraryClient.relinkSourceFolderLocation(report.libraryId, report.folderId, {
        from_relative_path: move.from,
        to_relative_path: move.to,
        sha256: move.sha256,
        size_bytes: move.size_bytes,
        source_modified_at: move.source_modified_at,
      });
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: assetsPrefix(report.libraryId) }),
        queryClient.invalidateQueries({ queryKey: ["photo-asset-locations", report.libraryId] }),
        queryClient.invalidateQueries({ queryKey: [...folderReconciliationsKey(report.libraryId, report.folderId), selectedFolderReconciliation?.id ?? "", "items"] }),
      ]);
      setNotice(t(strings.photoLibrary.sourcePathRelinked));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.sourcePathRelinkFailed));
    } finally {
      setBusy(false);
    }
  };

  const deleteSavedSearch = async (savedSearchId: string) => {
    if (!activeLibraryId) return;
    setError("");
    setBusy(true);
    try {
      await photoLibraryClient.deleteSavedSearch(activeLibraryId, savedSearchId);
      await queryClient.invalidateQueries({ queryKey: savedSearchesKey(activeLibraryId) });
      setNotice(t(strings.photoLibrary.savedSearchDeleted));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.savedSearchFailed));
    } finally {
      setBusy(false);
    }
  };

  const importFolder = async (fileList: File[] | null, directoryHandle?: FileSystemDirectoryHandle) => {
    const requestedRunId = resumeImportRunIdRef.current;
    resumeImportRunIdRef.current = "";
    const repairRelativePath = repairImportPathRef.current;
    repairImportPathRef.current = "";
    if (!fileList || !activeLibraryId) return;
    let repairRun: PhotoImportRun | undefined;
    if (repairRelativePath && requestedRunId) {
      try {
        repairRun = await photoLibraryClient.getImportRun(activeLibraryId, requestedRunId);
      } catch (cause) {
        setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.importFailed));
        return;
      }
    }
    const allSelectedFiles = fileList;
    const emptyFileCount = allSelectedFiles.filter((file) => file.size === 0).length;
    const selectedFiles = allSelectedFiles.filter((file) => file.size > 0);
    const rootName = selectedFiles.length > 0 ? selectedRootName(selectedFiles) : selectedFolder?.label ?? "";
    const settings: PhotoFolderSettings = repairRun ? {
      ...defaultFolderSettings,
      ...repairRun.settings,
      include_patterns: repairRun.settings.include_patterns ?? [],
      exclude_patterns: repairRun.settings.exclude_patterns ?? [],
      accepted_formats: repairRun.settings.accepted_formats ?? [],
      default_tags: repairRun.settings.default_tags ?? [],
    } : selectedFolder ? folderSettings : {
      ...folderSettings,
      include_patterns: parsePatterns(includePatternsText),
      exclude_patterns: parsePatterns(excludePatternsText),
      default_tags: parsePatterns(defaultTagsText),
    };
    let scanWriteError = "";
    const files = selectedFiles.filter((file) => allowedByFolderSettings(pathWithinFolder(file), settings));
    if (selectedFolder && !repairRelativePath) {
      try {
        const scanItems: PhotoFolderReconciliationScanItem[] = [];
        for (let index = 0; index < allSelectedFiles.length; index += 1) {
          const file = allSelectedFiles[index];
          if (!file) continue;
          const relativePath = (settings.preserve_hierarchy ? pathWithinFolder(file) : await flattenedPath(file)).normalize("NFC");
          const admission = file.size === 0 ? "empty_file" : photoAdmissionOutcome(file, new Uint8Array(await file.slice(0, 12).arrayBuffer()), settings.accepted_formats ?? []);
          const excludedByRules = !allowedByFolderSettings(pathWithinFolder(file), settings);
          const disposition: PhotoFolderReconciliationScanItem["disposition"] = excludedByRules || admission === "excluded_by_settings"
            ? "excluded"
            : admission ? "unsupported" : "importable";
          const digest = disposition === "importable"
            ? await globalThis.crypto.subtle.digest("SHA-256", await file.arrayBuffer())
            : null;
          scanItems.push({
            relative_path: relativePath,
            disposition,
            size_bytes: file.size,
            source_modified_at: new Date(file.lastModified).toISOString(),
            sha256: digest ? Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("") : "",
            outcome_code: admission || undefined,
          });
          setProgress(t(strings.photoLibrary.importProgress, { done: index + 1, total: allSelectedFiles.length }));
        }
        if (new Set(scanItems.map((item) => item.relative_path)).size !== scanItems.length) throw new Error(t(strings.photoLibrary.importFailed));
        const reconciliation = await photoLibraryClient.startFolderReconciliation(activeLibraryId, selectedFolder.id, scanItems.length);
        if (!reconciliation.lease_token) throw new Error("Folder reconciliation did not return a lease token.");
        for (let offset = 0; offset < scanItems.length; offset += 500) {
          await photoLibraryClient.appendFolderReconciliationItems(activeLibraryId, selectedFolder.id, reconciliation.id, reconciliation.lease_token, scanItems.slice(offset, offset + 500));
        }
        const completed = await photoLibraryClient.completeFolderReconciliation(activeLibraryId, selectedFolder.id, reconciliation.id, reconciliation.lease_token);
        setSelectedFolderReconciliationId(completed.id);
        const historyKey = folderReconciliationsKey(activeLibraryId, selectedFolder.id);
        queryClient.setQueryData<{ reconciliations: typeof completed[]; next_cursor: string }>(historyKey, (current) => ({
          reconciliations: [completed, ...(current?.reconciliations ?? []).filter((run) => run.id !== completed.id)],
          next_cursor: current?.next_cursor ?? "",
        }));
        void queryClient.invalidateQueries({ queryKey: historyKey });
      } catch (cause) {
        scanWriteError = t(strings.photoLibrary.folderScanSaveUncertain, { error: cause instanceof Error ? cause.message : String(cause) });
        setError(scanWriteError);
        void queryClient.invalidateQueries({ queryKey: folderReconciliationsKey(activeLibraryId, selectedFolder.id) });
      }
    }
    if (selectedFiles.length === 0) {
      if (!selectedFolder || emptyFileCount > 0) setError(scanWriteError || t(strings.photoLibrary.noImages));
      if (emptyFileCount > 0) setNotice(t(strings.photoLibrary.emptyFilesIgnored, { count: emptyFileCount }));
      return;
    }
    if (files.length === 0) {
      setError(scanWriteError || t(strings.photoLibrary.noFilesMatchRules));
      return;
    }
    setError(scanWriteError);
    setNotice("");
    setBusy(true);
    setProgress(t(strings.photoLibrary.importProgress, { done: 0, total: files.length }));
    let imported = 0;
    let categoryFailures = 0;
    let runId = "";
    let leaseToken = "";
    let stopHeartbeat = () => {};
    let leaseLost = false;
    let admissionFailures = 0;
    let unsupportedCount = 0;
    let importFailures = 0;
    let runStatus: "completed" | "failed" | "cancelled" = "completed";
    let directoryRememberFailed = false;
    try {
      const sourceFolderLabel = selectedFolder
        ? folderLabel.trim() || selectedFolder.label
        : folderLabel.trim() || rootName;
      const folder = selectedFolder
        ? repairRelativePath ? selectedFolder : await photoLibraryClient.updateSourceFolder(activeLibraryId, selectedFolder.id, sourceFolderLabel, settings)
        : await photoLibraryClient.saveSourceFolder(activeLibraryId, sourceFolderLabel, settings);
      if (directoryHandle) {
        try {
          await rememberPhotoDirectory(activeLibraryId, folder.id, directoryHandle);
          setRememberedDirectoryAvailable(true);
        } catch {
          directoryRememberFailed = true;
        }
      }
      setSelectedFolderId(folder.id);
      setFolderLabel(folder.label);
      await queryClient.invalidateQueries({ queryKey: foldersKey(activeLibraryId) });
      const entries: Array<{
        file: File;
        relativePath: string;
        sourceModifiedAt: string;
        sha256: string;
        outcomeCode: ImportOutcomeCode | "";
      }> = [];
      for (let index = 0; index < files.length; index += 1) {
        const file = files[index];
        if (!file) continue;
        const header = new Uint8Array(await file.slice(0, 12).arrayBuffer());
        const outcomeCode = photoAdmissionOutcome(file, header, settings.accepted_formats ?? []);
        const digest = !outcomeCode
          ? await globalThis.crypto.subtle.digest("SHA-256", await file.arrayBuffer())
          : null;
        const sha256 = digest
          ? Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("")
          : "";
        entries.push({
          file,
          relativePath: (settings.preserve_hierarchy ? pathWithinFolder(file) : await flattenedPath(file)).normalize("NFC"),
          sourceModifiedAt: new Date(file.lastModified).toISOString(),
          sha256,
          outcomeCode,
        });
        setProgress(t(strings.photoLibrary.importProgress, { done: index + 1, total: files.length }));
      }
      const candidates = entries.map(({ file, relativePath, sourceModifiedAt, sha256 }) => ({
        relative_path: relativePath,
        size_bytes: file.size,
        source_modified_at: sourceModifiedAt,
        sha256,
      }));
      if (new Set(candidates.map((candidate) => candidate.relative_path)).size !== candidates.length) {
        throw new Error(t(strings.photoLibrary.importFailed));
      }
      const settingsKey = (value: PhotoFolderSettings) => JSON.stringify({
        ...defaultFolderSettings,
        ...value,
        include_patterns: value.include_patterns ?? [],
        exclude_patterns: value.exclude_patterns ?? [],
        accepted_formats: [...(value.accepted_formats ?? [])].sort(),
      });
      let availableRuns = importRuns;
      if (repairRun) {
        availableRuns = [repairRun, ...importRuns.filter((candidate) => candidate.id !== repairRun.id)];
      } else if (requestedRunId && !importRuns.some((candidate) => candidate.id === requestedRunId)) {
        availableRuns = [await photoLibraryClient.getImportRun(activeLibraryId, requestedRunId), ...importRuns];
      }
      const resumable = availableRuns.find((candidate) => candidate.source_folder_id === folder.id
        && (!requestedRunId || candidate.id === requestedRunId)
        && candidate.status !== "completed" && candidate.status !== "running"
        && candidate.total_count === entries.length
        && (repairRelativePath || settingsKey(candidate.settings) === settingsKey(folder.settings)));
      let run = resumable;
      let resumeExisting = false;
      if (resumable) {
        try {
          for (let offset = 0; offset < candidates.length; offset += 500) {
            await photoLibraryClient.verifyImportRunManifest(activeLibraryId, resumable.id, candidates.length, candidates.slice(offset, offset + 500));
          }
          const lease = await photoLibraryClient.resumeImportRun(activeLibraryId, resumable.id, repairRelativePath || undefined);
          leaseToken = lease.lease_token;
          stopHeartbeat = watchImportLease(activeLibraryId, resumable.id, leaseToken, () => {
            leaseLost = true;
            cancelImportRef.current = true;
            setError(t(strings.photoLibrary.importRunLeaseLost));
          });
          resumeExisting = true;
        } catch (cause) {
          if (cause instanceof PhotoLibraryHTTPError && cause.status === 409) {
            await queryClient.invalidateQueries({ queryKey: importRunsKey(activeLibraryId) });
            throw new Error(t(strings.photoLibrary.importRunClaimConflict));
          }
          if (!(cause instanceof PhotoLibraryHTTPError) || (cause.status !== 400 && cause.status !== 404)) throw cause;
          if (repairRelativePath) throw new Error(t(strings.photoLibrary.repairSourceChanged));
          run = undefined;
        }
      }
      if (repairRelativePath && !resumeExisting) {
        throw new Error(t(strings.photoLibrary.repairSourceChanged));
      }
      if (!run) {
        run = await photoLibraryClient.createImportRun(activeLibraryId, folder.id);
        if (!run.lease_token) throw new Error(t(strings.photoLibrary.importFailed));
        leaseToken = run.lease_token;
        stopHeartbeat = watchImportLease(activeLibraryId, run.id, leaseToken, () => {
          leaseLost = true;
          cancelImportRef.current = true;
          setError(t(strings.photoLibrary.importRunLeaseLost));
        });
      }
      runId = run.id;
      setActiveImportRunId(run.id);
      for (let offset = 0; offset < entries.length; offset += 500) {
        const batchCandidates = candidates.slice(offset, offset + 500);
        if (!resumeExisting) await photoLibraryClient.appendImportRunCandidates(activeLibraryId, run.id, leaseToken, batchCandidates);
      }
      const eligibleEntries = entries.filter((entry) => !entry.outcomeCode);
      const eligiblePaths = new Set(eligibleEntries.map((entry) => entry.relativePath));
      const eligibleCandidates = candidates.filter((candidate) => eligiblePaths.has(candidate.relative_path));
      const pendingPaths = new Set<string>();
      for (let offset = 0; offset < eligibleCandidates.length; offset += 500) {
        const batchCandidates = eligibleCandidates.slice(offset, offset + 500);
        const pending = await photoLibraryClient.findUnimportedPaths(activeLibraryId, folder.id, batchCandidates);
        pending.forEach((path) => pendingPaths.add(path));
      }
      if (cancelImportRef.current) {
        runStatus = "cancelled";
        setNotice(t(strings.photoLibrary.importCancelled));
        return;
      }
      if (!resumeExisting) {
        stopHeartbeat();
        const started = await photoLibraryClient.startImportRun(activeLibraryId, run.id, leaseToken);
        leaseToken = started.lease_token;
        stopHeartbeat = watchImportLease(activeLibraryId, run.id, leaseToken, () => {
          leaseLost = true;
          cancelImportRef.current = true;
          setError(t(strings.photoLibrary.importRunLeaseLost));
        });
      }
      const outcomeEntries = entries.filter((entry) => entry.outcomeCode && (!repairRelativePath || entry.relativePath === repairRelativePath));
      unsupportedCount = outcomeEntries.filter((entry) => entry.outcomeCode === "unsupported_media" || entry.outcomeCode === "unsupported_format").length;
      admissionFailures = outcomeEntries.filter((entry) => entry.outcomeCode === "too_large").length;
      importFailures = admissionFailures;
      if (outcomeEntries.length > 0) {
        for (let offset = 0; offset < outcomeEntries.length; offset += 500) {
          await photoLibraryClient.updateImportRunItems(activeLibraryId, run.id, leaseToken, outcomeEntries.slice(offset, offset + 500).map((entry): Parameters<typeof photoLibraryClient.updateImportRunItems>[3][number] => ({
            relative_path: entry.relativePath,
            state: entry.outcomeCode === "too_large" ? "failed" : "skipped",
            outcome_code: entry.outcomeCode || undefined,
          })));
        }
      }
      const allPendingEntries = eligibleEntries.filter((entry) => pendingPaths.has(entry.relativePath));
      if (repairRelativePath && !entries.some((entry) => entry.relativePath === repairRelativePath)) {
        throw new Error(t(strings.photoLibrary.repairPhotoNotSelected));
      }
      const pendingEntries = repairRelativePath
        ? allPendingEntries.filter((entry) => entry.relativePath === repairRelativePath)
        : allPendingEntries;
      const skipped = repairRelativePath ? 0 : entries.length - allPendingEntries.length;
      const skippedEntries = repairRelativePath
        ? eligibleEntries.filter((entry) => entry.relativePath === repairRelativePath && !pendingPaths.has(entry.relativePath))
        : eligibleEntries.filter((entry) => !pendingPaths.has(entry.relativePath));
      for (let offset = 0; offset < skippedEntries.length; offset += 500) {
        await photoLibraryClient.updateImportRunItems(activeLibraryId, run.id, leaseToken, skippedEntries.slice(offset, offset + 500).map(({ relativePath }): Parameters<typeof photoLibraryClient.updateImportRunItems>[3][number] => ({ relative_path: relativePath, state: "skipped" })));
      }
      if (skipped > 0) setNotice(t(strings.photoLibrary.resumeSkipped, { count: skipped }));
      if (pendingEntries.length === 0) {
        if (unsupportedCount > 0) setNotice(t(strings.photoLibrary.importRunUnsupportedCount, { count: unsupportedCount }));
        else if (admissionFailures === 0) setNotice(t(strings.photoLibrary.allPhotosImported));
      }
      for (let index = 0; index < pendingEntries.length; index += 1) {
        if (readFlag(() => cancelImportRef.current)) {
          runStatus = "cancelled";
          setNotice(t(strings.photoLibrary.importCancelled));
          break;
        }
        const entry = pendingEntries[index];
        if (!entry) continue;
        const { file, relativePath, sourceModifiedAt } = entry;
        let result;
        try {
          result = await photoLibraryClient.importFile(activeLibraryId, folder.id, relativePath, file, sourceModifiedAt, run.id, leaseToken);
        } catch (cause) {
          const message = cause instanceof Error ? cause.message : t(strings.photoLibrary.importFailed);
          const status = cause instanceof PhotoLibraryHTTPError ? cause.status : 0;
          if (status === 400 || status === 401 || status === 403 || status === 404 || status === 409) throw cause;
          const outcomeCode: ImportOutcomeCode = status === 413 ? "too_large"
            : status === 422 || status === 415 ? "invalid_image" : "upload_failed";
          const state = "failed";
          try {
            await photoLibraryClient.updateImportRunItems(activeLibraryId, run.id, leaseToken, [{
              relative_path: relativePath,
              state,
              outcome_code: outcomeCode,
              error: message,
            }]);
          } catch { /* The next reselected-folder run still reconciles from the committed asset path. */ }
          importFailures += 1;
          setProgress(t(strings.photoLibrary.importProgress, {
            done: repairRelativePath ? index + 1 : skipped + index + 1,
            total: repairRelativePath ? pendingEntries.length : files.length,
          }));
          if (repairRelativePath) {
            runStatus = "failed";
            break;
          }
          continue;
        }
        imported += 1;
        setProgress(t(strings.photoLibrary.importProgress, {
          done: repairRelativePath ? index + 1 : skipped + index + 1,
          total: repairRelativePath ? pendingEntries.length : files.length,
        }));
        if (settings.suggest_categories_on_import && !result.duplicate) {
          try {
            await photoLibraryClient.updateImportCategoryTasks(activeLibraryId, run.id, leaseToken, [{ relative_path: relativePath, state: "running" }]);
            await suggestAssetCategories(
              result.asset,
              (value) => setProgress(t(strings.photoLibrary.categoryImportProgress, {
                done: repairRelativePath ? index + 1 : skipped + index + 1,
                total: repairRelativePath ? pendingEntries.length : files.length,
                progress: value,
              })),
            );
            await photoLibraryClient.updateImportCategoryTasks(activeLibraryId, run.id, leaseToken, [{ relative_path: relativePath, state: "completed" }]);
          } catch (cause) {
            const message = cause instanceof Error ? cause.message : t(strings.photoLibrary.categoryFailed);
            try {
              await photoLibraryClient.updateImportCategoryTasks(activeLibraryId, run.id, leaseToken, [{ relative_path: relativePath, state: "failed", error: message }]);
            } catch { /* Import remains successful; the durable category task stays available for retry. */ }
            categoryFailures += 1;
          }
        }
      }
      if (importFailures > 0) runStatus = "failed";
      if (repairRelativePath && resumable) {
        runStatus = importFailures === 0 && resumable.pending_count === 0 && resumable.failed_count === 1 ? "completed" : "failed";
      }
    } catch (cause) {
      runStatus = "failed";
      if (!readFlag(() => leaseLost)) {
        setError(cause instanceof PhotoLibraryHTTPError && cause.status === 409
          ? t(runId ? strings.photoLibrary.importRunClaimConflict : strings.photoLibrary.sourceFolderNameConflict)
          : cause instanceof Error ? cause.message : t(strings.photoLibrary.importFailed));
      }
    } finally {
      if (runId) {
        if (readFlag(() => cancelImportRef.current) && runStatus === "completed") runStatus = "cancelled";
        stopHeartbeat();
        if (leaseToken && !readFlag(() => leaseLost)) {
          try {
            await photoLibraryClient.finishImportRun(activeLibraryId, runId, leaseToken, runStatus);
          } catch (cause) {
            setError(cause instanceof PhotoLibraryHTTPError && cause.status === 409
              ? t(strings.photoLibrary.importRunLeaseLost)
              : cause instanceof Error ? cause.message : t(strings.photoLibrary.importFailed));
          }
        }
        setActiveImportRunId("");
        await queryClient.invalidateQueries({ queryKey: importRunsKey(activeLibraryId) });
        await queryClient.invalidateQueries({ queryKey: importRunItemsKey(activeLibraryId, runId) });
        await queryClient.invalidateQueries({ queryKey: importRepairQueueKey(activeLibraryId) });
      }
      if (importFailures > 0) setNotice(t(strings.photoLibrary.importRunFailedFilesCount, { count: importFailures }));
      else if (categoryFailures > 0) setNotice(t(strings.photoLibrary.categoryImportFailures, { count: categoryFailures }));
      else if (unsupportedCount > 0) setNotice(t(strings.photoLibrary.importRunUnsupportedCount, { count: unsupportedCount }));
      else if (emptyFileCount > 0) setNotice(t(strings.photoLibrary.emptyFilesIgnored, { count: emptyFileCount }));
      else if (directoryRememberFailed) setNotice(t(strings.photoLibrary.rememberedFolderSaveFailed));
      if (imported > 0) await queryClient.invalidateQueries({ queryKey: assetsPrefix(activeLibraryId) });
      setBusy(false);
      cancelImportRef.current = false;
      setProgress("");
      if (directoryInput.current) directoryInput.current.value = "";
    }
  };

  const toggleAssetSelected = (assetId: string) => {
    setSelectedAssetIds((current) => {
      const next = new Set(current);
      if (next.has(assetId)) next.delete(assetId);
      else if (next.size < 200) next.add(assetId);
      return next;
    });
  };

  const tagSelectedPhotos = async () => {
    const label = bulkTag.trim();
    const selected = assets.filter((asset) => selectedAssetIds.has(asset.id));
    if (!activeLibraryId || !label || selected.length === 0) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const result = await photoLibraryClient.addTagToAssets(activeLibraryId, selected.map((asset) => asset.id), label);
      await Promise.all([
        ...selected.map((asset) => queryClient.invalidateQueries({ queryKey: tagsKey(activeLibraryId, asset.id) })),
        queryClient.invalidateQueries({ queryKey: tagCatalogKey(activeLibraryId) }),
      ]);
      setNotice(t(strings.photoLibrary.tagBatchSuccess, { count: result.assigned_count, tag: label }));
      setBulkTag("");
      setSelectedAssetIds(new Set());
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.tagFailed));
    } finally {
      setBusy(false);
    }
  };

  const untagSelectedPhotos = async () => {
    const label = bulkTag.trim();
    const selected = assets.filter((asset) => selectedAssetIds.has(asset.id));
    if (!activeLibraryId || !label || selected.length === 0) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const result = await photoLibraryClient.removeTagFromAssets(activeLibraryId, selected.map((asset) => asset.id), label);
      await Promise.all([
        ...selected.map((asset) => queryClient.invalidateQueries({ queryKey: tagsKey(activeLibraryId, asset.id) })),
        queryClient.invalidateQueries({ queryKey: tagCatalogKey(activeLibraryId) }),
      ]);
      setNotice(t(strings.photoLibrary.tagBatchRemoveSuccess, { count: result.removed_count, tag: label }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.tagFailed));
    } finally {
      setBusy(false);
    }
  };

  const restoreSelectedPhotoTag = async () => {
    const label = bulkTag.trim();
    const selected = assets.filter((asset) => selectedAssetIds.has(asset.id));
    if (!activeLibraryId || !label || selected.length === 0) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const result = await photoLibraryClient.restoreTagFromAssets(activeLibraryId, selected.map((asset) => asset.id), label);
      await Promise.all([
        ...selected.map((asset) => queryClient.invalidateQueries({ queryKey: tagsKey(activeLibraryId, asset.id) })),
        queryClient.invalidateQueries({ queryKey: tagCatalogKey(activeLibraryId) }),
      ]);
      setNotice(t(strings.photoLibrary.tagBatchRestoreSuccess, { count: result.restored_count, tag: label }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.tagFailed));
    } finally {
      setBusy(false);
    }
  };

  const updateSelectedSubjectAssignments = async (remove: boolean) => {
    const selectedIds = Array.from(selectedAssetIds);
    const subject = subjects.find((candidate) => candidate.id === bulkSubjectId);
    if (!activeLibraryId || !subject || selectedIds.length === 0) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const count = remove
        ? (await photoLibraryClient.removeAssetsFromSubject(activeLibraryId, subject.id, selectedIds)).removed_count
        : (await photoLibraryClient.assignAssetsToSubject(activeLibraryId, subject.id, selectedIds)).assigned_count;
      setNotice(t(remove ? strings.photoLibrary.subjectBatchRemoveSuccess : strings.photoLibrary.subjectBatchSuccess, { count, subject: subject.label }));
      setSelectedAssetIds(new Set());
      await queryClient.invalidateQueries({ queryKey: assetsPrefix(activeLibraryId) });
      await queryClient.invalidateQueries({ queryKey: ["photo-asset-subjects", activeLibraryId] });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.subjectFailed));
    } finally {
      setBusy(false);
    }
  };

  const updateSelectedPhotoReviews = async () => {
    const assetIds = Array.from(selectedAssetIds);
    if (!activeLibraryId || assetIds.length === 0) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const result = await photoLibraryClient.batchSaveAssetReview(activeLibraryId, assetIds, bulkReviewDraft);
      await Promise.all([
        ...assetIds.map((assetId) => queryClient.invalidateQueries({ queryKey: assetReviewKey(activeLibraryId, assetId) })),
        queryClient.invalidateQueries({ queryKey: assetsPrefix(activeLibraryId) }),
      ]);
      setNotice(t(strings.photoLibrary.batchReviewSuccess, { count: result.updated_count }));
      setSelectedAssetIds(new Set());
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.reviewSaveFailed));
    } finally {
      setBusy(false);
    }
  };

  const setSelectedCategoryOverrides = async () => {
    const assetIds = Array.from(selectedAssetIds);
    if (!activeLibraryId || assetIds.length === 0) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const result = await photoLibraryClient.batchSetCategoryOverrides(activeLibraryId, assetIds, bulkCategoryDraft);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: categoryOverridesPrefix(activeLibraryId) }),
        queryClient.invalidateQueries({ queryKey: assetsPrefix(activeLibraryId) }),
      ]);
      setNotice(t(strings.photoLibrary.batchCategoryOverrideSaved, { count: result.updated_count }));
      setSelectedAssetIds(new Set());
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.categoryOverrideFailed));
    } finally {
      setBusy(false);
    }
  };

  const clearSelectedCategoryOverrides = async () => {
    const assetIds = Array.from(selectedAssetIds);
    if (!activeLibraryId || assetIds.length === 0) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const result = await photoLibraryClient.batchClearCategoryOverrides(activeLibraryId, assetIds);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: categoryOverridesPrefix(activeLibraryId) }),
        queryClient.invalidateQueries({ queryKey: assetsPrefix(activeLibraryId) }),
      ]);
      setNotice(t(strings.photoLibrary.batchCategoryOverrideCleared, { count: result.cleared_count }));
      setSelectedAssetIds(new Set());
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.categoryOverrideFailed));
    } finally {
      setBusy(false);
    }
  };

  const togglePhotoTrash = async (assetId: string) => {
    if (!activeLibraryId) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      if (showTrash) await photoLibraryClient.restoreAsset(activeLibraryId, assetId);
      else await photoLibraryClient.trashAsset(activeLibraryId, assetId);
      setSelectedAssetIds((current) => {
        const next = new Set(current);
        next.delete(assetId);
        return next;
      });
      await queryClient.invalidateQueries({ queryKey: assetsPrefix(activeLibraryId) });
      setNotice(t(showTrash ? strings.photoLibrary.photoRestored : strings.photoLibrary.photoTrashed));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.photoTrashFailed));
    } finally {
      setBusy(false);
    }
  };

  const toggleSelectedPhotoTrash = async () => {
    const assetIds = Array.from(selectedAssetIds);
    if (!activeLibraryId || assetIds.length === 0) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const result = showTrash
        ? await photoLibraryClient.restoreAssets(activeLibraryId, assetIds)
        : await photoLibraryClient.trashAssets(activeLibraryId, assetIds);
      setSelectedAssetIds(new Set());
      await queryClient.invalidateQueries({ queryKey: assetsPrefix(activeLibraryId) });
      setNotice(t(showTrash ? strings.photoLibrary.batchPhotosRestored : strings.photoLibrary.batchPhotosTrashed, { count: result.updated_count }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.photoTrashFailed));
    } finally {
      setBusy(false);
    }
  };

  const exportSelectedPhotos = async () => {
    const assetIds = Array.from(selectedAssetIds);
    if (!activeLibraryId || assetIds.length === 0) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const archive = await photoLibraryClient.exportAssets(activeLibraryId, assetIds);
      const downloadURL = URL.createObjectURL(archive);
      const link = document.createElement("a");
      link.href = downloadURL;
      link.download = `photo-export-${new Date().toISOString().replace(/:/g, "-")}.zip`;
      link.click();
      window.setTimeout(() => URL.revokeObjectURL(downloadURL), 30_000);
      setNotice(t(strings.photoLibrary.exportPhotosSuccess, { count: assetIds.length }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.exportPhotosFailed));
    } finally {
      setBusy(false);
    }
  };

  const renameCollectionTag = async () => {
    const oldLabel = renameTagFrom.trim();
    const newLabel = renameTagTo.trim();
    if (!activeLibraryId || !oldLabel || !newLabel || oldLabel.normalize("NFC").toLowerCase() === newLabel.normalize("NFC").toLowerCase()) return;
    requestConfirmation(t(strings.photoLibrary.renameTagConfirm, { old_tag: oldLabel, new_tag: newLabel }), () => void renameCollectionTagConfirmed(oldLabel, newLabel));
  };

  const renameCollectionTagConfirmed = async (oldLabel: string, newLabel: string) => {
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const result = await photoLibraryClient.renameTag(activeLibraryId, oldLabel, newLabel);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["photo-tags", activeLibraryId] }),
        queryClient.invalidateQueries({ queryKey: tagCatalogKey(activeLibraryId) }),
      ]);
      setNotice(t(strings.photoLibrary.renameTagSuccess, { old_tag: oldLabel, new_tag: newLabel, count: result.moved_count }));
      setRenameTagFrom("");
      setRenameTagTo("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.tagFailed));
    } finally {
      setBusy(false);
    }
  };

  const updateCollectionTagAssignments = async (restore: boolean) => {
    const label = renameTagFrom.trim();
    if (!activeLibraryId || !label) return;
    const confirmation = restore
      ? t(strings.photoLibrary.restoreTagConfirm, { tag: label })
      : t(strings.photoLibrary.removeTagAcrossCollectionConfirm, { tag: label });
    requestConfirmation(confirmation, () => void updateCollectionTagAssignmentsConfirmed(restore, label));
  };

  const updateCollectionTagAssignmentsConfirmed = async (restore: boolean, label: string) => {
    setError("");
    setNotice("");
    setBusy(true);
    try {
      let count: number;
      if (restore) {
        const result = await photoLibraryClient.restoreTagAcrossCollection(activeLibraryId, label);
        count = result.restored_count;
      } else {
        const result = await photoLibraryClient.removeTagAcrossCollection(activeLibraryId, label);
        count = result.removed_count;
      }
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["photo-tags", activeLibraryId] }),
        queryClient.invalidateQueries({ queryKey: tagCatalogKey(activeLibraryId) }),
      ]);
      setNotice(t(restore ? strings.photoLibrary.collectionTagRestored : strings.photoLibrary.collectionTagRemoved, {
        tag: label,
        count,
      }));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.tagFailed));
    } finally {
      setBusy(false);
    }
  };

  const suggestCategoriesForSelected = async () => {
    const selected = assets.filter((asset) => selectedAssetIds.has(asset.id));
    if (selected.length === 0) return;
    setError("");
    setBusy(true);
    try {
      for (let index = 0; index < selected.length; index += 1) {
        const asset = selected[index];
        if (!asset) continue;
        setProgress(t(strings.photoLibrary.categoryBatchProgress, { done: index + 1, total: selected.length }));
        try {
          await suggestAssetCategories(
            asset,
            (value) => setProgress(t(strings.photoLibrary.categoryBatchRunning, { done: index + 1, total: selected.length, progress: value })),
          );
          setSelectedAssetIds((current) => {
            const next = new Set(current);
            next.delete(asset.id);
            return next;
          });
          await queryClient.invalidateQueries({ queryKey: categoriesKey(activeLibraryId, asset.id) });
        } catch (cause) {
          const message = cause instanceof Error ? cause.message : t(strings.photoLibrary.categoryFailed);
          setError(`${asset.relative_path}: ${message}`);
          break;
        }
      }
    } finally {
      setBusy(false);
      setProgress("");
    }
  };

  const detectFacesForSelected = async () => {
    const selected = assets.filter((asset) => selectedAssetIds.has(asset.id));
    if (!activeLibraryId || !faceDetectionEnabled || selected.length === 0) return;
    setError("");
    setNotice("");
    setBusy(true);
    let completed = 0;
    let failed = 0;
    let firstFailure = "";
    try {
      for (let index = 0; index < selected.length; index += 1) {
        const asset = selected[index];
        if (!asset) continue;
        setProgress(t(strings.photoLibrary.faceBatchProgress, { done: index + 1, total: selected.length }));
        try {
          await photoLibraryClient.detectFaces(activeLibraryId, asset.id);
          completed += 1;
          await queryClient.invalidateQueries({ queryKey: faceDetectionsKey(activeLibraryId, asset.id) });
        } catch (cause) {
          failed += 1;
          if (!firstFailure) firstFailure = `${asset.relative_path}: ${cause instanceof Error ? cause.message : t(strings.photoLibrary.faceDetectionFailed)}`;
        }
      }
      setNotice(t(strings.photoLibrary.faceBatchResult, { completed, failed }));
      if (firstFailure) setError(firstFailure);
    } finally {
      setBusy(false);
      setProgress("");
    }
  };

  const detectPetsForSelected = async () => {
    const selected = assets.filter((asset) => selectedAssetIds.has(asset.id));
    if (!activeLibraryId || !petDetectionEnabled || petDetectionRevision <= 0 || selected.length === 0) return;
    setError("");
    setNotice("");
    setBusy(true);
    let completed = 0;
    let failed = 0;
    let firstFailure = "";
    try {
      for (let index = 0; index < selected.length; index += 1) {
        const asset = selected[index];
        if (!asset) continue;
        setProgress(t(strings.photoLibrary.petBatchProgress, { done: index + 1, total: selected.length }));
        try {
          const submitted = await photoLibraryClient.startPetDetectionJob(activeLibraryId, asset.id, crypto.randomUUID());
          for await (const event of jobsClient.watchJob({ id: submitted.job_id })) {
            setProgress(t(strings.photoLibrary.petBatchRunning, { done: index + 1, total: selected.length, progress: event.progress }));
          }
          const terminal = await jobsClient.getJob({ id: submitted.job_id });
          const job = terminal.job;
          if (!job || job.state !== JobState.SUCCEEDED || !job.resultRef) throw new Error(job?.error || t(strings.photoLibrary.petDetectionFailed));
          await photoLibraryClient.savePetDetections(activeLibraryId, asset.id, submitted.revision, submitted.model_id, job.id);
          completed += 1;
          await queryClient.invalidateQueries({ queryKey: petDetectionsKey(activeLibraryId, asset.id) });
        } catch (cause) {
          failed += 1;
          if (!firstFailure) firstFailure = `${asset.relative_path}: ${cause instanceof Error ? cause.message : t(strings.photoLibrary.petDetectionFailed)}`;
        }
      }
      setNotice(t(strings.photoLibrary.petBatchResult, { completed, failed }));
      if (firstFailure) setError(firstFailure);
    } finally {
      setBusy(false);
      setProgress("");
    }
  };

  let body;
  if (librariesQuery.isLoading) {
    body = <p className="text-sm text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p>;
  } else if (librariesQuery.error) {
    body = <p role="alert" className="text-sm text-app-danger">{errorMessage(librariesQuery.error)}</p>;
  } else if (libraries.length === 0) {
    body = <p className="text-sm text-app-muted-foreground">{t(strings.photoLibrary.empty)}</p>;
  } else if (assetsQuery.isLoading) {
    body = <p className="text-sm text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p>;
  } else if (assetsQuery.error) {
    body = <p role="alert" className="text-sm text-app-danger">{errorMessage(assetsQuery.error)}</p>;
  } else if (assets.length === 0) {
    body = <p className="text-sm text-app-muted-foreground">{t(searchTerm && !filterSubjectId ? strings.photoLibrary.noSearchResults : filterSubjectId ? strings.photoLibrary.noSubjectPhotos : strings.photoLibrary.noPhotos)}</p>;
  } else {
    const groupedAssets = groupByCaptureDate
      ? assets.reduce((groups, asset) => {
        const group = captureDateGroup(asset, activeLibraryTimezone);
        const existing = groups.get(group.key);
        if (existing) existing.assets.push(asset);
        else groups.set(group.key, { ...group, assets: [asset] });
        return groups;
      }, new Map<string, { key: string; label: string; assets: PhotoAsset[] }>())
      : undefined;
    const groups = groupedAssets ? [...groupedAssets.values()] : [];
    const unknownGroup = groups.find((group) => group.key === "unknown");
    if (unknownGroup) {
      groups.splice(groups.indexOf(unknownGroup), 1);
      groups.push(unknownGroup);
    }
    const photoCards = groupedAssets
      ? groups.flatMap((group) => [
        <li key={`capture-date:${group.key}`} className="col-span-full border-b border-app-border pb-1 pt-3 first:pt-0">
          <h3 className="text-sm font-semibold text-app-foreground">{group.key === "unknown" ? t(strings.photoLibrary.unknownCaptureDate) : group.label}</h3>
        </li>,
        ...group.assets.map((asset) => (
          <PhotoAssetCard
            key={asset.id}
            asset={asset}
            subjects={subjects}
            selected={selectedAssetIds.has(asset.id)}
            disabled={busy}
            selectionDisabled={!selectedAssetIds.has(asset.id) && selectedAssetIds.size >= 200}
            faceDetectionEnabled={faceDetectionEnabled}
            petDetectionEnabled={petDetectionEnabled}
            petDetectionRevision={petDetectionRevision}
            viewState={assetViewState}
            onToggleSelected={() => toggleAssetSelected(asset.id)}
            onToggleTrash={() => void togglePhotoTrash(asset.id)}
          />
        )),
      ])
      : assets.map((asset: PhotoAsset) => (
        <PhotoAssetCard
          key={asset.id}
          asset={asset}
          subjects={subjects}
          selected={selectedAssetIds.has(asset.id)}
          disabled={busy}
          selectionDisabled={!selectedAssetIds.has(asset.id) && selectedAssetIds.size >= 200}
          faceDetectionEnabled={faceDetectionEnabled}
          petDetectionEnabled={petDetectionEnabled}
          petDetectionRevision={petDetectionRevision}
          viewState={assetViewState}
          onToggleSelected={() => toggleAssetSelected(asset.id)}
          onToggleTrash={() => void togglePhotoTrash(asset.id)}
        />
      ));
    body = (
      <ul className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
        {photoCards}
      </ul>
    );
  }

  return (
    <section className="flex flex-col gap-4" aria-labelledby="photo-library-title">
      <AlertDialog
        open={Boolean(confirmation)}
        title={confirmation?.message ?? ""}
        description="Choose whether to continue."
        destructive
        confirmLabel="Continue"
        onConfirm={() => {
          const action = confirmation?.action;
          setConfirmation(null);
          action?.();
        }}
        onCancel={() => setConfirmation(null)}
      />
      <div>
        <h2 id="photo-library-title" className="text-lg font-semibold text-app-foreground">{t(strings.photoLibrary.title)}</h2>
        <p className="mt-1 text-sm text-app-muted-foreground">{t(strings.photoLibrary.description)}</p>
      </div>
      <div className="flex flex-wrap items-end gap-3">
        <Button size="sm" variant="secondary" onClick={() => {
          setShowTrash((current) => !current);
          setSelectedAssetIds(new Set());
        }} disabled={busy || !activeLibraryId}>
          {t(showTrash ? strings.photoLibrary.backToPhotos : strings.photoLibrary.viewTrash)}
        </Button>
        {libraries.length > 0 && (
          <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
            {t(strings.photoLibrary.collection)}
            <SelectControl
              value={activeLibraryId}
              onChange={(event) => setActiveLibraryId(event.target.value)}
              disabled={busy}
              className="h-10 min-w-52 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground"
            >
              {libraries.map((library) => <option key={library.id} value={library.id}>{library.name}</option>)}
            </SelectControl>
          </label>
        )}
        <div className="flex items-end gap-2">
          <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
            {t(strings.photoLibrary.newCollection)}
            <Input value={libraryName} onChange={(event) => setLibraryName(event.target.value)} maxLength={120} />
          </label>
          <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
            {t(strings.photoLibrary.collectionTimezone)}
            <Input value={libraryTimezone} onChange={(event) => setLibraryTimezone(event.target.value)} maxLength={100} placeholder={t(strings.photoLibrary.collectionTimezone)} />
            <span>{t(strings.photoLibrary.collectionTimezoneHelp)}</span>
          </label>
          <Button size="sm" onClick={() => void createLibrary()} disabled={busy || !libraryName.trim() || !libraryTimezone.trim()}>
            {t(strings.photoLibrary.createCollection)}
          </Button>
        </div>
        {activeLibrary && (
            <RclForm aria-label={t(strings.photoLibrary.editCollection)} onSubmit={() => void updateLibrary()}>
            <div className="flex flex-wrap items-end gap-2 rounded-control border border-app-border p-2">
            <span className="w-full text-xs font-semibold text-app-foreground">{t(strings.photoLibrary.editCollection)}</span>
            <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.photoLibrary.collectionName)}
              <Input value={editLibraryName} onChange={(event) => setEditLibraryName(event.target.value)} maxLength={120} />
            </label>
            <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.photoLibrary.collectionTimezone)}
              <Input value={editLibraryTimezone} onChange={(event) => setEditLibraryTimezone(event.target.value)} maxLength={100} />
            </label>
            <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.photoLibrary.collectionDefaultMetadataPolicy)}
              <SelectControl
                value={editLibraryDefaultMetadataPolicy}
                onChange={(event) => {
                  if (isOneOf(["none", "basic", "descriptive"], event.target.value)) setEditLibraryDefaultMetadataPolicy(event.target.value);
                }}
                className="h-10 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground"
              >
                <option value="none">{t(strings.photoLibrary.metadataNone)}</option>
                <option value="basic">{t(strings.photoLibrary.metadataBasic)}</option>
                <option value="descriptive">{t(strings.photoLibrary.metadataDescriptive)}</option>
              </SelectControl>
            </label>
            <Button size="sm" type="submit" variant="secondary" disabled={busy || !editLibraryName.trim() || !editLibraryTimezone.trim()}>
              {t(strings.photoLibrary.saveCollection)}
            </Button>
            <p className="w-full text-xs text-app-muted-foreground">{t(strings.photoLibrary.collectionTimezoneChangeHelp)}</p>
            <p className="w-full text-xs text-app-muted-foreground">{t(strings.photoLibrary.collectionDefaultMetadataPolicyHelp)}</p>
            </div>
          </RclForm>
        )}
        {activeLibrary && (
          <section className="flex w-full flex-wrap items-center gap-3 rounded-control border border-app-border p-3" aria-labelledby="photo-library-configuration-heading">
            <h3 id="photo-library-configuration-heading" className="w-full text-sm font-semibold text-app-foreground">
              {t(strings.photoLibrary.configurationTitle)}
            </h3>
            <p className="w-full text-xs text-app-muted-foreground">{t(strings.photoLibrary.configurationHelp)}</p>
            <Button size="sm" variant="secondary" onClick={() => void exportLibraryConfiguration()} disabled={busy || !activeLibraryId}>
              {t(strings.photoLibrary.configurationExport)}
            </Button>
            <RclInput
              ref={configurationFileInput}
              type="file"
              accept=".json,application/json"
              aria-label={t(strings.photoLibrary.configurationFile)}
              onChange={(event) => setConfigurationFile(event.currentTarget.files?.[0] ?? null)}
              disabled={busy}
              className="max-w-full text-xs text-app-muted-foreground file:mr-2 file:rounded-control file:border file:border-app-border file:bg-app-surface file:px-3 file:py-2 file:text-app-foreground"
            />
            {configurationFile && <span className="text-xs text-app-muted-foreground">{configurationFile.name}</span>}
            <label className="flex max-w-3xl items-start gap-2 text-xs text-app-foreground">
              <RclCheckbox
                checked={applyConfigurationDetectionPolicies}
                onChange={(event) => setApplyConfigurationDetectionPolicies(event.target.checked)}
                disabled={busy}
                className="mt-0.5"
              />
              <span>{t(strings.photoLibrary.configurationApplyDetectionPolicies)}</span>
            </label>
            <p className="w-full text-xs text-app-warning">{t(strings.photoLibrary.configurationDetectionPolicyWarning)}</p>
            <Button size="sm" onClick={() => void importLibraryConfiguration()} disabled={busy || !configurationFile}>
              {t(strings.photoLibrary.configurationImport)}
            </Button>
          </section>
        )}
        {activeLibrary && (
          <Suspense fallback={<p role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p>}>
            <PhotoDataImportPanel key={activeLibrary.id} libraryId={activeLibrary.id} />
            <PhotoDataExportPanel libraryId={activeLibrary.id} />
          </Suspense>
        )}
        {libraries.length > 0 && (
          <>
            <RclInput
              ref={directoryInput}
              type="file"
              multiple
              aria-label={t(strings.photoLibrary.chooseFolder)}
              className="sr-only"
              onChange={(event) => void importFolder(event.currentTarget.files ? Array.from(event.currentTarget.files) : null)}
            />
            <Button size="sm" onClick={() => {
              resumeImportRunIdRef.current = "";
              repairImportPathRef.current = "";
              directoryInput.current?.click();
            }} disabled={busy || !activeLibraryId}>
              {t(strings.photoLibrary.chooseFolder)}
            </Button>
            {directoryPickerAvailable() && (
              <>
                <Button size="sm" variant="secondary" onClick={() => void chooseAndImportRememberedDirectory()} disabled={busy || !activeLibraryId}>
                  {t(strings.photoLibrary.chooseAndRememberFolder)}
                </Button>
                {rememberedDirectoryAvailable && selectedFolder && (
                  <>
                    <Button size="sm" variant="secondary" onClick={() => void importFromRememberedDirectory()} disabled={busy}>
                      {t(strings.photoLibrary.importRememberedFolder)}
                    </Button>
                    <Button size="sm" variant="ghost" onClick={() => void forgetRememberedDirectory()} disabled={busy}>
                      {t(strings.photoLibrary.forgetRememberedFolder)}
                    </Button>
                  </>
                )}
                <p className="basis-full text-xs text-app-muted-foreground">{t(strings.photoLibrary.rememberedFolderHelp)}</p>
              </>
            )}
          </>
        )}
      </div>
      {activeLibraryId && (
        <Suspense fallback={<p role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.metadataReindexLoading)}</p>}>
          <MetadataReindexPanel key={activeLibraryId} libraryId={activeLibraryId} libraryName={activeLibrary?.name ?? ""} />
        </Suspense>
      )}
      {activeLibraryId && (
        <Suspense fallback={<p role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.thumbnailIndexLoading)}</p>}>
          <ThumbnailIndexPanel key={activeLibraryId} libraryId={activeLibraryId} />
        </Suspense>
      )}
      {activeLibraryId && (
        <section className="rounded-panel border border-app-border p-3" aria-labelledby="photo-audit-title">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h3 id="photo-audit-title" className="text-sm font-semibold text-app-foreground">{t(strings.photoLibrary.auditHistory)}</h3>
              <p className="mt-1 text-xs text-app-muted-foreground">{t(strings.photoLibrary.auditHistoryHelp)}</p>
            </div>
            <Button size="sm" variant="secondary" onClick={() => setShowAuditHistory((shown) => !shown)} aria-expanded={showAuditHistory}>
              {t(showAuditHistory ? strings.photoLibrary.hideAuditHistory : strings.photoLibrary.showAuditHistory)}
            </Button>
          </div>
          {showAuditHistory && (
            <div className="mt-3">
              {auditEventsQuery.isLoading && <p role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p>}
              {auditEventsQuery.error && <p role="alert" className="text-xs text-app-danger">{errorMessage(auditEventsQuery.error)}</p>}
              {!auditEventsQuery.isLoading && !auditEventsQuery.error && auditEvents.length === 0 && (
                <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.noAuditEvents)}</p>
              )}
              {auditEvents.length > 0 && (
                <ol className="divide-y divide-app-border">
                  {auditEvents.map((event) => (
                    <li key={event.id} className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 py-2 text-xs">
                      <span className="font-medium text-app-foreground">
                        {event.event_type.replace(/_/g, " ").replace(/\b\w/g, (letter: string) => letter.toUpperCase())}
                        {event.quantity ? ` · ${event.quantity}` : ""}
                        {event.outcome ? ` · ${event.outcome}` : ""}
                      </span>
                      <time className="text-app-muted-foreground" dateTime={event.occurred_at}>
                        {new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(new Date(event.occurred_at))}
                      </time>
                    </li>
                  ))}
                </ol>
              )}
              {auditEventsQuery.hasNextPage && (
                <Button size="sm" variant="secondary" onClick={() => void auditEventsQuery.fetchNextPage()} disabled={auditEventsQuery.isFetchingNextPage}>
                  {t(auditEventsQuery.isFetchingNextPage ? strings.photoLibrary.loading : strings.photoLibrary.loadMoreAuditEvents)}
                </Button>
              )}
            </div>
          )}
        </section>
      )}
      {progress && <p role="status" className="text-sm text-app-muted-foreground">{progress}</p>}
      {busy && activeImportRunId && (
        <Button size="sm" variant="secondary" onClick={() => {
          cancelImportRef.current = true;
          setProgress(t(strings.photoLibrary.importCancellationRequested));
        }}>
          {t(strings.photoLibrary.cancelImport)}
        </Button>
      )}
      {error && <p role="alert" className="text-sm text-app-danger">{error}</p>}
      {notice && <p role="status" className="text-sm text-app-muted-foreground">{notice}</p>}
      {selectedFolder && (
        <details className="rounded-panel border border-app-border px-3 py-2 text-xs text-app-muted-foreground">
          <summary className="cursor-pointer font-medium text-app-foreground">{t(strings.photoLibrary.folderScanHistory)}</summary>
          {folderReconciliationsQuery.isLoading && <p role="status" className="mt-2">{t(strings.photoLibrary.folderScanHistoryLoading)}</p>}
          {folderReconciliationsQuery.error && <p role="alert" className="mt-2 text-app-danger">{t(strings.photoLibrary.folderScanHistoryFailed)}</p>}
          {!folderReconciliationsQuery.isLoading && !folderReconciliationsQuery.error && !latestFolderReconciliation && <p className="mt-2">{t(strings.photoLibrary.folderScanHistoryEmpty)}</p>}
          {folderReconciliationsQuery.data?.reconciliations && folderReconciliationsQuery.data.reconciliations.length > 0 && (
            <ul className="mt-2 flex max-h-40 flex-col gap-1 overflow-auto">
              {folderReconciliationsQuery.data.reconciliations.map((run) => (
                <li key={run.id}>
                  <Button size="sm" variant={selectedFolderReconciliation?.id === run.id ? "secondary" : "ghost"} onClick={() => setSelectedFolderReconciliationId(run.id)}>
                    {t(strings.photoLibrary.folderScanHistoryEntry, {
                      date: new Date(run.created_at).toLocaleString(), status: run.failure_code
                        ? t(run.failure_code === "permission_denied" ? strings.photoLibrary.folderScanPermissionDenied : strings.photoLibrary.folderScanUnavailable)
                        : run.status, items: run.expected_item_count,
                      added: run.added_count, changed: run.changed_count, missing: run.missing_count,
                    })}
                  </Button>
                </li>
              ))}
            </ul>
          )}
          {selectedFolderReconciliation && (
            <div className="mt-2">
              <p>{t(strings.photoLibrary.folderScanHistoryEntry, {
                date: new Date(selectedFolderReconciliation.created_at).toLocaleString(),
                status: selectedFolderReconciliation.failure_code
                  ? t(selectedFolderReconciliation.failure_code === "permission_denied" ? strings.photoLibrary.folderScanPermissionDenied : strings.photoLibrary.folderScanUnavailable)
                  : selectedFolderReconciliation.status,
                items: selectedFolderReconciliation.expected_item_count,
                added: selectedFolderReconciliation.added_count,
                changed: selectedFolderReconciliation.changed_count,
                missing: selectedFolderReconciliation.missing_count,
              })}</p>
              {selectedFolderReconciliation.failure_code && <p className="mt-1">{t(strings.photoLibrary.folderScanUnavailableNoMissing)}</p>}
              {!selectedFolderReconciliation.failure_code && <p className="mt-1">{t(strings.photoLibrary.folderScanCounts, {
                added: selectedFolderReconciliation.added_count,
                changed: selectedFolderReconciliation.changed_count,
                unchanged: selectedFolderReconciliation.unchanged_count,
                excluded: selectedFolderReconciliation.excluded_count,
                unsupported: selectedFolderReconciliation.unsupported_count,
                missing: selectedFolderReconciliation.missing_count,
                moves: selectedFolderReconciliation.move_candidate_count,
              })}</p>}
              {folderReconciliationItemsQuery.isLoading && <p role="status" className="mt-2">{t(strings.photoLibrary.folderScanItemsLoading)}</p>}
              {folderReconciliationItemsQuery.error && <p role="alert" className="mt-2 text-app-danger">{t(strings.photoLibrary.folderScanItemsFailed)}</p>}
              {folderReconciliationItems.length > 0 && (
                <ul className="mt-2 max-h-48 overflow-auto break-all">
                  {folderReconciliationItems.map((item) => {
                    const move = item.outcome_state === "move_candidate" && item.observed && item.disposition === "importable" && !item.relinked && item.related_path
                      ? { from: item.related_path, to: item.relative_path, sha256: item.sha256 ?? "", size_bytes: item.size_bytes, source_modified_at: item.source_modified_at ?? "" }
                      : null;
                    const alreadyRelinked = item.outcome_state === "move_candidate" && item.observed && item.relinked;
                    return <li key={item.relative_path} className="flex flex-wrap items-center gap-2">
                      <span>{item.outcome_state}: {item.relative_path}{item.related_path ? ` → ${item.related_path}` : ""}</span>
                      {alreadyRelinked && <span>{t(strings.photoLibrary.folderScanMoveAlreadyRelinked)}</span>}
                      {move && <Button size="sm" variant="ghost" onClick={() => void confirmSourcePathRelink(move)} disabled={busy}>{t(strings.photoLibrary.confirmSourcePathRelinkAction)}</Button>}
                    </li>;
                  })}
                </ul>
              )}
              {folderReconciliationItemsQuery.hasNextPage && (
                <Button size="sm" variant="secondary" className="mt-2" onClick={() => void folderReconciliationItemsQuery.fetchNextPage()} disabled={folderReconciliationItemsQuery.isFetchingNextPage}>
                  {t(folderReconciliationItemsQuery.isFetchingNextPage ? strings.photoLibrary.loading : strings.photoLibrary.folderScanLoadMore)}
                </Button>
              )}
            </div>
          )}
        </details>
      )}
      {activeLibraryId && (
        <div className="rounded-panel border border-app-border p-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-medium text-app-foreground">{t(strings.photoLibrary.importRepairQueue)}</h3>
            <Button size="sm" variant="ghost" onClick={() => setShowRepairQueue((current) => !current)} aria-expanded={showRepairQueue}>
              {t(showRepairQueue ? strings.photoLibrary.hideImportRepairQueue : strings.photoLibrary.showImportRepairQueue)}
            </Button>
          </div>
          {showRepairQueue && (
            <div className="mt-2">
              {importRepairQueueQuery.isLoading && <p role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loadingImportRepairQueue)}</p>}
              {importRepairQueueQuery.error && <p role="alert" className="text-xs text-app-danger">{t(strings.photoLibrary.importRepairQueueFailed)}</p>}
              {!importRepairQueueQuery.isLoading && repairQueueItems.length === 0 && !importRepairQueueQuery.error && (
                <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.importRepairQueueEmpty)}</p>
              )}
              <ul className="flex flex-col gap-2">
                {repairQueueItems.map((item: PhotoImportRepairItem) => (
                  <li key={`${item.kind}:${item.run_id}:${item.relative_path}`} className="flex flex-col gap-1 rounded border border-app-border p-2 text-xs">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="font-medium text-app-foreground">{item.kind === "category" ? t(strings.photoLibrary.categorySuggestions) : item.source_folder_label}</span>
                      <span className="text-app-muted-foreground">{item.kind === "category"
                        ? t(strings.photoLibrary.categoryTaskState[item.category_state ?? "failed"])
                        : t(strings.photoLibrary.importRunStatus[item.run_status])}</span>
                      <time className="text-app-muted-foreground" dateTime={item.updated_at}>{new Date(item.updated_at).toLocaleString()}</time>
                    </div>
                    <span className="break-all text-app-foreground">{item.relative_path}</span>
                    {item.outcome_code && <span className="text-app-muted-foreground">{t(strings.photoLibrary.importRunOutcome[item.outcome_code])}</span>}
                    {item.error && <span className="break-words text-app-danger">{item.error}</span>}
                    {item.can_retry ? (
                      item.kind === "category" ? (
                        <Button size="sm" variant="secondary" className="self-start" disabled={busy} onClick={() => void retryImportCategoryTask(item.run_id, item)}>
                          {t(strings.photoLibrary.retryCategoryTask)}
                        </Button>
                      ) : (
                        <Button size="sm" variant="secondary" className="self-start" disabled={busy} onClick={() => {
                          resumeImportRunIdRef.current = item.run_id;
                          repairImportPathRef.current = item.relative_path;
                          setSelectedFolderId(item.source_folder_id);
                          directoryInput.current?.click();
                        }}>
                          {t(strings.photoLibrary.retryImportPhoto)}
                        </Button>
                      )
                    ) : (
                      <span className="text-app-muted-foreground">
                        {t(item.kind === "category"
                          ? strings.photoLibrary.categoryRepairUnavailable
                          : item.source_folder_removed ? strings.photoLibrary.importRepairRestoreFolder : strings.photoLibrary.importRepairNotRetryable)}
                      </span>
                    )}
                  </li>
                ))}
              </ul>
              {importRepairQueueQuery.hasNextPage && (
                <Button className="mt-2" size="sm" variant="secondary" onClick={() => void importRepairQueueQuery.fetchNextPage()}>
                  {t(strings.photoLibrary.loadMoreImportRepairQueue)}
                </Button>
              )}
            </div>
          )}
        </div>
      )}
      {activeLibraryId && importRuns.length > 0 && (
        <div className="rounded-panel border border-app-border p-3">
          <h3 className="mb-2 text-sm font-medium text-app-foreground">{t(strings.photoLibrary.importRunHistory)}</h3>
          <ul className="flex flex-col gap-2">
            {importRuns.slice(0, 8).map((run) => (
              <li key={run.id} className="flex flex-col gap-2 text-xs">
                <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
                  <span className="font-medium text-app-foreground">{run.source_folder_label}</span>
                  <span className="text-app-muted-foreground">{t(strings.photoLibrary.importRunStatus[run.status])}</span>
                  <span className="text-app-muted-foreground">{t(strings.photoLibrary.importRunSummary, {
                    total_count: run.total_count,
                    imported_count: run.imported_count,
                    skipped_count: run.skipped_count,
                    failed_count: run.failed_count,
                    pending_count: run.pending_count,
                  })}</span>
                  {run.unsupported_count > 0 && <span className="text-app-warning">{t(strings.photoLibrary.importRunUnsupportedCount, { count: run.unsupported_count })}</span>}
                  {run.duplicate_count > 0 && <span className="text-app-muted-foreground">{t(strings.photoLibrary.importRunDuplicateCount, { count: run.duplicate_count })}</span>}
                  <time className="text-app-muted-foreground" dateTime={run.updated_at}>{new Date(run.updated_at).toLocaleString()}</time>
                  <Button size="sm" variant="ghost" onClick={() => setExpandedImportRunId((current) => current === run.id ? "" : run.id)}>
                    {expandedImportRunId === run.id ? t(strings.photoLibrary.hideImportDetails) : t(strings.photoLibrary.viewImportDetails)}
                  </Button>
                  {run.status !== "completed" && run.status !== "running" && !(run.pending_count === 0 && run.failed_count > 0 && run.retryable_count === 0) && sourceFolders.some((folder) => folder.id === run.source_folder_id) && (
                    <Button size="sm" variant="secondary" disabled={busy} onClick={() => {
                      resumeImportRunIdRef.current = run.id;
                      repairImportPathRef.current = "";
                      setSelectedFolderId(run.source_folder_id);
                      directoryInput.current?.click();
                    }}>
                      {t(strings.photoLibrary.resumeImportRun)}
                    </Button>
                  )}
                </div>
                {expandedImportRunId === run.id && (
                  <div className="border-t border-app-border pt-2">
                    {importRunItemsQuery.isLoading && <p className="text-app-muted-foreground">{t(strings.photoLibrary.loadingImportDetails)}</p>}
                    <ul className="flex flex-col gap-2">
                      {(importRunItemsQuery.data?.pages.flatMap((page) => page.items) ?? []).map((item) => (
                        <li key={item.relative_path} className="flex flex-col gap-1 rounded border border-app-border p-2">
                          <div className="flex flex-wrap justify-between gap-2">
                            <span className="break-all font-medium text-app-foreground">{item.relative_path}</span>
                            <span className="text-app-muted-foreground">{t(strings.photoLibrary.importRunItemState[item.state])}</span>
                              {item.state === "failed" && (!item.outcome_code || item.outcome_code === "upload_failed") && run.status !== "completed" && run.status !== "running" && sourceFolders.some((folder) => folder.id === run.source_folder_id) && (
                                <Button size="sm" variant="secondary" disabled={busy} onClick={() => {
                                  resumeImportRunIdRef.current = run.id;
                                  repairImportPathRef.current = item.relative_path;
                                  setSelectedFolderId(run.source_folder_id);
                                  directoryInput.current?.click();
                                }}>
                                  {t(strings.photoLibrary.retryImportPhoto)}
                                </Button>
                              )}
                          </div>
                          {item.outcome_code && <p className="text-app-muted-foreground">{t(strings.photoLibrary.importRunOutcome[item.outcome_code])}</p>}
                          {item.error && <p className="break-words text-app-danger">{item.error}</p>}
                          {item.category_state !== "not_requested" && (
                            <div className="flex flex-wrap items-center gap-2">
                              <span className="text-app-muted-foreground">{t(strings.photoLibrary.categoryTaskState[item.category_state])}</span>
                              {item.category_error && <span className="break-words text-app-danger">{item.category_error}</span>}
                              {run.status === "completed" && (item.category_state === "pending" || item.category_state === "running" || item.category_state === "failed") && item.asset_id && item.blob_ref && (
                                <Button size="sm" variant="secondary" onClick={() => void retryImportCategoryTask(run.id, item)}>
                                  {t(strings.photoLibrary.retryCategoryTask)}
                                </Button>
                              )}
                            </div>
                          )}
                        </li>
                      ))}
                    </ul>
                    {importRunItemsQuery.hasNextPage && (
                      <Button className="mt-2" size="sm" variant="secondary" onClick={() => void importRunItemsQuery.fetchNextPage()}>
                        {t(strings.photoLibrary.loadMoreImportItems)}
                      </Button>
                    )}
                    {importRunItemsQuery.isError && <p role="alert" className="text-app-danger">{t(strings.photoLibrary.importDetailsFailed)}</p>}
                  </div>
                )}
              </li>
            ))}
          </ul>
        </div>
      )}
      {activeLibraryId && (
        <div className="flex flex-col gap-3 rounded-panel border border-app-border p-3">
          <div className="flex flex-col gap-2 border-b border-app-border pb-3">
            <div>
              <h3 className="text-sm font-medium text-app-foreground">{t(strings.photoLibrary.subjectGroups)}</h3>
              <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.subjectManualOnly)}</p>
            </div>
            <label className="flex items-start gap-2 text-xs text-app-muted-foreground">
              <RclCheckbox
                checked={faceDetectionEnabled}
                onChange={(event) => void updateFacePolicy(event.target.checked)}
                disabled={busy || facePolicyQuery.isLoading}
                className="mt-0.5 h-4 w-4 accent-app-primary"
              />
              <span>
                <span className="block font-medium text-app-foreground">{t(strings.photoLibrary.enableFaceDetection)}</span>
                {t(strings.photoLibrary.faceDetectionPolicyHelp)}
              </span>
            </label>
            <label className="flex items-start gap-2 text-xs text-app-muted-foreground">
              <RclCheckbox
                checked={petDetectionEnabled}
                onChange={(event) => void updatePetPolicy(event.target.checked)}
                disabled={busy || petPolicyQuery.isLoading}
                className="mt-0.5 h-4 w-4 accent-app-primary"
              />
              <span>
                <span className="block font-medium text-app-foreground">{t(strings.photoLibrary.enablePetDetection)}</span>
                {t(strings.photoLibrary.petDetectionPolicyHelp)}
              </span>
            </label>
            {!petDetectionEnabled && petPendingJobCount > 0 && <Button size="sm" variant="secondary" onClick={() => void savePetPolicy(false)} disabled={busy}>
              {t(strings.photoLibrary.retryPetCancellation, { count: petPendingJobCount })}
            </Button>}
            <div className="flex flex-wrap gap-2">
              <SelectControl
                value={subjectKind}
                onChange={(event) => {
                  if (isOneOf(["person", "pet"], event.target.value)) setSubjectKind(event.target.value);
                }}
                disabled={busy}
                aria-label={t(strings.photoLibrary.subjectKind)}
                className="h-10 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground"
              >
                <option value="person">{t(strings.photoLibrary.subjectPerson)}</option>
                <option value="pet">{t(strings.photoLibrary.subjectPet)}</option>
              </SelectControl>
              <Input
                value={subjectLabel}
                onChange={(event) => setSubjectLabel(event.target.value)}
                maxLength={64}
                aria-label={t(strings.photoLibrary.subjectName)}
                placeholder={t(strings.photoLibrary.subjectName)}
                disabled={busy}
              />
              <Button size="sm" onClick={() => void createSubject()} disabled={busy || !subjectLabel.trim()}>
                {t(strings.photoLibrary.createSubject)}
              </Button>
            </div>
            <div className="flex flex-wrap items-end gap-2 border-t border-app-border pt-3">
              <label className="flex min-w-44 flex-col gap-1 text-xs text-app-muted-foreground">
                {t(strings.photoLibrary.splitSubjectSource)}
                <SelectControl
                  value={splitSourceSubjectId}
                  onChange={(event) => setSplitSourceSubjectId(event.target.value)}
                  disabled={busy || subjects.length === 0}
                  className="h-9 rounded-control border border-app-border bg-app-surface px-2 text-xs text-app-foreground"
                >
                  <option value="">{t(strings.photoLibrary.chooseSubject)}</option>
                  {subjects.map((subject) => <option key={subject.id} value={subject.id}>{subject.kind === "person" ? t(strings.photoLibrary.subjectPerson) : t(strings.photoLibrary.subjectPet)}: {subject.label}</option>)}
                </SelectControl>
              </label>
              <label className="flex min-w-44 flex-col gap-1 text-xs text-app-muted-foreground">
                {t(strings.photoLibrary.splitSubjectNewName)}
                <Input
                  value={splitSubjectLabel}
                  onChange={(event) => setSplitSubjectLabel(event.target.value)}
                  maxLength={64}
                  disabled={busy}
                />
              </label>
              <Button size="sm" variant="secondary" onClick={() => void splitSelectedSubject()} disabled={busy || selectedAssetIds.size === 0 || !splitSourceSubjectId || !splitSubjectLabel.trim()}>
                {t(strings.photoLibrary.splitSelectedSubject)}
              </Button>
              <span className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.splitSubjectHelp)}</span>
            </div>
            {subjectsQuery.isLoading ? <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p> : (
              subjects.length === 0 ? <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.noSubjects)}</p> :
                <ul className="flex flex-wrap gap-2">
                  {subjects.map((subject) => (
                    <li key={subject.id} className="inline-flex items-center gap-2 rounded-control border border-app-border px-2 py-1 text-xs text-app-foreground">
                      <span>{subject.kind === "person" ? t(strings.photoLibrary.subjectPerson) : t(strings.photoLibrary.subjectPet)}: {subject.label}</span>
                      <RclButton type="button" onClick={() => {
                        setActiveAlbumId("");
                        setFilterSubjectId((current) => current === subject.id ? "" : subject.id);
                        if (filterSubjectId !== subject.id) {
                          setSearchText("");
                          setSearchTerm("");
                        }
                      }} aria-pressed={filterSubjectId === subject.id}>
                        {t(filterSubjectId === subject.id ? strings.photoLibrary.clearSubjectFilter : strings.photoLibrary.viewSubjectPhotos)}
                      </RclButton>
                      {subjects.some((candidate) => candidate.kind === subject.kind && candidate.id !== subject.id) && (
                        <>
                          <SelectControl
                            value={mergeTargetBySubject[subject.id] ?? ""}
                            onChange={(event) => setMergeTargetBySubject((current) => ({ ...current, [subject.id]: event.target.value }))}
                            disabled={busy}
                            aria-label={t(strings.photoLibrary.mergeTarget, { subject: subject.label })}
                            className="h-8 max-w-36 rounded-control border border-app-border bg-app-surface px-2 text-xs text-app-foreground"
                          >
                            <option value="">{t(strings.photoLibrary.mergeInto)}</option>
                            {subjects.filter((candidate) => candidate.kind === subject.kind && candidate.id !== subject.id).map((candidate) => (
                              <option key={candidate.id} value={candidate.id}>{candidate.label}</option>
                            ))}
                          </SelectControl>
                          <RclButton type="button" onClick={() => void mergeSubject(subject)} disabled={busy || !mergeTargetBySubject[subject.id]}>
                            {t(strings.photoLibrary.mergeSubject)}
                          </RclButton>
                        </>
                      )}
                      <RclButton type="button" onClick={() => void deleteSubject(subject)} disabled={busy} aria-label={t(strings.photoLibrary.deleteSubject, { subject: subject.label })}>×</RclButton>
                    </li>
                  ))}
                </ul>
            )}
          </div>
          <div className="flex flex-wrap items-end gap-3">
            <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.photoLibrary.sourceFolders)}
              <SelectControl
                value={selectedFolderId}
                onChange={(event) => {
                  setSelectedFolderId(event.target.value);
                  if (!event.target.value) {
                    setFolderLabel("");
                    setFolderSettings(newFolderSettings());
                    setIncludePatternsText("");
                    setExcludePatternsText("");
                    setDefaultTagsText("");
                  }
                }}
                disabled={busy || sourceFolders.length === 0}
                className="h-10 min-w-52 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground"
              >
                <option value="">{t(sourceFolders.length === 0 ? strings.photoLibrary.noSourceFolders : strings.photoLibrary.createSourceFolder)}</option>
                {sourceFolders.map((folder) => <option key={folder.id} value={folder.id}>{folder.label}</option>)}
              </SelectControl>
            </label>
            <p className="max-w-prose text-xs text-app-muted-foreground">{t(strings.photoLibrary.sourceFolderImportHelp)}</p>
            <label className="flex min-w-52 flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.photoLibrary.sourceFolderName)}
              <Input value={folderLabel} onChange={(event) => setFolderLabel(event.target.value)} maxLength={200} disabled={busy}  />
            </label>
            <label className="flex h-10 items-center gap-2 text-xs text-app-muted-foreground">
              <RclCheckbox
                checked={folderSettings.recursive}
                onChange={(event) => setFolderSettings((current) => ({ ...current, recursive: event.target.checked }))}
                disabled={busy}
                className="h-4 w-4 accent-app-primary"
              />
              {t(strings.photoLibrary.recursive)}
            </label>
            <label className="flex h-10 items-center gap-2 text-xs text-app-muted-foreground">
              <RclCheckbox
                checked={folderSettings.preserve_hierarchy}
                onChange={(event) => setFolderSettings((current) => ({ ...current, preserve_hierarchy: event.target.checked }))}
                disabled={busy}
                className="h-4 w-4 accent-app-primary"
              />
              {t(strings.photoLibrary.preserveHierarchy)}
            </label>
            <label className="flex items-center gap-2 text-xs text-app-muted-foreground">
              <RclCheckbox
                checked={folderSettings.suggest_categories_on_import}
                onChange={(event) => setFolderSettings((current) => ({ ...current, suggest_categories_on_import: event.target.checked }))}
                disabled={busy}
                className="h-4 w-4 accent-app-primary"
              />
              {t(strings.photoLibrary.suggestCategoriesOnImport)}
            </label>
            <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.photoLibrary.metadataPolicy)}
              <SelectControl
                value={selectedFolder ? (folderSettings.metadata_policy || "none") : (folderSettings.metadata_policy ?? "")}
                onChange={(event) => {
                  const metadataPolicy = event.target.value;
                  if (isOneOf(["none", "basic", "descriptive"], metadataPolicy)) setFolderSettings((current) => ({ ...current, metadata_policy: metadataPolicy }));
                }}
                disabled={busy}
                className="h-10 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground"
              >
                {!selectedFolder && <option value="">{t(strings.photoLibrary.metadataUseCollectionDefault, { policy: t(editLibraryDefaultMetadataPolicy === "none" ? strings.photoLibrary.metadataNone : editLibraryDefaultMetadataPolicy === "basic" ? strings.photoLibrary.metadataBasic : strings.photoLibrary.metadataDescriptive) })}</option>}
                <option value="none">{t(strings.photoLibrary.metadataNone)}</option>
                <option value="basic">{t(strings.photoLibrary.metadataBasic)}</option>
                <option value="descriptive">{t(strings.photoLibrary.metadataDescriptive)}</option>
              </SelectControl>
            </label>
            <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.photoLibrary.duplicateHandling)}
              <SelectControl
                value={folderSettings.duplicate_handling ?? "merge"}
                onChange={(event) => {
                  const duplicateHandling = event.target.value;
                  if (isOneOf(["merge", "link_only"], duplicateHandling)) setFolderSettings((current) => ({ ...current, duplicate_handling: duplicateHandling }));
                }}
                disabled={busy}
                className="h-10 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground"
              >
                <option value="merge">{t(strings.photoLibrary.duplicateMerge)}</option>
                <option value="link_only">{t(strings.photoLibrary.duplicateLinkOnly)}</option>
              </SelectControl>
              <span>{t(strings.photoLibrary.duplicateHandlingHelp)}</span>
            </label>
            <fieldset className="flex min-w-56 flex-col gap-2 text-xs text-app-muted-foreground" disabled={busy}>
              <legend>{t(strings.photoLibrary.acceptedFormats)}</legend>
              <span>{t(strings.photoLibrary.acceptedFormatsHelp)}</span>
              <div className="flex flex-wrap gap-x-3 gap-y-2">
                {["jpeg", "png", "gif", "webp", "avif", "heic", "tiff", "bmp"].map((format) => (
                  <label key={format} className="flex items-center gap-1.5">
                    <RclCheckbox
                      checked={(folderSettings.accepted_formats ?? []).includes(format)}
                      onChange={(event) => setFolderSettings((current) => {
                        const values = new Set(current.accepted_formats ?? []);
                        if (event.target.checked) values.add(format);
                        else values.delete(format);
                        return { ...current, accepted_formats: [...values].sort() };
                      })}
                      className="h-3.5 w-3.5 accent-app-primary"
                    />
                    <span>{format.toUpperCase()}</span>
                  </label>
                ))}
              </div>
            </fieldset>
            <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.photoLibrary.maxDepth)}
              <Input
                type="number"
                min={1}
                max={64}
                value={folderSettings.max_depth}
                onChange={(event) => setFolderSettings((current) => ({ ...current, max_depth: Math.min(64, Math.max(1, Number(event.target.value) || 1)) }))}
                disabled={busy || !folderSettings.recursive}
                className="w-24"
              />
            </label>
            <Button size="sm" onClick={() => void saveFolderSettings()} disabled={busy || !folderLabel.trim()}>
              {t(selectedFolder ? strings.photoLibrary.saveFolderSettings : strings.photoLibrary.createSourceFolder)}
            </Button>
            <Button size="sm" onClick={() => void removeFolderSettings()} disabled={busy || !selectedFolder}>
              {t(strings.photoLibrary.forgetFolder)}
            </Button>
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.photoLibrary.includePatterns)}
              <RclTextarea
                value={includePatternsText}
                onChange={(event) => setIncludePatternsText(event.target.value)}
                disabled={busy}
                rows={3}
                placeholder={t(strings.photoLibrary.includePatterns)}
                className="rounded-control border border-app-border bg-app-surface px-3 py-2 text-sm text-app-foreground"
              />
            </label>
            <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.photoLibrary.excludePatterns)}
              <RclTextarea
                value={excludePatternsText}
                onChange={(event) => setExcludePatternsText(event.target.value)}
                disabled={busy}
                rows={3}
                placeholder={t(strings.photoLibrary.excludePatterns)}
                className="rounded-control border border-app-border bg-app-surface px-3 py-2 text-sm text-app-foreground"
              />
            </label>
          </div>
          <label className="flex max-w-prose flex-col gap-1 text-xs text-app-muted-foreground">
            {t(strings.photoLibrary.defaultFolderTags)}
            <RclTextarea
              value={defaultTagsText}
              onChange={(event) => setDefaultTagsText(event.target.value)}
              disabled={busy}
              rows={3}
              placeholder={t(strings.photoLibrary.defaultFolderTagsPlaceholder)}
              className="rounded-control border border-app-border bg-app-surface px-3 py-2 text-sm text-app-foreground"
            />
            <span>{t(strings.photoLibrary.defaultFolderTagsHelp)}</span>
          </label>
          <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.folderRulesHelp)}</p>
          <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.suggestCategoriesOnImportHelp)}</p>
          <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.metadataPrivacyHelp)}</p>
        </div>
      )}
      {(removedFoldersQuery.data?.folders.length ?? 0) > 0 && (
        <div className="flex flex-col gap-2 rounded-panel border border-app-border p-3">
          <div>
            <h3 className="text-sm font-medium text-app-foreground">{t(strings.photoLibrary.removedFolders)}</h3>
            <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.removedFoldersHelp)}</p>
          </div>
          <ul className="flex flex-wrap gap-2">
            {removedFoldersQuery.data?.folders.map((folder) => (
              <li key={folder.id} className="inline-flex items-center gap-2 rounded-control border border-app-border px-2 py-1 text-xs text-app-foreground">
                <span>{folder.label}</span>
                <Button size="sm" variant="secondary" onClick={() => void restoreFolderSettings(folder.id)} disabled={busy}>
                  {t(strings.photoLibrary.restoreFolder)}
                </Button>
              </li>
            ))}
          </ul>
        </div>
      )}
      {assets.length > 0 && (
        <div className="flex flex-wrap items-center gap-3">
          <span className="text-sm text-app-muted-foreground">{t(strings.photoLibrary.selectedPhotoCount, { count: selectedAssetIds.size })}</span>
          <span className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.selectionLimitNote)}</span>
          {selectedAssetIds.size > 0 && (
            <>
              <fieldset className="flex min-w-44 flex-col gap-1 text-xs text-app-muted-foreground" disabled={busy}>
                <legend>{t(strings.photoLibrary.bulkCategoryLabel)}</legend>
                {allPhotoCategories.map((category) => (
                  <RclCheckbox
                    key={category}
                    label={t(strings.photoLibrary.category[categoryLabelKey(category)])}
                    checked={bulkCategoryDraft.includes(category)}
                    onCheckedChange={(checked) => setBulkCategoryDraft((current) => checked ? [...current, category] : current.filter((item) => item !== category))}
                  />
                ))}
                <span className="max-w-xs text-xs text-app-muted-foreground">{t(strings.photoLibrary.categoryOverrideHelp)}</span>
              </fieldset>
              <Button size="sm" variant="secondary" onClick={() => void setSelectedCategoryOverrides()} disabled={busy}>
                {t(strings.photoLibrary.setSelectedCategories)}
              </Button>
              <Button size="sm" variant="secondary" onClick={() => void clearSelectedCategoryOverrides()} disabled={busy}>
                {t(strings.photoLibrary.clearSelectedCategoryOverrides)}
              </Button>
            </>
          )}
          <Button size="sm" variant="secondary" onClick={() => void toggleSelectedPhotoTrash()} disabled={busy || selectedAssetIds.size === 0}>
            {t(showTrash ? strings.photoLibrary.restoreSelectedPhotos : strings.photoLibrary.trashSelectedPhotos)}
          </Button>
          <Button size="sm" variant="secondary" onClick={() => void exportSelectedPhotos()} disabled={busy || selectedAssetIds.size === 0}>
            {t(strings.photoLibrary.exportSelectedPhotos)}
          </Button>
          <Button size="sm" onClick={() => void suggestCategoriesForSelected()} disabled={busy || selectedAssetIds.size === 0}>
            {t(strings.photoLibrary.suggestSelectedCategories)}
          </Button>
          {faceDetectionEnabled && <Button size="sm" variant="secondary" onClick={() => void detectFacesForSelected()} disabled={busy || selectedAssetIds.size === 0 || facePolicyQuery.isLoading}>
            {t(strings.photoLibrary.detectFacesForSelected)}
          </Button>}
          {petDetectionEnabled && <Button size="sm" variant="secondary" onClick={() => void detectPetsForSelected()} disabled={busy || selectedAssetIds.size === 0 || petDetectionRevision <= 0 || petPolicyQuery.isLoading}>
            {t(strings.photoLibrary.detectPetsForSelected)}
          </Button>}
          {activeAlbumId ? (
            <Button size="sm" variant="secondary" onClick={() => void updateSelectedAlbum(true)} disabled={busy || selectedAssetIds.size === 0}>
              {t(strings.photoLibrary.removeSelectedFromAlbum)}
            </Button>
          ) : (
            <>
              <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
                {t(strings.photoLibrary.albumTarget)}
                <SelectControl
                  value={albumTargetId}
                  onChange={(event) => setAlbumTargetId(event.target.value)}
                  disabled={busy || albums.length === 0}
                  className="h-9 min-w-44 rounded-control border border-app-border bg-app-surface px-2 text-xs text-app-foreground"
                >
                  <option value="">{t(strings.photoLibrary.chooseAlbum)}</option>
                  {albums.map((album) => <option key={album.id} value={album.id}>{album.label}</option>)}
                </SelectControl>
              </label>
              <Button size="sm" variant="secondary" onClick={() => void updateSelectedAlbum(false)} disabled={busy || selectedAssetIds.size === 0 || !albumTargetId}>
                {t(strings.photoLibrary.addSelectedToAlbum)}
              </Button>
            </>
          )}
          <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
            {t(strings.photoLibrary.bulkSubjectLabel)}
            <SelectControl
              value={bulkSubjectId}
              onChange={(event) => setBulkSubjectId(event.target.value)}
              disabled={busy || subjects.length === 0}
              className="h-9 min-w-44 rounded-control border border-app-border bg-app-surface px-2 text-xs text-app-foreground"
            >
              <option value="">{t(strings.photoLibrary.chooseSubject)}</option>
              {subjects.map((subject) => <option key={subject.id} value={subject.id}>{subject.kind === "person" ? t(strings.photoLibrary.subjectPerson) : t(strings.photoLibrary.subjectPet)}: {subject.label}</option>)}
            </SelectControl>
          </label>
          <Button size="sm" onClick={() => void updateSelectedSubjectAssignments(false)} disabled={busy || selectedAssetIds.size === 0 || !bulkSubjectId}>
            {t(strings.photoLibrary.assignSubjectToSelected)}
          </Button>
          <Button size="sm" variant="secondary" onClick={() => void updateSelectedSubjectAssignments(true)} disabled={busy || selectedAssetIds.size === 0 || !bulkSubjectId}>
            {t(strings.photoLibrary.removeSubjectFromSelected)}
          </Button>
          <RclForm aria-label={t(strings.photoLibrary.batchReviewHelp)} onSubmit={() => void updateSelectedPhotoReviews()}>
            <div className="flex flex-wrap items-end gap-2 rounded-control border border-app-border p-2">
            <span className="basis-full text-xs text-app-muted-foreground">{t(strings.photoLibrary.batchReviewHelp)}</span>
            <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.photoLibrary.rating)}
              <SelectControl value={bulkReviewDraft.rating} onChange={(event) => setBulkReviewDraft((value) => ({ ...value, rating: Number(event.target.value) }))} disabled={busy} className="h-9 rounded-control border border-app-border bg-app-surface px-2 text-xs text-app-foreground">
                {[0, 1, 2, 3, 4, 5].map((rating) => <option key={rating} value={rating}>{rating === 0 ? t(strings.photoLibrary.unrated) : rating}</option>)}
              </SelectControl>
            </label>
            <label className="flex items-center gap-2 text-xs text-app-muted-foreground">
              <RclCheckbox checked={bulkReviewDraft.favorite} onChange={(event) => setBulkReviewDraft((value) => ({ ...value, favorite: event.target.checked }))} disabled={busy} className="h-4 w-4 accent-app-primary" />
              {t(strings.photoLibrary.favorite)}
            </label>
            <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.photoLibrary.reviewState)}
              <SelectControl value={bulkReviewDraft.review_state} onChange={(event) => {
                const reviewState = event.target.value;
                if (isOneOf(reviewStates, reviewState)) setBulkReviewDraft((value) => ({ ...value, review_state: reviewState }));
              }} disabled={busy} className="h-9 rounded-control border border-app-border bg-app-surface px-2 text-xs text-app-foreground">
                <option value="unreviewed">{t(strings.photoLibrary.unreviewed)}</option>
                <option value="keep">{t(strings.photoLibrary.keepPhoto)}</option>
                <option value="reject">{t(strings.photoLibrary.rejectPhoto)}</option>
              </SelectControl>
            </label>
            <label className="flex min-w-40 flex-1 flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.photoLibrary.note)}
              <Input value={bulkReviewDraft.note} onChange={(event) => setBulkReviewDraft((value) => ({ ...value, note: event.target.value }))} maxLength={2000} disabled={busy} />
            </label>
            <Button size="sm" type="submit" variant="secondary" disabled={busy || selectedAssetIds.size === 0}>
              {t(strings.photoLibrary.applyReviewToSelected)}
            </Button>
            </div>
          </RclForm>
          <RclForm aria-label={t(strings.photoLibrary.addTagToSelected)} onSubmit={() => void tagSelectedPhotos()}>
            <div className="flex flex-wrap items-end gap-2">
            <Input value={bulkTag} onChange={(event) => setBulkTag(event.target.value)} maxLength={64} aria-label={t(strings.photoLibrary.bulkTagLabel)} placeholder={t(strings.photoLibrary.bulkTagLabel)} disabled={busy} />
            <Button size="sm" type="submit" disabled={busy || selectedAssetIds.size === 0 || !bulkTag.trim()}>
              {t(strings.photoLibrary.addTagToSelected)}
            </Button>
            <Button size="sm" type="button" variant="secondary" onClick={() => void untagSelectedPhotos()} disabled={busy || selectedAssetIds.size === 0 || !bulkTag.trim()}>
              {t(strings.photoLibrary.removeTagFromSelected)}
            </Button>
            <Button size="sm" type="button" variant="secondary" onClick={() => void restoreSelectedPhotoTag()} disabled={busy || selectedAssetIds.size === 0 || !bulkTag.trim()}>
              {t(strings.photoLibrary.restoreTagToSelected)}
            </Button>
            </div>
          </RclForm>
        </div>
      )}
      {activeLibraryId && (
        <section className="rounded-panel border border-app-border p-3" aria-labelledby="photo-tag-catalog-title">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 id="photo-tag-catalog-title" className="text-sm font-medium text-app-foreground">{t(strings.photoLibrary.tagCatalog)}</h3>
            <Button size="sm" variant="secondary" onClick={() => setShowTagCatalog((visible) => !visible)} aria-expanded={showTagCatalog}>
              {t(showTagCatalog ? strings.photoLibrary.hideTagCatalog : strings.photoLibrary.showTagCatalog)}
            </Button>
          </div>
          {showTagCatalog && (
            <div className="mt-3 flex flex-col gap-2">
              <Input
                value={tagCatalogQueryText}
                onChange={(event) => setTagCatalogQueryText(event.target.value.slice(0, 120))}
                maxLength={120}
                aria-label={t(strings.photoLibrary.searchTagCatalog)}
                placeholder={t(strings.photoLibrary.searchTagCatalog)}
                disabled={busy}
              />
              {tagCatalogQuery.isLoading && <p role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p>}
              {tagCatalogQuery.error && <p role="alert" className="text-xs text-app-danger">{errorMessage(tagCatalogQuery.error)}</p>}
              {!tagCatalogQuery.isLoading && !tagCatalogQuery.error && tagCatalog.length === 0 && (
                <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.tagCatalogEmpty)}</p>
              )}
              <ul className="flex flex-col gap-2">
                {tagCatalog.map((tag: PhotoUserTagSummary) => (
                  <li key={tag.id} className="flex flex-wrap items-center justify-between gap-2 rounded border border-app-border p-2">
                    <div className="min-w-0">
                      <div className="break-words text-sm font-medium text-app-foreground">{tag.label}</div>
                      <div className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.tagCatalogCounts, {
                        active: tag.active_user_assignments,
                        removed: tag.removed_user_assignments,
                        suggested: tag.suggested_model_assignments,
                        accepted: tag.accepted_model_assignments,
                        rejected: tag.rejected_model_assignments,
                      })}</div>
                    </div>
                    <Button size="sm" variant="secondary" onClick={() => setRenameTagFrom(tag.label)} disabled={busy}>
                      {t(strings.photoLibrary.useTagForEditing)}
                    </Button>
                  </li>
                ))}
              </ul>
              {tagCatalogQuery.hasNextPage && (
                <Button size="sm" variant="secondary" onClick={() => void tagCatalogQuery.fetchNextPage()} disabled={tagCatalogQuery.isFetchingNextPage}>
                  {t(tagCatalogQuery.isFetchingNextPage ? strings.photoLibrary.loading : strings.photoLibrary.loadMoreTags)}
                </Button>
              )}
            </div>
          )}
        </section>
      )}
      {activeLibraryId && (
        <RclForm aria-label={t(strings.photoLibrary.renameOrMergeTag)} onSubmit={() => void renameCollectionTag()}>
          <div className="flex flex-wrap items-end gap-2 rounded-panel border border-app-border p-3">
          <Input value={renameTagFrom} onChange={(event) => setRenameTagFrom(event.target.value)} maxLength={64} aria-label={t(strings.photoLibrary.renameTagFrom)} placeholder={t(strings.photoLibrary.renameTagFrom)} disabled={busy} />
          <Input value={renameTagTo} onChange={(event) => setRenameTagTo(event.target.value)} maxLength={64} aria-label={t(strings.photoLibrary.renameTagTo)} placeholder={t(strings.photoLibrary.renameTagTo)} disabled={busy} />
          <Button size="sm" type="submit" variant="secondary" disabled={busy || !renameTagFrom.trim() || !renameTagTo.trim()}>
            {t(strings.photoLibrary.renameOrMergeTag)}
          </Button>
          <Button size="sm" type="button" variant="secondary" onClick={() => void updateCollectionTagAssignments(false)} disabled={busy || !renameTagFrom.trim()}>
            {t(strings.photoLibrary.removeTagAcrossCollection)}
          </Button>
          <Button size="sm" type="button" variant="secondary" onClick={() => void updateCollectionTagAssignments(true)} disabled={busy || !renameTagFrom.trim()}>
            {t(strings.photoLibrary.restoreTagAcrossCollection)}
          </Button>
          <span className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.renameTagHelp)}</span>
          </div>
        </RclForm>
      )}
      {activeLibraryId && (
        <div className="flex flex-col gap-2 rounded-panel border border-app-border p-3">
          <div>
            <h3 className="text-sm font-medium text-app-foreground">{t(strings.photoLibrary.albums)}</h3>
            <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.albumsHelp)}</p>
          </div>
          <RclForm aria-label={t(strings.photoLibrary.createAlbum)} onSubmit={() => void createAlbum()}>
            <div className="flex flex-wrap items-end gap-2">
            <Input
              value={albumLabel}
              onChange={(event) => setAlbumLabel(event.target.value.slice(0, 64))}
              maxLength={64}
              aria-label={t(strings.photoLibrary.albumName)}
              placeholder={t(strings.photoLibrary.albumName)}
              disabled={busy}
            />
            <Button size="sm" type="submit" variant="secondary" disabled={busy || !albumLabel.trim()}>
              {t(strings.photoLibrary.createAlbum)}
            </Button>
            <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
              {t(strings.photoLibrary.browseAlbum)}
              <SelectControl
                value={activeAlbumId}
                onChange={(event) => applyAlbum(event.target.value)}
                disabled={busy || albums.length === 0}
                className="h-9 min-w-44 rounded-control border border-app-border bg-app-surface px-2 text-xs text-app-foreground"
              >
                <option value="">{t(strings.photoLibrary.allPhotos)}</option>
                {albums.map((album) => <option key={album.id} value={album.id}>{album.label} · {album.asset_count}</option>)}
              </SelectControl>
            </label>
            </div>
          </RclForm>
          {albums.length > 0 && (
            <ul className="flex flex-wrap gap-2">
              {albums.map((album) => (
                <li key={album.id} className="inline-flex items-center gap-1 rounded-control border border-app-border px-2 py-1 text-xs text-app-foreground">
                  <Button size="sm" variant={activeAlbumId === album.id ? "primary" : "secondary"} onClick={() => applyAlbum(album.id)} disabled={busy} aria-pressed={activeAlbumId === album.id}>
                    {album.label} · {album.asset_count}
                  </Button>
                  <RclButton type="button" onClick={() => void deleteAlbum(album)} disabled={busy} aria-label={t(strings.photoLibrary.deleteAlbum, { label: album.label })}>×</RclButton>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
      {activeLibraryId && (
        <div className="flex flex-col gap-2 rounded-panel border border-app-border p-3">
          <div>
            <h3 className="text-sm font-medium text-app-foreground">{t(strings.photoLibrary.savedSearches)}</h3>
            <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.savedSearchesHelp)}</p>
          </div>
          {(savedSearchesQuery.data?.saved_searches.length ?? 0) === 0 ? (
            <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.noSavedSearches)}</p>
          ) : (
            <ul className="flex flex-wrap gap-2">
              {savedSearchesQuery.data?.saved_searches.map((saved) => (
                <li key={saved.id} className="inline-flex items-center gap-1 rounded-control border border-app-border px-2 py-1 text-xs text-app-foreground">
                  <Button size="sm" variant="secondary" onClick={() => applySavedSearch(saved)} disabled={busy} title={`${saved.query || t(strings.photoLibrary.allPhotos)} · ${t(strings.photoLibrary.sortPhotos)}: ${saved.sort}${saved.subject_id ? ` · ${subjects.find((subject) => subject.id === saved.subject_id)?.label ?? ""}` : ""}`}>
                    {saved.label}
                  </Button>
                  <RclButton type="button" onClick={() => void deleteSavedSearch(saved.id)} disabled={busy} aria-label={t(strings.photoLibrary.deleteSavedSearch, { label: saved.label })}>×</RclButton>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
      <div className="flex flex-wrap items-end gap-2">
        <label className="flex min-w-64 flex-1 flex-col gap-1 text-xs text-app-muted-foreground">
          {t(strings.photoLibrary.searchPhotos)}
          <Input
            value={searchText}
            onChange={(event) => setSearchText(event.target.value.slice(0, 120))}
            maxLength={120}
            placeholder={t(strings.photoLibrary.searchPhotosPlaceholder)}
            disabled={busy}
           />
        </label>
        <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
          {t(strings.photoLibrary.sortPhotos)}
          <SelectControl
            value={assetSort}
            onChange={(event) => {
              if (isOneOf(["newest", "oldest", "largest", "smallest", "path_asc", "path_desc", "capture_asc", "capture_desc"], event.target.value)) setAssetSort(event.target.value);
            }}
            disabled={busy}
            className="h-9 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground"
          >
            <option value="newest">{t(strings.photoLibrary.sortNewest)}</option>
            <option value="oldest">{t(strings.photoLibrary.sortOldest)}</option>
            <option value="largest">{t(strings.photoLibrary.sortLargest)}</option>
            <option value="smallest">{t(strings.photoLibrary.sortSmallest)}</option>
            <option value="path_asc">{t(strings.photoLibrary.sortPathAscending)}</option>
            <option value="path_desc">{t(strings.photoLibrary.sortPathDescending)}</option>
            <option value="capture_asc">{t(strings.photoLibrary.sortCaptureAscending)}</option>
            <option value="capture_desc">{t(strings.photoLibrary.sortCaptureDescending)}</option>
          </SelectControl>
        </label>
        <Button size="sm" variant={groupByCaptureDate ? "primary" : "secondary"} onClick={() => setGroupByCaptureDate((grouped) => !grouped)} disabled={busy || !activeLibraryId} aria-pressed={groupByCaptureDate}>
          {t(groupByCaptureDate ? strings.photoLibrary.ungroupCaptureDates : strings.photoLibrary.groupCaptureDates)}
        </Button>
        <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
          {t(strings.photoLibrary.filterFavorite)}
          <SelectControl value={favoriteFilter} onChange={(event) => {
            if (isOneOf(["any", "true", "false"], event.target.value)) setFavoriteFilter(event.target.value);
          }} className="h-9 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground">
            <option value="any">{t(strings.photoLibrary.filterAny)}</option>
            <option value="true">{t(strings.photoLibrary.favorite)}</option>
            <option value="false">{t(strings.photoLibrary.notFavorite)}</option>
          </SelectControl>
        </label>
        <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
          {t(strings.photoLibrary.filterReviewState)}
          <SelectControl value={reviewStateFilter} onChange={(event) => {
            if (isOneOf(["", "unreviewed", "keep", "reject"], event.target.value)) setReviewStateFilter(event.target.value);
          }} className="h-9 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground">
            <option value="">{t(strings.photoLibrary.filterAny)}</option>
            <option value="unreviewed">{t(strings.photoLibrary.unreviewed)}</option>
            <option value="keep">{t(strings.photoLibrary.keepPhoto)}</option>
            <option value="reject">{t(strings.photoLibrary.rejectPhoto)}</option>
          </SelectControl>
        </label>
        <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
          {t(strings.photoLibrary.filterMinimumRating)}
          <SelectControl value={minimumRatingFilter} onChange={(event) => setMinimumRatingFilter(event.target.value)} className="h-9 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground">
            <option value="">{t(strings.photoLibrary.filterAny)}</option>
            {[1, 2, 3, 4, 5].map((rating) => <option key={rating} value={rating}>{rating}+</option>)}
          </SelectControl>
        </label>
        {(favoriteFilter !== "any" || reviewStateFilter || minimumRatingFilter) && (
          <Button size="sm" variant="secondary" onClick={() => { setFavoriteFilter("any"); setReviewStateFilter(""); setMinimumRatingFilter(""); }} disabled={busy}>
            {t(strings.photoLibrary.clearReviewFilters)}
          </Button>
        )}
        {searchText && (
          <Button size="sm" variant="secondary" onClick={() => setSearchText("")} disabled={busy}>
            {t(strings.photoLibrary.clearPhotoSearch)}
          </Button>
        )}
      </div>
      <details className="rounded-panel border border-app-border px-3 py-2">
        <summary className="cursor-pointer text-sm font-medium text-app-foreground">{t(strings.photoLibrary.structuralFilters)}</summary>
        <div className="mt-3 flex flex-wrap items-end gap-2">
          {([
            [strings.photoLibrary.minWidth, minWidthFilter, setMinWidthFilter],
            [strings.photoLibrary.maxWidth, maxWidthFilter, setMaxWidthFilter],
            [strings.photoLibrary.minHeight, minHeightFilter, setMinHeightFilter],
            [strings.photoLibrary.maxHeight, maxHeightFilter, setMaxHeightFilter],
          ] satisfies Array<[string, string, (value: string) => void]>).map(([label, value, setValue]) => (
            <label key={label} className="flex w-32 flex-col gap-1 text-xs text-app-muted-foreground">
              {t(label)}
              <Input type="number" min={1} max={30000} step={1} value={value} onChange={(event) => setValue(event.target.value)} disabled={busy} />
            </label>
          ))}
          <label className="flex w-36 flex-col gap-1 text-xs text-app-muted-foreground">
            {t(strings.photoLibrary.formatFilter)}
            <Input value={formatFilter} onChange={(event) => setFormatFilter(event.target.value.slice(0, 128))} placeholder={t(strings.photoLibrary.formatFilter)} disabled={busy} />
          </label>
          <label className="flex w-44 flex-col gap-1 text-xs text-app-muted-foreground">
            {t(strings.photoLibrary.mediaTypeFilter)}
            <Input value={mediaTypeFilter} onChange={(event) => setMediaTypeFilter(event.target.value.slice(0, 128))} placeholder={t(strings.photoLibrary.mediaTypeFilter)} disabled={busy} />
          </label>
          <label className="flex flex-col gap-1 text-xs text-app-muted-foreground">
            {t(strings.photoLibrary.orientationFilter)}
            <SelectControl value={orientationStateFilter} onChange={(event) => {
              if (isOneOf(["", "known", "unknown"], event.target.value)) setOrientationStateFilter(event.target.value);
            }} disabled={busy} className="h-9 rounded-control border border-app-border bg-app-surface px-3 text-sm text-app-foreground">
              <option value="">{t(strings.photoLibrary.filterAny)}</option>
              <option value="known">{t(strings.photoLibrary.orientationKnown)}</option>
              <option value="unknown">{t(strings.photoLibrary.orientationUnknown)}</option>
            </SelectControl>
          </label>
          {(minWidthFilter || maxWidthFilter || minHeightFilter || maxHeightFilter || formatFilter || mediaTypeFilter || orientationStateFilter) && (
            <Button size="sm" variant="secondary" onClick={() => { setMinWidthFilter(""); setMaxWidthFilter(""); setMinHeightFilter(""); setMaxHeightFilter(""); setFormatFilter(""); setMediaTypeFilter(""); setOrientationStateFilter(""); }} disabled={busy}>
              {t(strings.photoLibrary.clearStructuralFilters)}
            </Button>
          )}
        </div>
        <p className="mt-2 text-xs text-app-muted-foreground">{t(strings.photoLibrary.structuralFiltersHelp)}</p>
      </details>
      <RclForm aria-label={t(strings.photoLibrary.saveSearch)} onSubmit={() => void saveCurrentSearch()}>
        <div className="flex flex-wrap items-end gap-2">
        <Input
          value={savedSearchLabel}
          onChange={(event) => setSavedSearchLabel(event.target.value.slice(0, 64))}
          maxLength={64}
          aria-label={t(strings.photoLibrary.savedSearchName)}
          placeholder={t(strings.photoLibrary.savedSearchName)}
          disabled={busy}
        />
        <Button size="sm" type="submit" variant="secondary" disabled={busy || showTrash || !savedSearchLabel.trim()}>
          {t(strings.photoLibrary.saveSearch)}
        </Button>
        </div>
      </RclForm>
      <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.reviewFiltersSaved)}</p>
      {body}
      {assetsQuery.hasNextPage && (
        <div className="flex justify-center">
          <Button size="sm" onClick={() => void assetsQuery.fetchNextPage()} disabled={assetsQuery.isFetchingNextPage}>
            {t(strings.photoLibrary.loadMore)}
          </Button>
        </div>
      )}
    </section>
  );
}
