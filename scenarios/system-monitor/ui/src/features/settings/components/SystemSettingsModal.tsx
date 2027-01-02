import { Tabs } from '@vrooli/react-component-library/Tabs/1';
import { VegaAccount, type ProviderBilling } from './VegaAccount';
import { useState, useEffect, useRef, useCallback } from 'react';
import './SystemSettingsModal.css';
import { Save, RotateCcw, AlertTriangle, CheckCircle, Settings, Activity } from 'lucide-react';
import { AppNotificationSettings } from '@vrooli/react-component-library/AppNotificationSettings/1';
import { Button as RclButton } from '@vrooli/react-component-library/Button/2';
import { Checkbox as RclCheckbox } from '@vrooli/react-component-library/Checkbox/1';
import { Input as RclInput } from '@vrooli/react-component-library/Input/1';
import { Switch as RclSwitch } from '@vrooli/react-component-library/Switch/1';
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogRoot, DialogTitle } from '@vrooli/react-component-library/Dialog/1';
import { AlertDialog } from '@vrooli/react-component-library/AlertDialog/2';
import { extractErrorMessage, protoFetch } from '../../../shared/api/apiFetch';
import { SignInFirst } from '../../../shared/signIn/SignInFirst';
import { SignInNotice } from '../../../shared/signIn/SignInNotice';
import { useSignIn } from '../../../shared/signIn/useSignIn';
import { settleRequestWithDeadline } from '../../../shared/asyncRequest';
import {
  parseGetSettingsResponse,
  parseUpdateSettingsResponse,
  parseResetSettingsResponse,
  SystemSettingsSchema,
  toJsonString,
  create,
} from '../../../shared/api/proto-contracts/settings';
import type { MessageShape } from '@bufbuild/protobuf';

interface SystemSettingsModalProps {
  billing?: ProviderBilling;
  isOpen: boolean;
  onClose: () => void;
}

type ProtoSettings = MessageShape<typeof SystemSettingsSchema>;
type NumericSettingKey = Exclude<{ [K in keyof ProtoSettings]: ProtoSettings[K] extends number | bigint ? K : never }[keyof ProtoSettings], undefined>;
type SettingsMutationResponse = { success: boolean; settings?: ProtoSettings; error: string };

const defaultSettings: ProtoSettings = create(SystemSettingsSchema, {
  active: false,
  metricCollectionInterval: 20,
  anomalyDetectionInterval: 30,
  thresholdCheckInterval: 20,
  cooldownPeriodSeconds: 300,
  alertSustainSeconds: 300,
  cpuThreshold: 85.0,
  cpuHighPercent: 92.0,
  cpuCriticalPercent: 97.0,
  cpuEscalationCooldownSeconds: 1800,
  cpuEscalationDebounceTicks: 2,
  cpuSustainedWindowTicks: 3,
  cpuPressureThreshold: 10.0,
  memoryThreshold: 90.0,
  memoryCriticalPercent: 95.0,
  tcpConnectionsWarning: 5000,
  tcpConnectionsCritical: 20000,
  tcpGrowthWindowSeconds: 600,
  tcpGrowthFloor: 500,
  tcpGrowthMinSamples: 5,
  tcpGrowthFactor: 2,
  gpuUsageWarningPercent: 90,
  metricsSnapshotStaleIntervals: 10,
  orphanedAgentAgeSeconds: 3600,
  orphanedAgentMemoryBytes: 2147483648n,
  autoInvestigateCriticalRules: {
    metrics_snapshot: true,
    cpu_usage: true,
    memory_usage: true,
    tcp_connections: true,
    gpu_usage: true,
    memory_pressure: true,
    orphaned_agents: true,
  },
  diskThreshold: 80.0,
  diskHighPercent: 90,
  diskCriticalPercent: 95,
  diskEscalationCooldownSeconds: 1800,
  diskEscalationDebounceTicks: 2,
  diskFastFillJumpPercent: 5,
  memoryPressureSomeAvg60ElevatedPercent: 10,
  memoryPressureFullAvg60CriticalPercent: 5,
  memoryPressureSwapInElevatedBytesPerSecond: 10485760,
  memoryPressureSwapInCriticalBytesPerSecond: 52428800,
});

