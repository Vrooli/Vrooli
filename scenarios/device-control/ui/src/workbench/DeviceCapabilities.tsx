import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSearchParams } from "react-router-dom";
import { Layers, Plus } from "lucide-react";

import {
  activatePack,
  deactivatePack,
  getPack,
  listPacks,
  packKeys,
  verifyPack,
  type VerifyReport,
} from "../api/packs";
import { Failure, Loading, Sheet } from "../components/Feedback";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { DeviceTypeSetup } from "../devices/DeviceTypeSetup";

export function DeviceCapabilities() {
  const { t } = useTranslation();
  const query = useQueryClient();
  const [params, setParams] = useSearchParams();
  const [creating, setCreating] = useState(false);
  const [report, setReport] = useState<VerifyReport>();
  const list = useQuery({
    queryKey: packKeys.list,
    queryFn: ({ signal }) => listPacks(signal),
  });
  const selectedId = params.get("pack") ?? "";
  const detail = useQuery({
    queryKey: packKeys.detail(selectedId),
    queryFn: ({ signal }) => getPack(selectedId, signal),
    enabled: Boolean(selectedId),
  });
  const refresh = () => {
    void query.invalidateQueries({ queryKey: packKeys.all });
  };
  const verify = useMutation({
    mutationFn: (id: string) => verifyPack(id, true, true),
    onSuccess: (result) => {
      setReport(result);
      refresh();
    },
  });
  const activate = useMutation({
    mutationFn: (id: string) => activatePack(id),
    onSuccess: refresh,
  });
  const deactivate = useMutation({
    mutationFn: (id: string) => deactivatePack(id),
    onSuccess: refresh,
  });
  const closePack = () => {
    setReport(undefined);
    verify.reset();
    activate.reset();
    deactivate.reset();
    setParams({});
  };
  const packs = list.data?.packs ?? [];
  const active = detail.data?.activation.active ?? false;
  return (
    <section className="stack device-capabilities" aria-labelledby="device-capabilities-title">
      <div className="row wrap">
        <div className="grow">
          <h2 id="device-capabilities-title">{t(strings.setup.packsTitle)}</h2>
          <p className="muted">{t(strings.setup.packsLead)}</p>
        </div>
        <button type="button" className="primary" onClick={() => setCreating(true)}>
          <Plus size={16} aria-hidden />
          {t(strings.setup.newDeviceType)}
        </button>
      </div>
      {list.isLoading && <Loading />}
      <Failure error={list.error} retry={() => void list.refetch()} />
      {list.isSuccess && packs.length === 0 && (
        <div className="panel blank">
          <Layers size={28} aria-hidden />
          <h3>{t(strings.setup.packsTitle)}</h3>
          <p className="muted">{t(strings.setup.packsEmpty)}</p>
          <button type="button" onClick={() => setCreating(true)}>
            {t(strings.setup.newDeviceType)}
          </button>
        </div>
      )}
      {packs.length > 0 && (
        <div className="panel wb-list">
          {packs.map((pack) => (
            <div className="wb-entry" key={pack.id}>
              <button
                type="button"
                className="ghost row grow"
                onClick={() => {
                  setReport(undefined);
                  setParams({ pack: pack.id });
                }}
              >
                <span className="wb-glyph">
                  <Layers size={19} aria-hidden />
                </span>
                <span className="grow">
                  <strong>{pack.title || pack.id}</strong>
                  <small>
                    {t(strings.setup.packSummary, {
                      capabilities: pack.capabilities?.length ?? 0,
                      tools: pack.tools?.length ?? 0,
                    })}
                  </small>
                </span>
                <span className="sessions-pill" data-state={pack.active ? "active" : undefined}>
                  {t(pack.active ? strings.setup.packActive : pack.valid ? strings.setup.packReady : strings.setup.packInvalid)}
                </span>
              </button>
            </div>
          ))}
        </div>
      )}
      {creating && (
        <Sheet title={t(strings.setup.newDeviceType)} close={() => setCreating(false)}>
          <DeviceTypeSetup close={() => setCreating(false)} />
        </Sheet>
      )}
      {selectedId && (
        <Sheet title={detail.data?.pack.title || selectedId} close={closePack}>
          {detail.isLoading && <Loading />}
          <Failure error={detail.error} retry={() => void detail.refetch()} />
          {detail.data && (
            <div className="stack">
              <p className="muted">{detail.data.pack.description}</p>
              <dl className="facts">
                <div>
                  <dt>{t(strings.setup.version)}</dt>
                  <dd>{detail.data.pack.version}</dd>
                </div>
                <div>
                  <dt>{t(strings.setup.deviceClass)}</dt>
                  <dd>{detail.data.pack.device_class || t(strings.setup.customClass)}</dd>
                </div>
                <div>
                  <dt>{t(strings.setup.status)}</dt>
                  <dd>{t(active ? strings.setup.packActive : strings.setup.packDisabled)}</dd>
                </div>
              </dl>
              <h3>{t(strings.setup.capabilities)}</h3>
              <div className="stack tight">
                {detail.data.pack.capabilities.map((capability) => {
                  const enabled =
                    !active ||
                    (detail.data.activation.capabilities ?? []).includes(capability.id);
                  return (
                    <div className="item row" key={capability.id}>
                      <div className="grow">
                        <strong>{capability.name || capability.id}</strong>
                        <small>
                          {capability.description || `${capability.kind} · ${capability.modality}`}
                          {" · "}
                          {t(strings.setup.safety, {
                            safety: capability.safety || detail.data.pack.physical_policy || "ask",
                          })}
                        </small>
                      </div>
                      <span className="sessions-pill" data-state={enabled ? "active" : undefined}>
                        {t(enabled ? strings.setup.packEnabled : strings.setup.packDisabled)}
                      </span>
                    </div>
                  );
                })}
              </div>
              {report && (
                <div className="status-panel" data-tone={report.ok ? "ready" : "attention"}>
                  <strong>{t(report.ok ? strings.setup.packVerified : strings.setup.packVerifyFailed)}</strong>
                  <small className="muted">
                    {t(strings.setup.packChecks, {
                      passed: report.checks.filter((check) => check.ok).length,
                      total: report.checks.length,
                      fixtures: report.fixtures_replayed ?? 0,
                    })}
                  </small>
                  {report.checks
                    .filter((check) => !check.ok)
                    .map((check) => (
                      <p key={check.name + check.detail}>{check.name}: {check.detail}</p>
                    ))}
                </div>
              )}
              <Failure error={verify.error ?? activate.error ?? deactivate.error} />
              <div className="row wrap">
                <button
                  type="button"
                  disabled={verify.isPending}
                  onClick={() => verify.mutate(selectedId)}
                >
                  {t(verify.isPending ? strings.setup.verifying : strings.setup.verify)}
                </button>
                {active ? (
                  <button
                    type="button"
                    className="ghost"
                    disabled={deactivate.isPending}
                    onClick={() => deactivate.mutate(selectedId)}
                  >
                    {t(strings.setup.deactivate)}
                  </button>
                ) : (
                  <button
                    type="button"
                    className="primary"
                    disabled={activate.isPending || !detail.data.pack.capabilities.length}
                    onClick={() => activate.mutate(selectedId)}
                  >
                    {t(strings.setup.activate)}
                  </button>
                )}
              </div>
            </div>
          )}
        </Sheet>
      )}
    </section>
  );
}
