import { StoreReviewPanel } from "./StoreReviewPanel";
import { StorePackage } from "./StorePackage";
import { usePackageReport } from "./usePackageReport";
import { DeviceChecks } from "./DeviceCheck";
import type { StoreReview, StoreScope } from "./storeReview";

export function Submission({
  scope,
  review,
  ipa,
}: {
  ipa?: { version: string; sha256: string };
  scope: StoreScope;
  review: StoreReview;
}) {
  const { query } = usePackageReport(
    scope.app,
    "win",
    undefined,
    scope.shop === "win",
  );
  const archive =
    scope.shop === "win" &&
    query.data?.status === "local_only" &&
    !query.isError &&
    query.data.app === scope.app &&
    query.data.shop === "win"
      ? query.data
      : scope.shop === "ios"
        ? ipa
        : undefined;
  function jump(id: string) {
    const section = document.getElementById(id);
    if (section instanceof HTMLDetailsElement) section.open = true;
    section?.focus({ preventScroll: true });
    section?.scrollIntoView?.({ block: "center" });
  }
  return (
    <>
      <StoreReviewPanel
        scope={scope}
        review={review}
        onPackage={() => jump("desktop-package")}
        archive={archive}
        onCheck={() => jump("device-checks")}
      />
      {scope.shop === "win" && (
        <StorePackage
          app={scope.app}
          shop="win"
          onReview={() => jump("store-title")}
        />
      )}
      <DeviceChecks
        {...scope}
        version={review.latest?.version ?? archive?.version}
        digest={review.latest?.digest ?? archive?.sha256}
        publicRelease={review.latest?.stage === "released"}
      />
    </>
  );
}
