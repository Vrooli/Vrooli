import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { SelectControl } from "../../components/ui/select-control";
import { useRef, useState } from "react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import {
  photoLibraryClient,
  type PhotoDataImportAssetManifestItem,
  type PhotoDataImportAuthoredValue,
  type PhotoDataImportPreviewItem,
  type PhotoDataImportReference,
  type PhotoDataImportRecordInput,
  type PhotoDataImportAssetCheckpoint,
  type PhotoDataImportRecordCheckpoint,
  type PhotoDataImportRun,
} from "../../api/photoLibrary";
import { strings } from "../../consts/strings";
import { i18n, useTranslation } from "../../i18n";
import {
  packageAssetIsValid,
  packageRecordIsValid,
  photoPackageAssetFile,
  readPhotoDataPackage,
  scanPhotoDataPackageLines,
  verifyPhotoDataPackageAsset,
  type PhotoDataPackage,
  type PhotoDataPackageAsset,
  type PhotoDataPackageRecord,
} from "./photoDataImportPackage";
import { choosePhotoDirectory } from "./photoDirectoryAccess";

type Props = { libraryId: string };
type PreviewSummary = {
  assets: number;
  localVerified: number;
  localUnavailable: number;
  assetOutcomes: Record<string, number>;
  relationshipOutcomes: Record<string, number>;
  unsupportedKinds: Record<string, number>;
  configurationOutcomes: Record<string, number>;
  recordCount: number;
  referenceCount: number;
  complete: boolean;
};
type PreparedPackage = { package: PhotoDataPackage; summary: PreviewSummary; folderLabels: string[]; mappingSignature: string };
type InspectionPage = { runId: string; assets: PhotoDataImportAssetCheckpoint[]; records: PhotoDataImportRecordCheckpoint[]; afterAsset: number; afterRecord: number; hasMoreAssets: boolean; hasMoreRecords: boolean };

const batchSize = 200;
const applyBatchByteLimit = 2 << 20;
const applyFormats = new Set(["jpeg", "png", "gif", "webp", "avif", "heic", "tiff", "bmp"]);
const importRunsKey = (libraryId: string) => ["photo-data-import-runs", libraryId];
const mappingSignature = (mappings: Record<string, string>) => JSON.stringify(Object.entries(mappings).sort(([left], [right]) => left.localeCompare(right)));

function increment(counts: Record<string, number>, outcome: string) {
  counts[outcome] = (counts[outcome] ?? 0) + 1;
}

function numberInRange(value: unknown, minimum: number, maximum: number): boolean {
  return typeof value === "number" && Number.isFinite(value) && value >= minimum && value <= maximum;
}

function safeIntegerInRange(value: unknown, minimum: number, maximum: number): boolean {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= minimum && value <= maximum;
}

function normalizedLabelMatches(label: unknown, normalizedLabel: unknown): boolean {
  return typeof label === "string" && typeof normalizedLabel === "string"
    && normalizedLabel === label.trim().normalize("NFC").toLowerCase().normalize("NFC");
}

function isStringArray(value: unknown): value is string[] {
  return Array.isArray(value) && value.every((item) => typeof item === "string");
}

function cancellationRequested(request: { current: boolean }): boolean {
  return request.current;
}

function displayRunStatus(status: string): string {
  switch (status) {
    case "running": return i18n.t(strings.photoLibrary.dataImportStatusRunning);
    case "completed": return i18n.t(strings.photoLibrary.dataImportStatusCompleted);
    case "cancelled": return i18n.t(strings.photoLibrary.dataImportStatusCancelled);
    default: return i18n.t(strings.photoLibrary.dataImportStatusUnknown);
  }
}

function recordReferences(record: PhotoDataPackageRecord, sequence: number, destinationFolderId: string): PhotoDataImportReference[] {
  const base = { record_sequence: sequence, asset_key: record.asset_key, record_kind: record.kind };
  switch (record.kind) {
    case "location": {
      const payload = record.payload;
      return [{ ...base, reference_kind: "folder", label: String(payload.folder_label), source_archived: payload.folder_archived === true, destination_folder_id: destinationFolderId }];
    }
    case "tag": return [{ ...base, reference_kind: "tag", label: String(record.payload.label) }];
    case "category_suggestion": return [{ ...base, reference_kind: "category", label: String(record.payload.category) }];
    case "subject": return [{ ...base, reference_kind: "subject", label: String(record.payload.label), subject_kind: record.payload.kind === "person" ? "person" : "pet" }];
    case "album": return [{ ...base, reference_kind: "album", label: String(record.payload.label) }];
    default: return [];
  }
}

function authoredValue(record: PhotoDataPackageRecord, sequence: number): PhotoDataImportAuthoredValue | null {
  if (record.kind === "review") {
    const payload = record.payload;
    return {
      record_sequence: sequence,
      asset_key: record.asset_key,
      kind: "review",
      review: {
        rating: Number(payload.rating),
        favorite: payload.favorite === true,
        review_state: String(payload.review_state),
        note: String(payload.note),
      },
    };
  }
  if (record.kind === "category_override") {
    const payload = record.payload;
    return {
      record_sequence: sequence,
      asset_key: record.asset_key,
      kind: "category_override",
      category_override: { override_set: payload.override_set === true, categories: Array.isArray(payload.categories) ? payload.categories.filter((value): value is string => typeof value === "string") : [] },
    };
  }
  return null;
}

function applyUnsupportedReason(record: PhotoDataPackageRecord): string {
  if (["location", "tag", "review", "category_override", "subject", "album", "face_region", "pet_region", "asset_state_evidence"].includes(record.kind)) return "";
  return "unsupported_kind";
}