type NumericSettingProps = {
  label: string;
  value: number;
  min: number;
  max: number;
  step?: number;
  suffix?: string;
  fallback?: number;
  onChange: (value: number) => void;
};

function NumericSetting({ label, value, min, max, step = 1, suffix, fallback = 0, onChange }: NumericSettingProps) {
  return (
    <div>
      <label className="input-label">
        {label}{suffix ? ` (${suffix})` : ''}
        <RclInput
          type="number"
          min={min}
          max={max}
          step={step}
          value={value}
          onChange={(event) => { onChange(Number.isFinite(event.currentTarget.valueAsNumber) ? event.currentTarget.valueAsNumber : fallback); }}
        />
      </label>
    </div>
  );
}

type NumericField = Omit<NumericSettingProps, 'value' | 'onChange'> & { key: NumericSettingKey; scale?: number };

const numericFields = {
  cadence: [
    { key: 'metricCollectionInterval', label: 'Metric Collection', min: 5, max: 3600, suffix: 'seconds', fallback: 10 },
    { key: 'thresholdCheckInterval', label: 'Threshold Checking', min: 10, max: 1800, suffix: 'seconds', fallback: 20 },
    { key: 'anomalyDetectionInterval', label: 'Anomaly Detection', min: 30, max: 7200, suffix: 'seconds', fallback: 30 },
  ],
  cpu: [
    { key: 'cpuThreshold', label: 'CPU Usage', min: 1, max: 100, step: 0.1, fallback: 85 },
    { key: 'cpuHighPercent', label: 'CPU High Band', min: 1, max: 100, step: 0.1, fallback: 92 },
    { key: 'cpuCriticalPercent', label: 'CPU Critical Band', min: 1, max: 100, step: 0.1, fallback: 97 },
    { key: 'cpuSustainedWindowTicks', label: 'CPU sustained samples', min: 1, max: 100, fallback: 3 },
    { key: 'cpuEscalationDebounceTicks', label: 'CPU debounce samples', min: 1, max: 100, fallback: 2 },
    { key: 'cpuEscalationCooldownSeconds', label: 'CPU cooldown', min: 0, max: 86400, suffix: 'seconds', fallback: 1800 },
  ],
  memory: [
    { key: 'memoryThreshold', label: 'Memory Usage', min: 1, max: 100, step: 0.1, fallback: 90 },
    { key: 'memoryCriticalPercent', label: 'Memory critical', min: 1, max: 100, step: 0.1, suffix: '%' },
    { key: 'memoryPressureSomeAvg60ElevatedPercent', label: 'Memory Pressure Elevated PSI', min: 0, max: 100, step: 0.1, suffix: '%' },
    { key: 'memoryPressureFullAvg60CriticalPercent', label: 'Memory Pressure Critical PSI', min: 0, max: 100, step: 0.1, suffix: '%' },
    { key: 'memoryPressureSwapInElevatedBytesPerSecond', label: 'Memory Swap In Elevated', min: 0, max: 100000, step: 0.1, suffix: 'MiB/s', scale: 1048576 },
    { key: 'memoryPressureSwapInCriticalBytesPerSecond', label: 'Memory Swap In Critical', min: 0, max: 100000, step: 0.1, suffix: 'MiB/s', scale: 1048576 },
  ],
  disk: [
    { key: 'diskThreshold', label: 'Disk Usage', min: 1, max: 100, step: 0.1, fallback: 85 },
    { key: 'diskHighPercent', label: 'Disk high band', min: 1, max: 100, step: 0.1, suffix: '%' },
    { key: 'diskCriticalPercent', label: 'Disk critical band', min: 1, max: 100, step: 0.1, suffix: '%' },
    { key: 'diskEscalationCooldownSeconds', label: 'Disk escalation cooldown', min: 0, max: 86400, suffix: 'seconds' },
    { key: 'diskEscalationDebounceTicks', label: 'Disk debounce samples', min: 1, max: 100 },
    { key: 'diskFastFillJumpPercent', label: 'Disk fast-fill jump', min: 0, max: 100, step: 0.1, suffix: 'percentage points' },
  ],
  network: [
    { key: 'tcpConnectionsWarning', label: 'TCP Connections Warning', min: 1, max: 10000000 },
    { key: 'tcpConnectionsCritical', label: 'TCP Connections Critical', min: 1, max: 10000000 },
    { key: 'tcpGrowthWindowSeconds', label: 'TCP growth window', min: 60, max: 86400, suffix: 'seconds' },
    { key: 'tcpGrowthFloor', label: 'TCP growth floor', min: 1, max: 10000000, suffix: 'connections' },
    { key: 'tcpGrowthMinSamples', label: 'TCP growth samples', min: 2, max: 100 },
    { key: 'tcpGrowthFactor', label: 'TCP growth factor', min: 1.1, max: 100, step: 0.1 },
  ],
  gpuAndAgents: [
    { key: 'gpuUsageWarningPercent', label: 'GPU Usage Warning', min: 1, max: 100, step: 0.1, suffix: '%' },
    { key: 'metricsSnapshotStaleIntervals', label: 'Stale snapshot limit', min: 2, max: 1000, suffix: 'collection intervals' },
    { key: 'orphanedAgentAgeSeconds', label: 'Orphaned Agent Age', min: 60, max: 31536000, suffix: 'seconds' },
    { key: 'orphanedAgentMemoryBytes', label: 'Orphaned Agent Memory', min: 0.001, max: 1048576, step: 0.1, suffix: 'GiB', scale: 1073741824 },
  ],
} satisfies Record<string, NumericField[]>;

