import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { useQuery } from "@tanstack/react-query";
import { Link, Navigate, useParams, useSearchParams } from "react-router-dom";
import { reviewApi } from "../api/review";
import { selectors } from "../consts/selectors";

// Older reminders point to the owner ledger. Resolve by ID only. A title match
// could attach a verdict to a different piece with the same name.
export function ReviewLink() {
  const { t } = useTranslation();
  const labels = strings.reviewLink;
  const { id } = useParams();
  const [params] = useSearchParams();
  const item = id || params.get("deliverable_id") || params.get("id") || "";
  const version = params.get("version") || undefined;
  const binding = useQuery({
    queryKey: ["review", "piece", item, version],
    enabled: Boolean(item),
    queryFn: () => reviewApi.piece(item, version),
    retry: false,
  });
  if (!item) {
    const filters = new URLSearchParams(params);
    if (!filters.has("status")) filters.set("status", "review");
    return <Navigate replace to={"/?" + filters.toString()} />;
  }
  const fallback = new URLSearchParams({ deliverable_id: item });
  if (version) fallback.set("version", version);
  const original = "/classic/review?" + fallback.toString();
  if (binding.isError)
    return (
      <main className="page">
        <h1>{t(labels.title)}</h1>
        <p role="alert">{binding.error.message}</p>
        <Link className="primary" to={original}>
          {t(labels.open)}
        </Link>
        <button
          data-testid={selectors.studio.reviewRetry}
          onClick={() => void binding.refetch()}
        >
          {t(labels.retry)}
        </button>
      </main>
    );
  if (!binding.data) return <p role="status">{t(labels.loading)}</p>;
  return (
    <Navigate
      replace
      to={
        "/pieces/" +
        encodeURIComponent(binding.data.pieceId) +
        "/write?deliverable_id=" +
        encodeURIComponent(item) +
        "&version=" +
        encodeURIComponent(binding.data.version)
      }
    />
  );
}