function validatePortableRecord(record: PhotoDataPackageRecord): boolean {
  const payload = record.payload;
  const exact = (fields: string[]) => Object.keys(payload).length === fields.length && fields.every((field) => Object.prototype.hasOwnProperty.call(payload, field));
  const str = (...fields: string[]) => fields.every((field) => typeof payload[field] === "string");
  const bool = (...fields: string[]) => fields.every((field) => typeof payload[field] === "boolean");
  const num = (...fields: string[]) => fields.every((field) => typeof payload[field] === "number" && Number.isFinite(payload[field]));
  const int = (...fields: string[]) => fields.every((field) => Number.isSafeInteger(payload[field]));
  const nullableString = (field: string) => payload[field] === null || typeof payload[field] === "string";
  const strings = (field: string) => Array.isArray(payload[field]) && payload[field].every((value) => typeof value === "string");
  const normalized = (value: unknown, max = 64) => typeof value === "string" && value.trim() !== "" && value === value.trim()
    && value === value.normalize("NFC") && !value.includes("\0") && Array.from(value).length <= max;
  const validTimestamp = (field: string) => {
    const value = payload[field];
    return value === "" || (typeof value === "string"
      && /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)$/.test(value)
      && !Number.isNaN(Date.parse(value)));
  };
  switch (record.kind) {
    case "location": return exact(["folder_label", "folder_archived", "relative_path", "source_modified_at", "imported_at"])
      && str("folder_label", "relative_path", "source_modified_at", "imported_at") && bool("folder_archived")
      && normalized(payload.folder_label, 200) && typeof payload.relative_path === "string" && payload.relative_path.length > 0
      && !payload.relative_path.startsWith("/") && !payload.relative_path.includes("\\") && !payload.relative_path.includes("\0")
      && !payload.relative_path.split("/").some((part) => part === "" || part === ".." || part === ".")
      && validTimestamp("source_modified_at") && validTimestamp("imported_at");
    case "tag": {
      const required = ["label", "normalized_label", "assignment_source", "confidence", "model_id", "review_state", "created_at", "removed_at"];
      const optional = ["source_evidence_package_fingerprint", "source_evidence_record_sequence"];
      const hasOrigin = optional.some((field) => Object.prototype.hasOwnProperty.call(payload, field));
      const originValid = !hasOrigin || (typeof payload.source_evidence_package_fingerprint === "string"
        && /^[a-f0-9]{64}$/.test(payload.source_evidence_package_fingerprint)
        && safeIntegerInRange(payload.source_evidence_record_sequence, 1, 5_000_000));
      return required.every((field) => Object.prototype.hasOwnProperty.call(payload, field))
      && Object.keys(payload).every((field) => required.includes(field) || optional.includes(field))
      && str("label", "normalized_label", "assignment_source", "model_id", "review_state", "created_at") && nullableString("removed_at") && num("confidence")
      && normalized(payload.label) && normalizedLabelMatches(payload.label, payload.normalized_label)
      && (payload.assignment_source === "user" || payload.assignment_source === "model") && (payload.review_state === "suggested" || payload.review_state === "accepted" || payload.review_state === "rejected")
      && numberInRange(payload.confidence, 0, 1) && validTimestamp("created_at") && validTimestamp("removed_at") && originValid;
    }
    case "review": return exact(["rating", "favorite", "review_state", "note", "updated_at"])
      && int("rating") && bool("favorite") && str("review_state", "note", "updated_at") && numberInRange(payload.rating, 0, 5)
      && ["unreviewed", "keep", "reject"].includes(String(payload.review_state)) && Array.from(String(payload.note)).length <= 2000 && validTimestamp("updated_at");
    case "category_suggestion": {
      const required = ["category", "evidence_labels", "confidence", "model_id", "model_version", "review_state", "created_at"];
      const optional = ["artifact_identity_status", "artifact_id", "artifact_revision", "artifact_digest_kind", "artifact_digest", "source_evidence_package_fingerprint", "source_evidence_record_sequence"];
      const allowed = [...required, ...optional];
      const hasOrigin = Object.prototype.hasOwnProperty.call(payload, "source_evidence_package_fingerprint") || Object.prototype.hasOwnProperty.call(payload, "source_evidence_record_sequence");
      const hasArtifact = Object.prototype.hasOwnProperty.call(payload, "artifact_identity_status") || optional.slice(1, 5).some((field) => Object.prototype.hasOwnProperty.call(payload, field));
      const artifactStatus = payload.artifact_identity_status;
      const artifactFields = ["artifact_id", "artifact_revision", "artifact_digest_kind", "artifact_digest"];
      const artifactValid = !hasArtifact || (artifactStatus === "verified"
        ? artifactFields.every((field) => typeof payload[field] === "string" && payload[field].trim() !== "")
        : artifactStatus === "unavailable" && artifactFields.every((field) => payload[field] === ""));
      const originFingerprint = payload.source_evidence_package_fingerprint;
      const originSequence = payload.source_evidence_record_sequence;
      const originValid = !hasOrigin || (typeof originFingerprint === "string" && /^[a-f0-9]{64}$/.test(originFingerprint)
        && safeIntegerInRange(originSequence, 1, 5_000_000));
      return required.every((field) => Object.prototype.hasOwnProperty.call(payload, field))
      && Object.keys(payload).every((field) => allowed.includes(field))
      && str("category", "model_id", "model_version", "review_state", "created_at") && strings("evidence_labels") && num("confidence") && normalized(payload.category)
      && Array.isArray(payload.evidence_labels) && payload.evidence_labels.length <= 32 && numberInRange(payload.confidence, 0, 1)
      && ["suggested", "accepted", "rejected"].includes(String(payload.review_state)) && validTimestamp("created_at") && artifactValid && originValid;
    }
    case "category_override": return exact(["override_set", "categories", "updated_at"]) && bool("override_set") && strings("categories") && str("updated_at")
      && payload.override_set === true && isStringArray(payload.categories) && payload.categories.length <= 10 && new Set(payload.categories).size === payload.categories.length
      && validTimestamp("updated_at");
    case "subject": return exact(["kind", "label", "normalized_label", "assigned_at"]) && str("kind", "label", "normalized_label", "assigned_at")
      && (payload.kind === "person" || payload.kind === "pet") && normalized(payload.label)
      && normalizedLabelMatches(payload.label, payload.normalized_label) && validTimestamp("assigned_at");
    case "asset_state_evidence": {
      const required = ["media_kind", "media_type", "format", "width", "height", "orientation", "metadata", "capture_time_utc", "imported_at", "lifecycle_state"];
      const optional = ["source_evidence_package_fingerprint", "source_evidence_record_sequence"];
      const hasOrigin = optional.some((field) => Object.prototype.hasOwnProperty.call(payload, field));
      const originValid = !hasOrigin || (typeof payload.source_evidence_package_fingerprint === "string"
        && /^[a-f0-9]{64}$/.test(payload.source_evidence_package_fingerprint)
        && safeIntegerInRange(payload.source_evidence_record_sequence, 1, 5_000_000));
      return required.every((field) => Object.prototype.hasOwnProperty.call(payload, field))
        && Object.keys(payload).every((field) => required.includes(field) || optional.includes(field))
        && str("media_kind", "media_type", "format", "capture_time_utc", "imported_at", "lifecycle_state")
        && normalized(payload.media_kind, 64) && typeof payload.media_type === "string" && payload.media_type.length <= 128 && typeof payload.format === "string" && payload.format.length > 0 && payload.format.length <= 16
        && int("width", "height", "orientation") && numberInRange(payload.width, 0, 100000)
        && numberInRange(payload.height, 0, 100000) && numberInRange(payload.orientation, 0, 8)
        && typeof payload.metadata === "object" && payload.metadata !== null && !Array.isArray(payload.metadata)
        && validTimestamp("capture_time_utc") && validTimestamp("imported_at") && payload.imported_at !== ""
        && (payload.lifecycle_state === "active" || payload.lifecycle_state === "trash") && originValid;
    }
    case "face_region":
    case "pet_region": {
      const face = record.kind === "face_region";
      const fields = face
        ? ["index", "x", "y", "width", "height", "confidence", "detector_id", "detector_revision", "created_at", "subject_kind", "subject_label", "subject_normalized_label"]
        : ["index", "x", "y", "width", "height", "label", "confidence", "model_id", "model_version", "created_at", "subject_kind", "subject_label", "subject_normalized_label"];
      const optional = ["source_evidence_package_fingerprint", "source_evidence_record_sequence"];
      const hasOrigin = optional.some((field) => Object.prototype.hasOwnProperty.call(payload, field));
      const originValid = !hasOrigin || (typeof payload.source_evidence_package_fingerprint === "string"
        && /^[a-f0-9]{64}$/.test(payload.source_evidence_package_fingerprint)
        && safeIntegerInRange(payload.source_evidence_record_sequence, 1, 5_000_000));
      if (!fields.every((field) => Object.prototype.hasOwnProperty.call(payload, field)) || Object.keys(payload).some((field) => !fields.includes(field) && !optional.includes(field))
        || !originValid || !int("index") || !num("x", "y", "width", "height") || !str("created_at", "subject_kind", "subject_label", "subject_normalized_label") || !validTimestamp("created_at")) return false;
      if (face ? !str("detector_id", "detector_revision") : !str("label", "model_id", "model_version")) return false;
      const x = Number(payload.x), y = Number(payload.y), width = Number(payload.width), height = Number(payload.height);
      const confidenceValid = face ? num("confidence") && numberInRange(payload.confidence, 0, 1) : payload.confidence === null || (num("confidence") && numberInRange(payload.confidence, 0, 1));
      const kind = payload.subject_kind, label = payload.subject_label, normalizedLabel = payload.subject_normalized_label;
      return safeIntegerInRange(payload.index, 0, Number.MAX_SAFE_INTEGER) && x >= 0 && y >= 0 && width > 0 && height > 0 && x + width <= 1.000001 && y + height <= 1.000001 && confidenceValid
        && (kind === "" || kind === "person" || kind === "pet") && ((kind === "") === (label === "")) && ((label === "") === (normalizedLabel === ""))
        && (label === "" || (normalized(label) && normalizedLabelMatches(label, normalizedLabel)));
    }
    case "album": return exact(["label", "normalized_label", "added_at"]) && str("label", "normalized_label", "added_at") && normalized(payload.label)
      && normalizedLabelMatches(payload.label, payload.normalized_label) && validTimestamp("added_at");
    default: return true;
  }
}

