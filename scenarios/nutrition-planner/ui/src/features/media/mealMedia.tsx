import { useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { getProxyInfo } from "@vrooli/api-base";
import { ArtworkAppearance, ArtworkKind } from "@vrooli/proto-types/nutrition-planner/v1/artwork/artwork_pb";
import { Leaf } from "lucide-react";
import { activeArtworkKey, artworkImageUrl, listActiveArtwork } from "../../api/artwork";
import { useTheme } from "../../theme/ThemeProvider";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { mealMediaInventory, selectMealMedia, type Appearance, type MealMediaRecord } from "./mealMediaInventory";
import "./mealMedia.css";

type MealMediaFrameProps = {
  workspaceId?: string;
  recipeId?: string;
  recipeRevision?: number;
  label: string;
  appearance?: Appearance;
  className: string;
  fallbackText: string;
  fallbackContent?: ReactNode;
  decorative?: boolean;
  showOnlyWhenAvailable?: boolean;
  thumbnailOnly?: boolean;
  priority?: boolean;
  preferScene?: boolean;
  records?: readonly MealMediaRecord[];
};

export function MealMediaFrame({ workspaceId = "", recipeId, recipeRevision, label, appearance, className, fallbackText, fallbackContent, decorative, showOnlyWhenAvailable, thumbnailOnly, priority, preferScene, records = mealMediaInventory }: MealMediaFrameProps) {
  const { resolved } = useTheme();
  const { t } = useTranslation();
  const activeAppearance = appearance ?? (resolved === "dark" ? "evening" : "light");
  const [failedSources, setFailedSources] = useState<ReadonlySet<string>>(() => new Set());
  const basePath = getProxyInfo()?.primary.path?.replace(/\/$/, "") ?? "";
  const curatedFailed = (item: MealMediaRecord) => failedSources.has(`${basePath}${thumbnailOnly ? item.thumbnail?.src ?? item.src : item.src}`);
  const approvedLocal = recipeId && recipeRevision ? selectMealMedia(records, recipeId, recipeRevision, activeAppearance, preferScene) : undefined;
  const record = approvedLocal && recipeId && recipeRevision && curatedFailed(approvedLocal)
    ? selectMealMedia(records.filter((item) => !curatedFailed(item)), recipeId, recipeRevision, activeAppearance, preferScene)
    : approvedLocal;
  const activeArtwork = useQuery({
    queryKey: activeArtworkKey(workspaceId),
    queryFn: () => listActiveArtwork(workspaceId),
    enabled: Boolean(workspaceId && recipeId && recipeRevision),
    staleTime: 30_000,
    retry: false,
  });
  const artworkAppearance = activeAppearance === "evening" ? ArtworkAppearance.EVENING : ArtworkAppearance.LIGHT;
  const compatible = activeArtwork.data?.filter((asset) => asset.target?.recipeId === recipeId &&
    Number(asset.target?.recipeRevision) === recipeRevision && asset.target?.appearance === artworkAppearance &&
    (asset.target.kind === ArtworkKind.MEAL || (preferScene && asset.target.kind === ArtworkKind.SCENE)));
  const generated = compatible?.filter((asset) => !failedSources.has(artworkImageUrl(workspaceId, asset.id)));
  const selected = (preferScene ? generated?.find((asset) => asset.target?.kind === ArtworkKind.SCENE) : undefined)
    ?? generated?.find((asset) => asset.target?.kind === ArtworkKind.MEAL);
  const curated = record && (thumbnailOnly ? record.thumbnail ?? record : record);
  const curatedSource = curated && `${basePath}${curated.src}`;
  const rendition = selected ?? curated;
  const source = selected ? artworkImageUrl(workspaceId, selected.id) : curatedSource;
  const showImage = rendition && source && !failedSources.has(source);
  if (showOnlyWhenAvailable && !compatible?.length && !approvedLocal) return null;

  const caption = selected || record?.source.generated ? t(strings.media.servingInspiration) : undefined;
  const small = selected || thumbnailOnly ? undefined : record?.thumbnail;
  const srcSet = small?.width && rendition?.width ? `${basePath}${small.src} ${small.width}w, ${source} ${rendition.width}w` : undefined;
  return <div className={`meal-media-frame ${className}${showImage ? " has-eligible-media" : ""}`} role={decorative ? undefined : "img"} aria-hidden={decorative || undefined} aria-label={decorative ? undefined : showImage ? [label, caption].filter(Boolean).join(" · ") : fallbackText}>
    {showImage ? <img
      src={source}
      srcSet={srcSet}
      sizes={srcSet ? "(max-width: 767px) 100vw, 50vw" : undefined}
      width={rendition.width}
      height={rendition.height}
      loading={priority ? "eager" : "lazy"}
      decoding="async"
      alt=""
      style={selected || !record ? undefined : { objectPosition: `${record.crop.focalPoint.x * 100}% ${record.crop.focalPoint.y * 100}%` }}
      onError={() => setFailedSources((previous) => new Set([...previous, source]))}
    /> : fallbackContent ?? <><Leaf aria-hidden="true" />{!decorative && <span>{fallbackText}</span>}</>}
    {showImage && caption && !decorative && <span className="meal-media-caption">{caption}</span>}
  </div>;
}
