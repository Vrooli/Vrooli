import { routeKey } from "./labels";
import { useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { create } from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import {
  ExposureSchema,
  LeaseStatus,
  type Exposure,
  type Lease,
} from "@vrooli/proto-types/tunnel-manager/v1/exposure/exposure_pb";
import type { RouteClassification } from "@vrooli/proto-types/tunnel-manager/v1/probes/probes_pb";
import { strings } from "../../consts/strings";
import { formatDate } from "../../i18n/format";
import { useTranslation } from "../../i18n";
import { exposureClient } from "../../api/exposure";
import { probesClient } from "../../api/probes";
import { configClient } from "../../api/config";
import { useEscapeKey } from "../../hooks/useEscapeKey";
import { routesClient } from "../../api/routes";
const EXPOSURES_QUERY_KEY = ["exposures"] as const;
const CLASSIFY_QUERY_KEY = ["exposure-classify"] as const;
export function classificationFor(
  exposure: Exposure,
  classifications: RouteClassification[],
): RouteClassification | undefined {
  const keys = new Set([routeKey(exposure.subdomain), routeKey(exposure.scenario)]);
  return classifications.find((cls) => keys.has(routeKey(cls.subdomain)));
}

function latestExpiredLeases(leases: Lease[]): Lease[] {
  const latestByScenario = new Map<string, Lease>();
  for (const lease of leases) {
    const current = latestByScenario.get(lease.scenario);
    if (
      !current ||
      (lease.createdAt &&
        (!current.createdAt || timestampDate(lease.createdAt) > timestampDate(current.createdAt)))
    ) {
      latestByScenario.set(lease.scenario, lease);
    }
  }
  return [...latestByScenario.values()].sort((a, b) => a.scenario.localeCompare(b.scenario));
}

// One selection spans the inventory, deep links, and confirmation dialogs.
// Mutations refresh the same query snapshots used by every view.
export function useExposureAdmin() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const [scenario, setScenario] = useState(() => searchParams.get("scenario") ?? "");
  const [duration, setDuration] = useState("604800");
  const [customHours, setCustomHours] = useState("24");
  const [reviewOpen, setReviewOpen] = useState(false);
  const [policyAcknowledged, setPolicyAcknowledged] = useState(false);
  const [revokeLeaseId, setRevokeLeaseId] = useState<string | null>(null);
  const [selectedExposure, setSelectedExposure] = useState<Exposure | null>(null);
  const [selectedExpiredLease, setSelectedExpiredLease] = useState<Lease | null>(null);
  const [verificationRequested, setVerificationRequested] = useState(false);
  const [exposeResult, setExposeResult] = useState<{
    scenario: string;
    publicUrl: string;
    localPort: number;
    expiresAt?: Date;
    portAssigned: boolean;
  } | null>(null);
  const [reconcileResult, setReconcileResult] = useState<{
    leasesReaped: number;
  } | null>(null);
  const [leaseNotice, setLeaseNotice] = useState<{
    kind: "extend" | "revoke";
    when?: string;
    state?: string;
  } | null>(null);
  const reviewRef = useRef<HTMLElement>(null);
  const detailFocusRef = useRef<HTMLButtonElement>(null);
  const revokeFocusRef = useRef<HTMLButtonElement>(null);

  const modalOpen =
    reviewOpen || Boolean(selectedExposure) || Boolean(selectedExpiredLease) || Boolean(revokeLeaseId);

  useEscapeKey(modalOpen, () => {
    if (revokeLeaseId) {
      setRevokeLeaseId(null);
    } else if (reviewOpen) {
      setReviewOpen(false);
    } else {
      setSelectedExposure(null);
      setSelectedExpiredLease(null);
    }
  });

  useEffect(() => {
    if (!modalOpen) return undefined;
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.body.style.overflow = previousOverflow;
    };
  }, [modalOpen]);

  useEffect(() => {
    if (revokeLeaseId) revokeFocusRef.current?.focus({ preventScroll: true });
    else if (reviewOpen)
      reviewRef.current?.querySelector<HTMLInputElement>('input[type="checkbox"]')?.focus({ preventScroll: true });
    else if (selectedExposure || selectedExpiredLease) detailFocusRef.current?.focus({ preventScroll: true });
  }, [reviewOpen, revokeLeaseId, selectedExposure, selectedExpiredLease]);

  const exposuresQuery = useQuery({
    queryKey: EXPOSURES_QUERY_KEY,
    queryFn: () => exposureClient.listExposures({}),
  });
  const expiredLeasesQuery = useQuery({
    queryKey: ["expired-leases"],
    queryFn: () => exposureClient.listLeases({ status: LeaseStatus.EXPIRED }),
  });

  const classifyQuery = useQuery({
    queryKey: CLASSIFY_QUERY_KEY,
    queryFn: () => probesClient.classify({}),
  });
  const routesQuery = useQuery({
    queryKey: ["routes"],
    queryFn: () => routesClient.listRoutes({}),
  });
  const accessQuery = useQuery({
    queryKey: ["access-status"],
    queryFn: () => configClient.getAccessStatus({}),
  });
  const detailProbesQuery = useQuery({
    queryKey: ["exposure-detail-probes", selectedExposure?.subdomain],
    queryFn: () => probesClient.listProbes({ subdomain: selectedExposure?.subdomain ?? "", limit: 8 }),
    enabled: Boolean(selectedExposure),
  });
  const runDetailProbesMutation = useMutation({
    mutationFn: () => probesClient.runProbes({}),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["exposure-detail-probes"] });
      void queryClient.invalidateQueries({ queryKey: CLASSIFY_QUERY_KEY });
    },
  });

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: EXPOSURES_QUERY_KEY });
    void queryClient.invalidateQueries({ queryKey: CLASSIFY_QUERY_KEY });
    void queryClient.invalidateQueries({ queryKey: ["expired-leases"] });
    void queryClient.invalidateQueries({ queryKey: ["access-history"] });
    void queryClient.invalidateQueries({ queryKey: ["remote-inventory"] });
  };

  const exposeMutation = useMutation({
    mutationFn: (request: { scenario: string; ttlSeconds: bigint }) => exposureClient.expose(request),
    onSuccess: (response, request) => {
      setExposeResult({
        scenario: request.scenario,
        publicUrl: response.publicUrl,
        localPort: response.localPort,
        expiresAt: response.lease?.expiresAt ? timestampDate(response.lease.expiresAt) : undefined,
        portAssigned: response.portAssigned,
      });
      setVerificationRequested(false);
      setScenario("");
      setReviewOpen(false);
      invalidate();
      void queryClient.invalidateQueries({ queryKey: ["routes"] });
      void queryClient.invalidateQueries({ queryKey: ["access-status"] });
    },
  });

  const extendMutation = useMutation({
    mutationFn: (leaseId: string) => exposureClient.extendLease({ leaseId }),
    onSuccess: (response) => {
      setLeaseNotice({
        kind: "extend",
        when: response.lease?.expiresAt
          ? formatDate(timestampDate(response.lease.expiresAt), { dateStyle: "medium", timeStyle: "short" })
          : t(strings.common.never),
      });
      if (response.lease) {
        const updatedLease = response.lease;
        setSelectedExposure((current) =>
          current && current.lease?.id === updatedLease.id
            ? create(ExposureSchema, {
                scenario: current.scenario,
                subdomain: current.subdomain,
                publicUrl: current.publicUrl,
                localPort: current.localPort,
                tier: current.tier,
                enabled: current.enabled,
                lease: updatedLease,
              })
            : current,
        );
      }
      invalidate();
    },
  });

  const reconcileMutation = useMutation({
    mutationFn: () => exposureClient.reconcile({}),
    onSuccess: (resp) => {
      setReconcileResult({
        leasesReaped: resp.leasesReaped,
      });
      invalidate();
    },
  });

  const revokeMutation = useMutation({
    mutationFn: (leaseId: string) => exposureClient.revokeLease({ leaseId }),
    onSuccess: (response) => {
      setLeaseNotice({
        kind: "revoke",
        state: response.retracted ? t(strings.config.publicExposureOff) : t(strings.exposure.tier.core),
      });
      if (response.retracted) setSelectedExposure((current) => (current?.lease ? null : current));
      invalidate();
    },
  });

  const actionError =
    extendMutation.error ?? revokeMutation.error ?? reconcileMutation.error ?? runDetailProbesMutation.error;
  const exposures = useMemo(() => exposuresQuery.data?.exposures ?? [], [exposuresQuery.data?.exposures]);
  const expiredLeases = latestExpiredLeases(expiredLeasesQuery.data?.leases ?? []);
  const classifications = classifyQuery.data?.classifications ?? [];
  const routes = useMemo(() => routesQuery.data?.routes ?? [], [routesQuery.data?.routes]);
  const selectedRoute = routes.find((route) => route.scenario === scenario.trim());
  const selectedExpiredRoute = selectedExpiredLease
    ? routes.find((route) => route.scenario === selectedExpiredLease.scenario)
    : undefined;
  const routeCatalogReady = routesQuery.isSuccess && routes.length > 0;
  const accessStatus = accessQuery.data?.status;
  const exposureLoading =
    exposuresQuery.isLoading ||
    expiredLeasesQuery.isLoading ||
    classifyQuery.isLoading ||
    routesQuery.isLoading ||
    accessQuery.isLoading;
  const exposureError =
    exposuresQuery.error ||
    expiredLeasesQuery.error ||
    classifyQuery.error ||
    routesQuery.error ||
    accessQuery.error;
  const experienceState = exposureLoading
    ? "loading"
    : exposureError && exposures.length === 0
      ? "error"
      : exposures.length === 0
        ? "empty"
        : exposureError
          ? "partial"
          : "ready";
  useEffect(() => {
    if (!searchParams.get("scenario") || exposuresQuery.isLoading) return;
    const requestedScenario = searchParams.get("scenario")?.trim() ?? "";
    const existingExposure = exposures.find(
      (exposure) => routeKey(exposure.scenario) === routeKey(requestedScenario),
    );
    if (existingExposure) {
      setSelectedExposure(existingExposure);
      setScenario("");
      setSearchParams(
        (params) => {
          params.delete("scenario");
          return params;
        },
        { replace: true },
      );
    }
  }, [exposures, exposuresQuery.isLoading, searchParams, setSearchParams]);

  function openReview(name: string) {
    setScenario(name);
    setSelectedExpiredLease(null);
    setPolicyAcknowledged(false);
    exposeMutation.reset();
    setReviewOpen(true);
  }

  return {
    experienceState,
    exposures,
    classifications,
    reviewOpen,
    revokeLeaseId,
    setRevokeLeaseId,
    revokeFocusRef,
    revokeMutation,
    exposureReview: {
      scenario,
      selectedRoute,
      reviewRef,
      setReviewOpen,
      accessStatus,
      policyAcknowledged,
      setPolicyAcknowledged,
      exposeMutation,
      duration,
      setDuration,
      customHours,
      setCustomHours,
    },
    exposureDetails: {
      selectedExposure,
      setSelectedExposure,
      selectedExpiredLease,
      setSelectedExpiredLease,
      selectedExpiredRoute,
      routes,
      accessStatus,
      classifications,
      detailFocusRef,
      actionError,
      leaseNotice,
      extendMutation,
      revokeMutation,
      setRevokeLeaseId,
      runDetailProbesMutation,
      detailProbesQuery,
      openReview,
    },
    exposureInventory: {
      exposures,
      exposuresQuery,
      routes,
      accessStatus,
      classifications,
      classifyQuery,
      reconcileMutation,
      reconcileResult,
      actionError,
      leaseNotice,
      setSelectedExposure,
      setRevokeLeaseId,
      extendMutation,
      revokeMutation,
    },
    exposureResult: {
      exposeResult,
      verificationRequested,
      setVerificationRequested,
      routes,
      classifications,
      accessStatus,
      accessQuery,
      routesQuery,
      classifyQuery,
    },
    exposureRequest: {
      scenario,
      setScenario,
      routes,
      routesQuery,
      routeCatalogReady,
      selectedRoute,
      exposeMutation,
      expiredLeases,
      setSelectedExpiredLease,
      openReview,
    },
  };
}
export type ExposureAdmin = ReturnType<typeof useExposureAdmin>;