async function preparePackage(
  directory: FileSystemDirectoryHandle,
  libraryId: string,
  folderMappings: Record<string, string>,
  signal: AbortSignal,
  onProgress: (message: string) => void,
): Promise<PreparedPackage> {
  const t = i18n.t;
  const packageData = await readPhotoDataPackage(directory);
  const { manifest } = packageData;
  if (manifest.asset_count > 5_000_000 || manifest.catalog_record_count > 5_000_000) throw new Error(t(strings.photoLibrary.dataImportPreviewFailed));
  const assetsFile = await directory.getFileHandle(manifest.assets_file).then((handle) => handle.getFile());
  const seen = new Set<string>();
  const assetOutcomes: Record<string, number> = {};
  let verifiedCount = 0;
  let assetBatch: PhotoDataImportPreviewItem[] = [];
  let assetCount = 0;
  const sendAssetBatch = async () => {
    if (assetBatch.length === 0) return;
    const response = await photoLibraryClient.previewPhotoDataImport(libraryId, { items: assetBatch }, signal);
    if (response.items.length !== assetBatch.length) {
      throw new Error(t(strings.photoLibrary.dataImportPreviewResponseMismatch));
    }
    response.items.forEach((result, index) => {
      const expected = assetBatch[index];
      if (!expected || expected.asset_key !== result.asset_key || !result.outcome) throw new Error(t(strings.photoLibrary.dataImportPreviewResponseMismatch));
      increment(assetOutcomes, result.outcome);
    });
    assetBatch = [];
  };
  await scanPhotoDataPackageLines(assetsFile, async (value) => {
    if (signal.aborted) throw new DOMException("Cancelled", "AbortError");
    if (!packageAssetIsValid(value)) throw new Error(t(strings.photoLibrary.dataImportAssetInvalid, { sequence: assetCount + 1 }));
    const asset = value;
    if (!applyFormats.has(asset.format) || asset.format !== asset.format.toLowerCase()) throw new Error(t(strings.photoLibrary.dataImportFormatUnsupported, { format: asset.format }));
    assetCount += 1;
    const duplicate = seen.has(asset.sha256);
    if (!duplicate) seen.add(asset.sha256);
    let localStatus: PhotoDataImportPreviewItem["local_status"] = duplicate ? "duplicate" : "missing";
    if (!duplicate) {
      try {
        const original = await photoPackageAssetFile(directory, asset);
        localStatus = original.size !== asset.size_bytes ? "size_conflict" : await verifyPhotoDataPackageAsset(directory, asset) ? "verified" : "digest_conflict";
      } catch {
        localStatus = "missing";
      }
    }
    const verified = localStatus === "verified";
    if (verified) verifiedCount += 1;
    assetBatch.push({ asset_key: asset.asset_key, sha256: asset.sha256, size_bytes: asset.size_bytes, local_status: localStatus });
    if (assetBatch.length === batchSize) await sendAssetBatch();
    if (assetCount % batchSize === 0) onProgress(t(strings.photoLibrary.dataImportAssetProgress, { completed: assetCount, total: manifest.asset_count }));
  });
  if (assetCount !== manifest.asset_count) throw new Error(t(strings.photoLibrary.dataImportAssetCountMismatch, { expected: manifest.asset_count, actual: assetCount }));
  await sendAssetBatch();

  const configResponse = await photoLibraryClient.previewPhotoDataImport(libraryId, { configuration: packageData.configuration }, signal);
  const configurationOutcomes: Record<string, number> = {};
  for (const conflict of configResponse.configuration) increment(configurationOutcomes, conflict.outcome);

  const recordsFile = await directory.getFileHandle(manifest.catalog_records_file).then((handle) => handle.getFile());
  const knownDigests = seen;
  const referencesBatch: PhotoDataImportReference[] = [];
  const authoredBatch: PhotoDataImportAuthoredValue[] = [];
  const relationshipOutcomes: Record<string, number> = {};
  const unsupportedKinds: Record<string, number> = {};
  const folderLabels = new Set<string>();
  let relationshipRecords = 0;
  let referenceCount = 0;
  let pendingItems = 0;
  const flushRelationships = async () => {
    if (!referencesBatch.length && !authoredBatch.length) return;
    const refs = referencesBatch.splice(0, batchSize);
    const authored = authoredBatch.splice(0, batchSize);
    const response = await photoLibraryClient.previewPhotoDataImport(libraryId, { references: refs, authored_values: authored }, signal);
    if (response.references.length !== refs.length || response.authored_values.length !== authored.length) {
      throw new Error(t(strings.photoLibrary.dataImportPreviewResponseMismatch));
    }
    for (let index = 0; index < refs.length; index += 1) {
      const expected = refs[index], result = response.references[index];
      if (!expected || !result || expected.record_sequence !== result.record_sequence || expected.asset_key !== result.asset_key || expected.reference_kind !== result.reference_kind || expected.label !== result.label || !result.outcome) {
        throw new Error(t(strings.photoLibrary.dataImportPreviewResponseMismatch));
      }
      increment(relationshipOutcomes, result.outcome);
    }
    for (let index = 0; index < authored.length; index += 1) {
      const expected = authored[index], result = response.authored_values[index];
      if (!expected || !result || expected.record_sequence !== result.record_sequence || expected.asset_key !== result.asset_key || expected.kind !== result.kind || !result.outcome) {
        throw new Error(t(strings.photoLibrary.dataImportPreviewResponseMismatch));
      }
      increment(relationshipOutcomes, result.outcome);
    }
    pendingItems = 0;
  };
  const recordsScanned = await scanPhotoDataPackageLines(recordsFile, async (value, sequence) => {
    if (signal.aborted) throw new DOMException("Cancelled", "AbortError");
    if (!packageRecordIsValid(value)) throw new Error(t(strings.photoLibrary.dataImportRecordInvalid, { sequence }));
    const record = value;
    const bytes = new TextEncoder().encode(JSON.stringify(record)).byteLength;
    if (bytes > 1 << 20) throw new Error(t(strings.photoLibrary.dataImportRecordTooLarge, { sequence }));
    if (!knownDigests.has(record.asset_key.slice("sha256:".length))) throw new Error(t(strings.photoLibrary.dataImportRecordMissingAsset, { sequence }));
    if (!validatePortableRecord(record)) throw new Error(t(strings.photoLibrary.dataImportRecordPayloadInvalid, { sequence, kind: record.kind }));
    relationshipRecords += 1;
    if (record.kind === "location") {
      folderLabels.add(String(record.payload.folder_label));
      if (folderLabels.size > 500) throw new Error(t(strings.photoLibrary.dataImportTooManyFolders));
    }
    const refs = recordReferences(record, sequence, folderMappings[String(record.payload.folder_label)] ?? "");
    referenceCount += refs.length;
    for (const reference of refs) {
      referencesBatch.push(reference);
      pendingItems += 1;
      if (pendingItems >= batchSize) await flushRelationships();
    }
    const authored = authoredValue(record, sequence);
    if (authored) {
      authoredBatch.push(authored);
      pendingItems += 1;
      if (pendingItems >= batchSize) await flushRelationships();
    }
    const unsupported = applyUnsupportedReason(record);
    if (unsupported) increment(unsupportedKinds, unsupported);
    else if (!refs.length && !authored) increment(relationshipOutcomes, "preflight_valid");
    if (relationshipRecords % batchSize === 0) onProgress(t(strings.photoLibrary.dataImportRecordProgress, { completed: relationshipRecords, total: manifest.catalog_record_count }));
  });
  await flushRelationships();
  if (recordsScanned !== manifest.catalog_record_count) throw new Error(t(strings.photoLibrary.dataImportRecordInvalid, { sequence: recordsScanned + 1 }));
  const mappingsComplete = [...folderLabels].every((label) => Boolean(folderMappings[label]));
  const summary: PreviewSummary = {
    assets: assetCount,
    localVerified: verifiedCount,
    localUnavailable: assetCount - verifiedCount,
    assetOutcomes,
    relationshipOutcomes,
    unsupportedKinds,
    configurationOutcomes,
    recordCount: recordsScanned,
    referenceCount,
    complete: true,
  };
  if (!mappingsComplete) onProgress(t(strings.photoLibrary.dataImportMissingMappings));
  return { package: packageData, summary, folderLabels: [...folderLabels].sort((a, b) => a.localeCompare(b)), mappingSignature: mappingSignature(folderMappings) };
}