function NumericSettings({ fields, settings, onChange, className = 'settings-threshold-grid' }: {
  fields: NumericField[];
  settings: ProtoSettings;
  onChange: (key: NumericSettingKey, value: number) => void;
  className?: string;
}) {
  return <div className={className}>{fields.map(({ key, scale, ...field }) => (
    <NumericSetting
      key={key}
      {...field}
      value={Number(settings[key]) / (scale ?? 1)}
      onChange={value => { onChange(key, scale ? Math.round(value * scale) : value); }}
    />
  ))}</div>;
}

export const SystemSettingsModal = ({ isOpen, onClose, billing }: SystemSettingsModalProps) => {
  const [section, setSection] = useState('monitor');
  const [settings, setSettings] = useState<ProtoSettings>(defaultSettings);
  const [originalSettings, setOriginalSettings] = useState<ProtoSettings>(defaultSettings);
  const [loading, setLoading] = useState(false);
  const [settingsAvailable, setSettingsAvailable] = useState(false);
  const [hasConfirmedSettings, setHasConfirmedSettings] = useState(false);
  const [unknownWriteOutcome, setUnknownWriteOutcome] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [successMessage, setSuccessMessage] = useState<string | null>(null);
  const [resetConfirmationOpen, setResetConfirmationOpen] = useState(false);
  const [closeConfirmationOpen, setCloseConfirmationOpen] = useState(false);
  const successTimeoutRef = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const settingsReadRef = useRef<AbortController | null>(null);
  const settingsWriteRef = useRef<AbortController | null>(null);
  const setNumber = (key: NumericSettingKey, value: number) => {
    setSettings((previous) => {
      if (key === 'orphanedAgentMemoryBytes') {
        return { ...previous, orphanedAgentMemoryBytes: BigInt(Math.round(value)) };
      }
      return { ...previous, [key]: value };
    });
  };

  const showTemporarySuccess = useCallback((msg: string) => {
    if (successTimeoutRef.current) {
      clearTimeout(successTimeoutRef.current);
    }
    setSuccessMessage(msg);
    successTimeoutRef.current = setTimeout(() => { setSuccessMessage(null); }, 3000);
  }, []);

  const readSettingsFromHost = useCallback(async (signal?: AbortSignal) => {
    const data = await protoFetch('/settings', parseGetSettingsResponse, signal ? { signal } : undefined);
    if (!data.success || !data.settings) {
      throw new Error(data.error || 'Failed to read settings back from the host');
    }
    return {
      ...defaultSettings,
      ...data.settings,
      autoInvestigateCriticalRules: {
        ...defaultSettings.autoInvestigateCriticalRules,
        ...data.settings.autoInvestigateCriticalRules,
      },
    };
  }, []);

  const loadSettings = useCallback(async () => {
    settingsReadRef.current?.abort();
    const controller = new AbortController();
    settingsReadRef.current = controller;
    setLoading(true);
    setSettingsAvailable(false);
    setError(null);
    try {
      const outcome = await settleRequestWithDeadline(controller, signal => readSettingsFromHost(signal));
      if (settingsReadRef.current !== controller || outcome.status === 'aborted') return;
      if (outcome.status === 'rejected') throw outcome.reason;
      const loadedSettings = outcome.value;
      setSettings(loadedSettings);
      setOriginalSettings(loadedSettings);
      setSettingsAvailable(true);
      setHasConfirmedSettings(true);
      setUnknownWriteOutcome(false);
    } catch (err) {
      if (settingsReadRef.current !== controller) return;
      console.error('Failed to load settings:', err);
      setError(extractErrorMessage(err, 'Failed to load settings'));
      // Defaults are only an initial placeholder while loading; they must
      // never look like host settings after a failed read.
      setSettingsAvailable(false);
    } finally {
      if (settingsReadRef.current === controller) setLoading(false);
    }
  }, [readSettingsFromHost]);

  useEffect(() => {
    return () => {
      if (successTimeoutRef.current) {
        clearTimeout(successTimeoutRef.current);
      }
    };
  }, []);

  useEffect(() => {
    if (!isOpen) return undefined;
    void loadSettings();
    return () => {
      settingsReadRef.current?.abort();
      settingsReadRef.current = null;
      settingsWriteRef.current?.abort();
      settingsWriteRef.current = null;
    };
  }, [isOpen, loadSettings]);

  const runSettingsMutation = async (
    request: (signal: AbortSignal) => Promise<SettingsMutationResponse>,
    expected: ProtoSettings,
    busyState: 'loading' | 'saving',
    operation: 'reset' | 'save',
  ) => {
    settingsWriteRef.current?.abort();
    const controller = new AbortController();
    settingsWriteRef.current = controller;
    const setBusy = busyState === 'saving' ? setSaving : setLoading;
    setBusy(true);
    setError(null);
    setSuccessMessage(null);
    try {
      const outcome = await settleRequestWithDeadline(controller, request);
      if (outcome.status === 'aborted') return;
      if (outcome.status === 'rejected') throw outcome.reason;
      const data = outcome.value;
      if (!data.success || !data.settings) throw new Error(data.error || `Failed to ${operation} settings`);

      // Mutation confirms acceptance; the readback is the host's effective state.
      const readback = await settleRequestWithDeadline(controller, signal => readSettingsFromHost(signal));
      if (readback.status === 'aborted') return;
      if (readback.status === 'rejected') throw readback.reason;
      const confirmedSettings = readback.value;
      const matchesExpected = toJsonString(SystemSettingsSchema, confirmedSettings)
        === toJsonString(SystemSettingsSchema, expected);
      setSettings(confirmedSettings);
      setOriginalSettings(confirmedSettings);
      setSettingsAvailable(true);
      setHasConfirmedSettings(true);
      setUnknownWriteOutcome(false);
      if (matchesExpected) {
        showTemporarySuccess(`Settings ${operation === 'save' ? 'saved' : 'reset'} and confirmed from the host.`);
      } else {
        const target = operation === 'save' ? 'submitted values' : 'defaults';
        setError(`The host returned settings that differ from the ${target}. The current host settings are shown.`);
      }
    } catch (err) {
      console.error(`Failed to ${operation} settings:`, err);
      setError(err instanceof Error ? err.message : `Failed to ${operation} settings`);
      if (err instanceof SignInFirst) return;
      setSettingsAvailable(false);
      setUnknownWriteOutcome(true);
    } finally {
      setBusy(false);
    }
  };

  const saveSettings = () => runSettingsMutation(
    signal => protoFetch('/settings', parseUpdateSettingsResponse, {
      method: 'PUT',
      body: toJsonString(SystemSettingsSchema, settings),
      signal,
    }),
    settings,
    'saving',
    'save',
  );

  const resetSettings = async () => {
    if (!settingsAvailable) return;
    await runSettingsMutation(
      signal => protoFetch('/settings/reset', parseResetSettingsResponse, { method: 'POST', signal }),
      defaultSettings,
      'loading',
      'reset',
    );
  };

  const hasChanges = toJsonString(SystemSettingsSchema, settings) !== toJsonString(SystemSettingsSchema, originalSettings);

  const handleClose = () => {
    if (hasChanges) {
      setCloseConfirmationOpen(true);
      return;
    }
    onClose();
  };
  const openResetConfirmation = () => { setResetConfirmationOpen(true); };
  const cancelResetConfirmation = () => { setResetConfirmationOpen(false); };
  const cancelCloseConfirmation = () => { setCloseConfirmationOpen(false); };

  const { waiting } = useSignIn();
  const monitorPanel = (
    <div className="vega-settings-panel">
      {loading && (waiting ? <SignInNotice /> : (
        <div className="settings-loading">
          Loading settings...
        </div>
      ))}

      {error && (
        <div className="error-banner mb-lg">
          <AlertTriangle size={16} />
          {error}
        </div>
      )}

      {successMessage && (
        <div className="settings-success mb-lg">
          <CheckCircle size={16} />
          {successMessage}
        </div>
      )}

      {!loading && !settingsAvailable && (
        <div className="settings-unavailable-note" role="status">
          {unknownWriteOutcome
            ? 'The last write may or may not have applied. Values below show the submitted draft and are not confirmed host settings. The last confirmed settings remain available here; controls stay read-only until you check the host again.'
            : hasConfirmedSettings
            ? 'Current host settings could not be confirmed. Values below are the last confirmed settings and are read-only until a successful read.'
            : 'Current host settings could not be loaded. Defaults below are for reference only and are not confirmed host settings.'}
          {' '}Save and reset stay disabled until a successful read.
          {unknownWriteOutcome && hasConfirmedSettings && (
            <details className="settings-last-confirmed">
              <summary>Show last confirmed settings</summary>
              <pre>{toJsonString(SystemSettingsSchema, originalSettings)}</pre>
            </details>
          )}
          <RclButton
            type="button"
            onClick={() => { void loadSettings(); }}
            disabled={saving}
            variant="secondary"
            size="sm"
          >
            Check current settings
          </RclButton>
        </div>
      )}

      {!loading && (
        <fieldset className="settings-fields flex-col-gap-lg" disabled={!settingsAvailable || saving}>
          {/* System Status Section */}
          <div>
            <h3 className="icon-text section-heading settings-section-heading">
              <Activity size={18} />
              System Status
            </h3>

            <RclSwitch
              label="Monitoring active"
              description="Automatic monitoring, threshold checks, and anomaly detection"
              labelPlacement="end"
              checked={settings.active}
              onCheckedChange={(active) => { setSettings(previous => ({ ...previous, active })); }}
            />
          </div>

          <div>
            <h3 className="section-heading settings-section-heading">Collection cadence</h3>
            <NumericSettings fields={numericFields.cadence} settings={settings} onChange={setNumber} className="detail-grid detail-grid-compact" />
          </div>

          <div>
            <h3 className="section-heading settings-section-heading">Alert thresholds</h3>
            <div className="settings-groups">
              {([
                ['CPU', numericFields.cpu],
                ['Memory', numericFields.memory],
                ['Disk', numericFields.disk],
                ['Network', numericFields.network],
                ['GPU and agents', numericFields.gpuAndAgents],
              ] as const).map(([label, fields], index) => (
                <details className="settings-group" key={label} open={index === 0}>
                  <summary>{label}</summary>
                  <NumericSettings fields={fields} settings={settings} onChange={setNumber} />
                </details>
              ))}
            </div>
          </div>

          <div>
            <h3 className="section-heading settings-section-heading">Investigations</h3>

            <div className="flex-col-gap-sm" aria-label="Automatic investigations">
              <h4 className="text-sm font-medium">Investigate sustained critical alerts</h4>
              <p className="text-xs text-muted-foreground">Run the native investigation after a critical alert persists. No remediation is performed.</p>
              {([
                ['metrics_snapshot', 'Metrics collection unavailable'],
                ['cpu_usage', 'CPU usage'],
                ['memory_usage', 'Memory usage'],
                ['tcp_connections', 'TCP connections'],
                ['gpu_usage', 'GPU usage'],
                ['memory_pressure', 'Memory pressure'],
                ['orphaned_agents', 'Orphaned agents'],
              ] as const).map(([ruleId, label]) => (
                <RclCheckbox
                  key={ruleId}
                  label={label}
                  checked={settings.autoInvestigateCriticalRules[ruleId] ?? true}
                  onCheckedChange={(checked) => {
                    setSettings((previous) => ({
                      ...previous,
                      autoInvestigateCriticalRules: {
                        ...previous.autoInvestigateCriticalRules,
                        [ruleId]: checked,
                      },
                    }));
                  }}
                />
              ))}
            </div>

            <NumericSettings
              fields={[
                { key: 'alertSustainSeconds', label: 'Alert sustain and clear duration', min: 1, max: 86400, suffix: 'seconds' },
                { key: 'cooldownPeriodSeconds', label: 'Cooldown period', min: 1, max: 86400, suffix: 'seconds', fallback: 300 },
              ]}
              settings={settings}
              onChange={setNumber}
              className="detail-grid detail-grid-compact"
            />
          </div>
        </fieldset>
      )}
    </div>
  );
  const notificationsPanel = (
    <section className="vega-settings-panel flex-col-gap-sm" aria-labelledby="app-notification-settings-heading">
      <h3 id="app-notification-settings-heading" className="section-heading">
        App notifications
      </h3>
      <p className="text-xs text-muted-foreground">
        Choose where Vega alerts appear on this device and which alert categories are enabled.
      </p>
      {section === 'alerts' && <AppNotificationSettings />}
    </section>
  );

  return (
    <DialogRoot open={isOpen} onOpenChange={open => { if (!open) handleClose(); }} fullScreenMobile contentClassName="system-monitor-modal system-monitor-modal--sm">
      <DialogContent>
      <DialogTitle className="rcl-visually-hidden">System settings</DialogTitle>
      <DialogHeader onClose={handleClose}>
        <div className="icon-text">
          <Settings size={24} className="text-accent" />
          <h2 className="section-heading text-xl">
            Vega settings
          </h2>
        </div>
      </DialogHeader>

      {/* Body */}
      <DialogBody>
      <Tabs
        ariaLabel="Settings sections"
        mode="controlled"
        active={section}
        onChange={setSection}
        density="compact"
        variant="segmented"
        items={[
          { id: 'monitor', label: 'Monitor' },
          { id: 'alerts', label: 'Alerts' },
          { id: 'account', label: 'Account' },
        ]}
        panels={{
          monitor: monitorPanel,
          alerts: notificationsPanel,
          account: section === 'account' ? <VegaAccount billing={billing} /> : null,
        }}
      />
      {section !== 'monitor' && hasChanges && <p role="status">You have unsaved changes in Monitor.</p>}
      </DialogBody>

      {/* Footer */}
      {section === 'monitor' && <DialogFooter>
      <div className="settings-footer-actions">
        <RclButton
          onClick={openResetConfirmation}
          disabled={saving || loading || !settingsAvailable}
          variant="secondary"
          size="sm"
          shape="square"
        >
          <RotateCcw size={16} />
          Reset to Defaults
        </RclButton>

        <div className="settings-footer-primary">
          <RclButton
            onClick={handleClose}
            disabled={saving}
            variant="secondary"
            size="sm"
            shape="square"
          >
            Cancel
          </RclButton>

          <RclButton
            onClick={() => { void saveSettings(); }}
            disabled={saving || loading || !settingsAvailable || !hasChanges}
            variant="primary"
            size="sm"
            shape="square"
          >
            <Save size={16} />
            {saving ? 'Saving...' : 'Save Settings'}
          </RclButton>
        </div>
      </div>
      </DialogFooter>}
      </DialogContent>
      <AlertDialog
        open={resetConfirmationOpen}
        title="Reset system settings?"
        description="Monitoring settings will return to their defaults. Your account and notification destinations will stay connected."
        destructive
        confirmLabel="Reset settings"
        onConfirm={async () => { setResetConfirmationOpen(false); await resetSettings(); }}
        onCancel={cancelResetConfirmation}
      />
      <AlertDialog
        open={closeConfirmationOpen}
        title="Discard unsaved settings?"
        description="Your unsaved changes will be discarded when you close this dialog."
        destructive
        confirmLabel="Discard changes"
        onConfirm={() => { setCloseConfirmationOpen(false); onClose(); }}
        onCancel={cancelCloseConfirmation}
      />
    </DialogRoot>
  );
};