export function PhotoDataImportPanel({ libraryId }: Props) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [directory, setDirectory] = useState<FileSystemDirectoryHandle | null>(null);
  const [prepared, setPrepared] = useState<PreparedPackage | null>(null);
  const [folderMappings, setFolderMappings] = useState<Record<string, string>>({});
  const [destinationFolderId, setDestinationFolderId] = useState("");
  const [reviewPolicy, setReviewPolicy] = useState<"" | "preserve" | "replace">("");
  const [overridePolicy, setOverridePolicy] = useState<"" | "preserve" | "replace">("");
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState("");
  const [error, setError] = useState("");
  const [confirmRunId, setConfirmRunId] = useState("");
  const [notice, setNotice] = useState("");
  const [selectedRun, setSelectedRun] = useState<PhotoDataImportRun | null>(null);
  const [inspectionPage, setInspectionPage] = useState<InspectionPage | null>(null);
  const [inspectionLoading, setInspectionLoading] = useState(false);
  const [activeRunId, setActiveRunId] = useState("");
  const [reselectedForRunId, setReselectedForRunId] = useState("");
  const cancelRequested = useRef(false);
  const runsQuery = useInfiniteQuery({
    queryKey: importRunsKey(libraryId),
    initialPageParam: "",
    queryFn: ({ pageParam }) => photoLibraryClient.listPhotoDataImportRuns(libraryId, pageParam, 50),
    getNextPageParam: (page) => page.next_cursor || undefined,
    enabled: Boolean(libraryId),
  });
  const foldersQuery = useQuery({ queryKey: ["photo-folders", libraryId, "active"], queryFn: () => photoLibraryClient.listFolders(libraryId, "active"), enabled: Boolean(libraryId) });
  const folders = (foldersQuery.data?.folders ?? []).filter((folder) => !folder.removed_at);
  const runs = runsQuery.data?.pages.flatMap((page) => page.runs) ?? [];

  const chooseDirectory = async () => {
    setError(""); setNotice(""); setPrepared(null); setSelectedRun(null); setReselectedForRunId("");
    try {
      const selected = await choosePhotoDirectory();
      if (!selected) throw new Error(t(strings.photoLibrary.dataImportUnsupportedDirectory));
      setDirectory(selected);
      setFolderMappings({});
      setDestinationFolderId("");
      setReviewPolicy("");
      setOverridePolicy("");
      setNotice(t(strings.photoLibrary.dataImportDirectorySelected, { name: selected.name }));
    } catch (cause) {
      if (!(cause instanceof DOMException && cause.name === "AbortError")) setError(t(strings.photoLibrary.dataImportUnsupportedDirectory));
    }
  };

  const runPreview = async () => {
    if (!directory) return;
    setBusy(true); setError(""); setNotice(""); setPrepared(null);
    const controller = new AbortController();
    try {
      const ready = await preparePackage(directory, libraryId, folderMappings, controller.signal, setProgress);
      setPrepared(ready);
      setNotice(t(strings.photoLibrary.dataImportPreviewReady));
    } catch {
      setError(t(strings.photoLibrary.dataImportPreviewFailed));
    } finally {
      setBusy(false); setProgress("");
    }
  };

  const canApply = Boolean(directory && prepared && prepared.summary.complete
    && prepared.summary.localVerified === prepared.summary.assets
    && prepared.mappingSignature === mappingSignature(folderMappings)
    && prepared.folderLabels.every((label) => Boolean(folderMappings[label]))
    && destinationFolderId && reviewPolicy && overridePolicy && !busy);

  const apply = async (resumeRun?: PhotoDataImportRun) => {
    if (!directory || !prepared || !canApply && !resumeRun) return;
    if (!resumeRun && (!reviewPolicy || !overridePolicy)) return;
    if (resumeRun && reselectedForRunId !== resumeRun.id) {
      setError(t(strings.photoLibrary.dataImportResumeReselectRequired));
      return;
    }
    const selectedReviewPolicy = reviewPolicy === "replace" ? "replace" : "preserve";
    const selectedOverridePolicy = overridePolicy === "replace" ? "replace" : "preserve";
    if (resumeRun && (prepared.package.fingerprint !== resumeRun.package_fingerprint
      || prepared.package.manifest.asset_count !== resumeRun.expected_asset_count
      || prepared.package.manifest.catalog_record_count !== resumeRun.expected_record_count
      || destinationFolderId !== resumeRun.destination_folder_id
      || prepared.mappingSignature !== mappingSignature(Object.fromEntries((resumeRun.folder_mappings ?? []).map((mapping) => [mapping.source_folder_label, mapping.destination_folder_id])))
      || prepared.summary.localVerified !== prepared.summary.assets)) {
      setError(t(strings.photoLibrary.dataImportResumePackageMismatch));
      return;
    }
    setBusy(true); setError(""); setNotice(""); setProgress(""); cancelRequested.current = false;
    let runId = resumeRun?.id ?? "";
    let leaseToken = "";
    try {
      const check = await readPhotoDataPackage(directory);
      if (check.fingerprint !== prepared.package.fingerprint) throw new Error(t(strings.photoLibrary.dataImportPackageChanged));
      const verifiedDigests = new Set<string>();
      const preflightAssets = await directory.getFileHandle(check.manifest.assets_file).then((handle) => handle.getFile());
      let verifiedCount = 0;
      const preflightCount = await scanPhotoDataPackageLines(preflightAssets, async (value, sequence) => {
        if (!packageAssetIsValid(value)) throw new Error(t(strings.photoLibrary.dataImportAssetInvalid, { sequence }));
        if (!applyFormats.has(value.format) || value.format !== value.format.toLowerCase()) throw new Error(t(strings.photoLibrary.dataImportFormatUnsupported, { format: value.format }));
        if (verifiedDigests.has(value.sha256)) throw new Error(t(strings.photoLibrary.dataImportDuplicateDigest, { sequence }));
        verifiedDigests.add(value.sha256);
        if (!(await verifyPhotoDataPackageAsset(directory, value))) throw new Error(t(strings.photoLibrary.dataImportOriginalUnavailable, { asset: value.asset_key }));
        verifiedCount += 1;
      });
      if (preflightCount !== check.manifest.asset_count || verifiedCount !== prepared.summary.assets) throw new Error(t(strings.photoLibrary.dataImportInventoryChanged));
      const preflightRecords = await directory.getFileHandle(check.manifest.catalog_records_file).then((handle) => handle.getFile());
      const preflightLabels = new Set<string>();
      const preflightRecordCount = await scanPhotoDataPackageLines(preflightRecords, (value, sequence) => {
        if (!packageRecordIsValid(value)) throw new Error(t(strings.photoLibrary.dataImportRecordInvalid, { sequence }));
        if (!validatePortableRecord(value)) throw new Error(t(strings.photoLibrary.dataImportRecordPayloadInvalid, { sequence, kind: value.kind }));
        if (!verifiedDigests.has(value.asset_key.slice("sha256:".length))) throw new Error(t(strings.photoLibrary.dataImportRecordMissingAsset, { sequence }));
        if (new TextEncoder().encode(JSON.stringify(value)).byteLength > 1 << 20) throw new Error(t(strings.photoLibrary.dataImportRecordTooLarge, { sequence }));
        if (value.kind === "location") preflightLabels.add(String(value.payload.folder_label));
      });
      if (preflightRecordCount !== check.manifest.catalog_record_count || (!resumeRun && [...preflightLabels].some((label) => !folderMappings[label]))) throw new Error(t(strings.photoLibrary.dataImportRelationshipsChanged));
      let lease;
      let requestedRunId = "";
      if (resumeRun) {
        lease = await photoLibraryClient.resumePhotoDataImportRun(libraryId, resumeRun.id);
      } else {
        requestedRunId = crypto.randomUUID();
        const created = await photoLibraryClient.createPhotoDataImportRun(libraryId, {
          run_id: requestedRunId,
          format_version: 2,
          package_fingerprint: prepared.package.fingerprint,
          destination_folder_id: destinationFolderId,
          expected_asset_count: prepared.summary.assets,
          expected_record_count: prepared.summary.recordCount,
          review_conflict_policy: selectedReviewPolicy,
          override_conflict_policy: selectedOverridePolicy,
          folder_mappings: prepared.folderLabels.map((source_folder_label) => ({ source_folder_label, destination_folder_id: folderMappings[source_folder_label] ?? "" })),
        });
        lease = created;
      }
      runId = lease.run.id; leaseToken = lease.lease_token; setActiveRunId(runId);
      if (!lease.lease_token || !lease.lease_expires_at || lease.run.format_version !== 2 || lease.run.library_id !== libraryId
        || lease.run.status !== "running"
        || (resumeRun ? lease.run.id !== resumeRun.id : lease.run.id !== requestedRunId)
        || lease.run.package_fingerprint !== prepared.package.fingerprint || lease.run.expected_asset_count !== prepared.summary.assets
        || lease.run.expected_record_count !== prepared.summary.recordCount || lease.run.destination_folder_id !== destinationFolderId
        || (!resumeRun && (lease.run.review_conflict_policy !== selectedReviewPolicy || lease.run.override_conflict_policy !== selectedOverridePolicy))) {
        throw new Error(t(strings.photoLibrary.dataImportServerRunMismatch));
      }

      const assetsFile = await directory.getFileHandle(prepared.package.manifest.assets_file).then((handle) => handle.getFile());
      let assetBatch: PhotoDataImportAssetManifestItem[] = [];
      let assetSequence = 0;
      const flushAssets = async () => {
        if (!assetBatch.length) return;
        const batch = assetBatch; assetBatch = [];
        const registered = await photoLibraryClient.registerPhotoDataImportAssets(libraryId, runId, leaseToken, prepared.package.fingerprint, batch);
        if (registered.items.length !== batch.length) throw new Error(t(strings.photoLibrary.dataImportPreviewResponseMismatch));
        for (let index = 0; index < batch.length; index += 1) {
          if (cancelRequested.current) throw new DOMException("Cancelled", "AbortError");
          const source = batch[index], item = registered.items[index];
          if (!source || !item || source.asset_sequence !== item.asset_sequence || source.asset_key !== item.asset_key || source.sha256 !== item.sha256 || source.size_bytes !== item.size_bytes || source.format.toLowerCase() !== item.format.toLowerCase()) {
            throw new Error(t(strings.photoLibrary.dataImportAssetCheckpointMismatch));
          }
          if (item.state === "pending") {
            const asset: PhotoDataPackageAsset = { asset_key: source.asset_key, sha256: source.sha256, size_bytes: source.size_bytes, format: source.format };
            const file = await photoPackageAssetFile(directory, asset);
            if (file.size !== asset.size_bytes || !(await verifyPhotoDataPackageAsset(directory, asset))) throw new Error(t(strings.photoLibrary.dataImportOriginalChanged, { asset: asset.asset_key }));
            const uploaded = await photoLibraryClient.uploadPhotoDataImportOriginal(libraryId, runId, source.asset_sequence, source.asset_key, prepared.package.fingerprint, leaseToken, file, file.name);
            if (!uploaded.asset.id || uploaded.asset.sha256 !== source.sha256 || uploaded.asset.size_bytes !== source.size_bytes) throw new Error(t(strings.photoLibrary.dataImportUploadMismatch, { asset: source.asset_key }));
          } else if (item.state === "already_present") {
            const linked = await photoLibraryClient.linkPhotoDataImportAsset(libraryId, runId, source.asset_sequence, leaseToken, prepared.package.fingerprint);
            if (linked.item.asset_sequence !== source.asset_sequence || linked.item.asset_key !== source.asset_key || linked.item.state !== "already_present" || !linked.item.destination_asset_id) {
              throw new Error(t(strings.photoLibrary.dataImportAssetLinkInvalid));
            }
          } else if (item.state !== "imported" && item.state !== "destination_conflict") {
            throw new Error(t(strings.photoLibrary.dataImportUnknownAssetState, { state: item.state }));
          }
          setProgress(t(strings.photoLibrary.dataImportOriginalProgress, { completed: source.asset_sequence, total: prepared.summary.assets }));
        }
      };
      await scanPhotoDataPackageLines(assetsFile, async (value) => {
        if (cancelRequested.current) throw new DOMException("Cancelled", "AbortError");
        if (!packageAssetIsValid(value)) throw new Error(t(strings.photoLibrary.dataImportAssetInvalid, { sequence: assetSequence + 1 }));
        if (!applyFormats.has(value.format) || value.format !== value.format.toLowerCase()) throw new Error(t(strings.photoLibrary.dataImportFormatUnsupported, { format: value.format }));
        assetSequence += 1;
        assetBatch.push({ asset_sequence: assetSequence, asset_key: value.asset_key, sha256: value.sha256, size_bytes: value.size_bytes, format: value.format.toLowerCase() });
        if (assetBatch.length === batchSize) await flushAssets();
      });
      await flushAssets();
      if (assetSequence !== prepared.summary.assets) throw new Error(t(strings.photoLibrary.dataImportInventoryChanged));

      const recordsFile = await directory.getFileHandle(prepared.package.manifest.catalog_records_file).then((handle) => handle.getFile());
      let recordBatch: PhotoDataImportRecordInput[] = [];
      let batchBytes = 0;
      let recordSequence = 0;
      const flushRecords = async () => {
        if (!recordBatch.length) return;
        const batch = recordBatch; recordBatch = []; batchBytes = 0;
        const response = await photoLibraryClient.applyPhotoDataImportRecords(libraryId, runId, leaseToken, prepared.package.fingerprint, batch);
        if (response.results.length !== batch.length) throw new Error(t(strings.photoLibrary.dataImportPreviewResponseMismatch));
        response.results.forEach((result, index) => {
          const source = batch[index];
          if (!source || result.record_sequence !== source.record_sequence || result.asset_key !== source.asset_key || result.kind !== source.kind || !result.outcome) {
            throw new Error(t(strings.photoLibrary.dataImportRecordOutcomeMismatch));
          }
        });
        setProgress(t(strings.photoLibrary.dataImportRelationshipProgress, { completed: batch[batch.length - 1]?.record_sequence ?? 0, total: prepared.summary.recordCount }));
      };
      await scanPhotoDataPackageLines(recordsFile, async (value, sequence) => {
        if (cancelRequested.current) throw new DOMException("Cancelled", "AbortError");
        if (!packageRecordIsValid(value)) throw new Error(t(strings.photoLibrary.dataImportRecordInvalid, { sequence }));
        if (!validatePortableRecord(value)) throw new Error(t(strings.photoLibrary.dataImportRecordPayloadInvalid, { sequence, kind: value.kind }));
        recordSequence = sequence;
        const record: PhotoDataImportRecordInput = { record_sequence: sequence, asset_key: value.asset_key, kind: value.kind, payload: value.payload };
        const bytes = new TextEncoder().encode(JSON.stringify(record)).byteLength + 128;
        if (recordBatch.length && (recordBatch.length >= batchSize || batchBytes + bytes > applyBatchByteLimit)) await flushRecords();
        recordBatch.push(record); batchBytes += bytes;
        if (recordBatch.length >= batchSize || batchBytes >= applyBatchByteLimit) await flushRecords();
      });
      await flushRecords();
      if (recordSequence !== prepared.summary.recordCount) throw new Error(t(strings.photoLibrary.dataImportRelationshipsChanged));
      if (cancellationRequested(cancelRequested)) throw new DOMException("Cancelled", "AbortError");
      await photoLibraryClient.finishPhotoDataImportRun(libraryId, runId, leaseToken);
      setNotice(t(strings.photoLibrary.dataImportApplied));
      await queryClient.invalidateQueries({ queryKey: importRunsKey(libraryId) });
    } catch (cause) {
      if (cause instanceof DOMException && cause.name === "AbortError") {
        if (runId) setNotice(t(strings.photoLibrary.dataImportCancelled));
      } else {
        setError(cause instanceof Error ? cause.message : t(strings.photoLibrary.dataImportStartFailed));
        if (runId) await queryClient.invalidateQueries({ queryKey: importRunsKey(libraryId) });
      }
    } finally {
      setBusy(false); setActiveRunId(""); setProgress("");
    }
  };

  const cancelRun = async (runId: string) => {
    setConfirmRunId(runId);
  };

  const confirmCancelRun = async (runId: string) => {
    setConfirmRunId("");
    cancelRequested.current = true;
    try {
      await photoLibraryClient.cancelPhotoDataImportRun(libraryId, runId);
      setNotice(t(strings.photoLibrary.dataImportCancelled));
      await queryClient.invalidateQueries({ queryKey: importRunsKey(libraryId) });
    } catch {
      setError(t(strings.photoLibrary.dataImportStartFailed));
    }
  };

  const inspectRun = async (runId: string) => {
    setError("");
    setSelectedRun(null);
    setInspectionPage(null);
    try {
      const { run } = await photoLibraryClient.getPhotoDataImportRun(libraryId, runId);
      setSelectedRun(run);
      const [assets, records] = await Promise.all([
        photoLibraryClient.listPhotoDataImportAssets(libraryId, runId, 0, 50),
        photoLibraryClient.listPhotoDataImportRecords(libraryId, runId, 0, 50),
      ]);
      setInspectionPage({ runId, assets: assets.items, records: records.items, afterAsset: assets.items.at(-1)?.asset_sequence ?? 0, afterRecord: records.items.at(-1)?.record_sequence ?? 0, hasMoreAssets: assets.items.length === 50, hasMoreRecords: records.items.length === 50 });
    } catch { setError(t(strings.photoLibrary.dataImportStartFailed)); }
  };

  const loadMoreInspection = async () => {
    if (!selectedRun || !inspectionPage || inspectionLoading || (!inspectionPage.hasMoreAssets && !inspectionPage.hasMoreRecords)) return;
    setInspectionLoading(true);
    try {
      const [assets, records] = await Promise.all([
        inspectionPage.hasMoreAssets ? photoLibraryClient.listPhotoDataImportAssets(libraryId, selectedRun.id, inspectionPage.afterAsset, 50) : Promise.resolve({ items: [] }),
        inspectionPage.hasMoreRecords ? photoLibraryClient.listPhotoDataImportRecords(libraryId, selectedRun.id, inspectionPage.afterRecord, 50) : Promise.resolve({ items: [] }),
      ]);
      setInspectionPage((current) => current?.runId === selectedRun.id ? {
        runId: current.runId,
        assets: [...current.assets, ...assets.items],
        records: [...current.records, ...records.items],
        afterAsset: assets.items.at(-1)?.asset_sequence ?? current.afterAsset,
        afterRecord: records.items.at(-1)?.record_sequence ?? current.afterRecord,
        hasMoreAssets: assets.items.length === 50,
        hasMoreRecords: records.items.length === 50,
      } : current);
    } catch { setError(t(strings.photoLibrary.dataImportStartFailed)); }
    finally { setInspectionLoading(false); }
  };

  const loadPackageForResume = async (run: PhotoDataImportRun) => {
    setReselectedForRunId("");
    setSelectedRun(run); setError(""); setNotice("");
    try {
      const selected = await choosePhotoDirectory();
      if (!selected) throw new Error(t(strings.photoLibrary.dataImportUnsupportedDirectory));
      const detailedRun = (await photoLibraryClient.getPhotoDataImportRun(libraryId, run.id)).run;
      if (detailedRun.status !== "running" || detailedRun.id !== run.id) throw new Error(t(strings.photoLibrary.dataImportResumePackageMismatch));
      const mappings = Object.fromEntries((detailedRun.folder_mappings ?? []).map((mapping) => [mapping.source_folder_label, mapping.destination_folder_id]));
      setDirectory(selected);
      setSelectedRun(detailedRun);
      setDestinationFolderId(detailedRun.destination_folder_id);
      setFolderMappings(mappings);
      setInspectionPage(null);
      const packageData = await readPhotoDataPackage(selected);
      if (packageData.fingerprint !== detailedRun.package_fingerprint || packageData.manifest.asset_count !== detailedRun.expected_asset_count || packageData.manifest.catalog_record_count !== detailedRun.expected_record_count) {
        setPrepared(null);
        throw new Error(t(strings.photoLibrary.dataImportPackageRunMismatch));
      }
      const ready = await preparePackage(selected, libraryId, mappings, new AbortController().signal, setProgress);
      const packageLabels = new Set(ready.folderLabels);
      const savedLabels = new Set(Object.keys(mappings));
      if (ready.package.fingerprint !== detailedRun.package_fingerprint || ready.summary.localVerified !== ready.summary.assets
        || packageLabels.size !== savedLabels.size || [...packageLabels].some((label) => !savedLabels.has(label))) {
        setPrepared(null);
        throw new Error(t(strings.photoLibrary.dataImportResumeOriginalsInvalid));
      }
      setPrepared(ready);
      setReselectedForRunId(detailedRun.id);
      setReviewPolicy(detailedRun.review_conflict_policy);
      setOverridePolicy(detailedRun.override_conflict_policy);
      setNotice(t(strings.photoLibrary.dataImportPreviewReady));
    } catch (cause) {
      if (!(cause instanceof DOMException && cause.name === "AbortError")) setError(t(strings.photoLibrary.dataImportResumeFailed));
    } finally { setProgress(""); }
  };

  return (
    <section className="flex w-full flex-col gap-3 rounded-control border border-app-border p-3" aria-labelledby="photo-data-import-heading">
      <h3 id="photo-data-import-heading" className="text-sm font-semibold text-app-foreground">{t(strings.photoLibrary.dataImportTitle)}</h3>
      <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.dataImportHelp)}</p>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="secondary" onClick={() => void chooseDirectory()} disabled={busy || !libraryId}>{t(strings.photoLibrary.dataImportChooseFolder)}</Button>
        <Button size="sm" onClick={() => void runPreview()} disabled={busy || !directory}>{busy ? t(strings.photoLibrary.dataImportValidating) : t(strings.photoLibrary.dataImportPreview)}</Button>
      </div>
      {directory && <p className="break-all text-xs text-app-muted-foreground">{directory.name}</p>}
      {progress && <p className="text-xs text-app-muted-foreground" role="status">{progress}</p>}
      {activeRunId && <Button size="sm" variant="secondary" disabled={!busy} onClick={() => void cancelRun(activeRunId)}>{t(strings.photoLibrary.dataImportCancelRun)}</Button>}
      {error && <p role="alert" className="text-xs text-app-danger">{error}</p>}
      {notice && <p role="status" className="text-xs text-app-muted-foreground">{notice}</p>}
      <AlertDialog open={Boolean(confirmRunId)} title={t(strings.photoLibrary.dataImportCancelConfirm)} description="Choose whether to continue." destructive confirmLabel={t(strings.photoLibrary.dataImportCancelRun)} onConfirm={() => { if (confirmRunId) void confirmCancelRun(confirmRunId); }} onCancel={() => setConfirmRunId("")} />

      {prepared && (
        <div className="flex flex-col gap-3 rounded-control bg-app-surface-muted p-3">
          <h4 className="text-sm font-semibold text-app-foreground">{t(strings.photoLibrary.dataImportSummary)}</h4>
          <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.dataImportFormatVersion)} · {prepared.package.manifest.run_id} · {prepared.package.fingerprint}</p>
          <dl className="grid grid-cols-2 gap-2 text-xs sm:grid-cols-3">
            <div><dt className="text-app-muted-foreground">{t(strings.photoLibrary.dataImportAssetSummary)}</dt><dd className="font-medium">{prepared.summary.assets}</dd></div>
            <div><dt className="text-app-muted-foreground">{t(strings.photoLibrary.dataImportVerifiedSummary)}</dt><dd className="font-medium">{prepared.summary.localVerified}</dd></div>
            <div><dt className="text-app-muted-foreground">{t(strings.photoLibrary.dataImportRecordSummary)}</dt><dd className="font-medium">{prepared.summary.recordCount}</dd></div>
            <div><dt className="text-app-muted-foreground">{t(strings.photoLibrary.dataImportReferenceSummary)}</dt><dd className="font-medium">{prepared.summary.referenceCount}</dd></div>
          </dl>
          <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.dataImportAssetOutcomes)}: {Object.entries(prepared.summary.assetOutcomes).map(([key, value]) => `${key} ${value}`).join(" · ") || t(strings.photoLibrary.dataImportNone)}</p>
          <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.dataImportRelationshipOutcomes)}: {Object.entries(prepared.summary.relationshipOutcomes).map(([key, value]) => `${key} ${value}`).join(" · ") || t(strings.photoLibrary.dataImportNone)}</p>
          {Object.keys(prepared.summary.unsupportedKinds).length > 0 && <p className="text-xs text-app-danger">{t(strings.photoLibrary.dataImportUnsupportedEvidence)} ({Object.entries(prepared.summary.unsupportedKinds).map(([key, value]) => `${key} ${value}`).join(" · ")})</p>}
          <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.dataImportConfigurationConflicts)}: {Object.entries(prepared.summary.configurationOutcomes).map(([key, value]) => `${key} ${value}`).join(" · ") || t(strings.photoLibrary.dataImportNone)}. {t(strings.photoLibrary.dataImportConfigurationPreviewOnly)}</p>
          <label className="flex flex-col gap-1 text-xs text-app-foreground">
            {t(strings.photoLibrary.dataImportDestinationFolder)}
            <SelectControl className="rounded-control border border-app-border bg-app-surface px-2 py-1" value={destinationFolderId} onChange={(event) => setDestinationFolderId(event.target.value)}>
              <option value="">{t(strings.photoLibrary.dataImportChooseActiveFolder)}</option>
              {folders.map((folder) => <option key={folder.id} value={folder.id}>{folder.label}</option>)}
            </SelectControl>
          </label>
          {prepared.folderLabels.length > 0 && <fieldset className="flex flex-col gap-2">
            <legend className="text-xs font-medium text-app-foreground">{t(strings.photoLibrary.dataImportMapFolder)}</legend>
            {selectedRun?.status === "running" && selectedRun.package_fingerprint === prepared.package.fingerprint && <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.dataImportPinnedMappings)}</p>}
            {prepared.folderLabels.map((label) => (
              <label key={label} className="flex flex-wrap items-center gap-2 text-xs text-app-foreground">
                <span className="min-w-40">{label}</span>
                <SelectControl className="min-w-48 rounded-control border border-app-border bg-app-surface px-2 py-1" value={folderMappings[label] ?? ""} disabled={Boolean(reselectedForRunId && selectedRun?.id === reselectedForRunId && selectedRun.package_fingerprint === prepared.package.fingerprint)} onChange={(event) => setFolderMappings((current) => ({ ...current, [label]: event.target.value }))}>
                  <option value="">{t(strings.photoLibrary.dataImportChooseDestination)}</option>
                  {folders.map((folder) => <option key={folder.id} value={folder.id}>{folder.label}</option>)}
                </SelectControl>
              </label>
            ))}
          </fieldset>}
          {prepared.mappingSignature !== mappingSignature(folderMappings) && <p className="text-xs text-app-warning">{t(strings.photoLibrary.dataImportNotReady)}</p>}
          <div className="grid gap-2 sm:grid-cols-2">
            <label className="flex flex-col gap-1 text-xs text-app-foreground">{t(strings.photoLibrary.dataImportReviewPolicy)}
              <SelectControl className="rounded-control border border-app-border bg-app-surface px-2 py-1" value={reviewPolicy} onChange={(event) => {
                if (event.target.value === "" || event.target.value === "preserve" || event.target.value === "replace") setReviewPolicy(event.target.value);
              }}>
                <option value="">{t(strings.photoLibrary.dataImportChooseConflictPolicy)}</option><option value="preserve">{t(strings.photoLibrary.dataImportPreserveReviews)}</option><option value="replace">{t(strings.photoLibrary.dataImportReplaceReviews)}</option>
              </SelectControl>
            </label>
            <label className="flex flex-col gap-1 text-xs text-app-foreground">{t(strings.photoLibrary.dataImportOverridePolicy)}
              <SelectControl className="rounded-control border border-app-border bg-app-surface px-2 py-1" value={overridePolicy} onChange={(event) => {
                if (event.target.value === "" || event.target.value === "preserve" || event.target.value === "replace") setOverridePolicy(event.target.value);
              }}>
                <option value="">{t(strings.photoLibrary.dataImportChooseConflictPolicy)}</option><option value="preserve">{t(strings.photoLibrary.dataImportPreserveOverrides)}</option><option value="replace">{t(strings.photoLibrary.dataImportReplaceOverrides)}</option>
              </SelectControl>
            </label>
          </div>
          {prepared.summary.localUnavailable > 0 && <p className="text-xs text-app-danger">{t(strings.photoLibrary.dataImportUnavailableOriginals, { count: prepared.summary.localUnavailable })}</p>}
          <Button onClick={() => void apply()} disabled={!canApply}>{t(strings.photoLibrary.dataImportApply)}</Button>
        </div>
      )}

      <div className="flex flex-col gap-2 border-t border-app-border pt-3">
        <h4 className="text-sm font-semibold text-app-foreground">{t(strings.photoLibrary.dataImportRunStatus)}</h4>
        {runsQuery.isLoading && <p role="status" className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.loading)}</p>}
        {runsQuery.isError && <p role="alert" className="text-xs text-app-danger">{t(strings.photoLibrary.dataImportStartFailed)}</p>}
        {!runsQuery.isLoading && runs.length === 0 && <p className="text-xs text-app-muted-foreground">{t(strings.photoLibrary.dataImportNoRuns)}</p>}
        {runs.map((run) => (
          <div key={run.id} className="flex flex-wrap items-center justify-between gap-2 rounded-control border border-app-border p-2">
            <div className="min-w-0 text-xs"><p>{displayRunStatus(run.status)} · {run.processed_asset_count}/{run.expected_asset_count} {t(strings.photoLibrary.dataImportAssetSummary).toLowerCase()} · {run.processed_record_count}/{run.expected_record_count} {t(strings.photoLibrary.dataImportRecordSummary).toLowerCase()}</p><p className="break-all text-app-muted-foreground">{run.id} · {run.package_fingerprint}</p></div>
            <div className="flex flex-wrap gap-2">
              <Button size="sm" variant="secondary" disabled={busy} onClick={() => void inspectRun(run.id)}>{t(strings.photoLibrary.dataImportInspect)}</Button>
              {run.status === "running" && <Button size="sm" variant="secondary" disabled={busy} onClick={() => void loadPackageForResume(run)}>{t(strings.photoLibrary.dataImportSelectFolder)}</Button>}
              {run.status === "running" && <Button size="sm" variant="secondary" disabled={busy} onClick={() => void cancelRun(run.id)}>{t(strings.photoLibrary.dataImportCancelRun)}</Button>}
            </div>
          </div>
        ))}
        {runsQuery.hasNextPage && <Button size="sm" variant="secondary" disabled={runsQuery.isFetchingNextPage} onClick={() => void runsQuery.fetchNextPage()}>{t(runsQuery.isFetchingNextPage ? strings.library.loadingMore : strings.library.loadMore)}</Button>}
        {selectedRun && <div className="rounded-control bg-app-surface-muted p-2 text-xs">
          <p>{displayRunStatus(selectedRun.status)} · {selectedRun.expected_asset_count} {t(strings.photoLibrary.dataImportAssetSummary).toLowerCase()} · {selectedRun.expected_record_count} {t(strings.photoLibrary.dataImportRecordSummary).toLowerCase()} · {selectedRun.destination_folder_id}</p>
          <p className="break-all">{t(strings.photoLibrary.dataImportRunId)}: {selectedRun.id}</p>
          {inspectionPage && <div className="mt-2 grid gap-2 sm:grid-cols-2">
            <div><p className="font-medium">{t(strings.photoLibrary.dataImportAssetCheckpoints, { count: inspectionPage.assets.length })}</p>{inspectionPage.assets.map((item) => <p key={item.asset_sequence} className="break-all">{t(strings.photoLibrary.dataImportAssetCheckpointRow, { sequence: item.asset_sequence, state: item.state, asset: `${item.asset_key.slice(0, 24)}…`, outcome: item.outcome_code ?? "" })}</p>)}</div>
            <div><p className="font-medium">{t(strings.photoLibrary.dataImportRecordCheckpoints, { count: inspectionPage.records.length })}</p>{inspectionPage.records.map((item) => <p key={item.record_sequence}>{t(strings.photoLibrary.dataImportRecordCheckpointRow, { sequence: item.record_sequence, kind: item.kind, outcome: item.outcome, failure: item.failure_code ?? "" })}</p>)}</div>
          </div>}
          {inspectionPage && (inspectionPage.hasMoreAssets || inspectionPage.hasMoreRecords) && <Button size="sm" variant="secondary" className="mt-2" disabled={inspectionLoading} onClick={() => void loadMoreInspection()}>{t(inspectionLoading ? strings.library.loadingMore : strings.photoLibrary.dataImportLoadMoreCheckpoints)}</Button>}
          {prepared && prepared.package.fingerprint === selectedRun.package_fingerprint && selectedRun.status === "running" && <Button size="sm" className="mt-2" onClick={() => void apply(selectedRun)} disabled={busy || reselectedForRunId !== selectedRun.id || prepared.summary.localVerified !== prepared.summary.assets}>{t(strings.photoLibrary.dataImportResume)}</Button>}
        </div>}
      </div>
    </section>
  );
}
