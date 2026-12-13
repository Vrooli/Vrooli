import { AlertCircle, ArrowRight, CheckCircle2, Download, GripVertical, ImageIcon, RefreshCw, Save, Star, Trash2, Upload } from 'lucide-react';
import { Button } from '../../../shared/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '../../../shared/ui/card';
import { ImageUploader } from '../../../shared/ui/ImageUploader';
import { Textarea } from '../../../shared/ui/textarea';
import { inputBaseClassName } from './formFieldClasses';
import { DownloadStorefrontFields } from './DownloadStorefrontFields';
import { type AppFormState } from '../hooks/useDownloadsForm';
import {
  isFormDirty,
  PLATFORM_KEYS,
  type PlatformKey,
  type AppFormValues,
  type PlatformFormValues,
} from '../services/downloads.service';

const inputLargeClassName = `${inputBaseClassName} rounded-xl px-4 py-3`;
const inputLargeDisabledClassName = `${inputLargeClassName} disabled:opacity-60`;
const textareaLargeClassName = 'rounded-xl px-4 py-3';
const surfacePanelClassName = 'rounded-2xl border border-app-foreground/10 bg-surface-darker p-4';

const isArtifactSource = (value: string): value is PlatformFormValues['artifactSource'] =>
  value === 'direct' || value === 'managed';

type SigningNoticeField = 'signingNoticeTitle' | 'signingNoticeBody' | 'signingNoticeLinkLabel' | 'signingNoticeLinkUrl' | 'signingNoticeSeverity';

interface SigningNoticeEditorProps {
  idPrefix: string;
  title: string;
  body: string;
  linkLabel: string;
  linkUrl: string;
  severity: string;
  disabled?: boolean;
  onChange: (field: SigningNoticeField, value: string) => void;
}

/**
 * Shared editor for the app-level default and per-platform override of the
 * signing-pending notice. The public page resolves platform > app > hidden.
 */
function SigningNoticeEditor({ idPrefix, title, body, linkLabel, linkUrl, severity, disabled, onChange }: SigningNoticeEditorProps) {
  const fieldClassName = 'w-full rounded-lg border border-app-foreground/10 bg-transparent px-3 py-2 text-sm text-app-foreground disabled:opacity-50';
  return (
    <div className="grid gap-3 rounded-xl border border-app-foreground/10 bg-app-background/10 p-3">
      <div className="space-y-2">
        <label className="text-xs text-app-muted-foreground" htmlFor={`${idPrefix}-title`}>Notice title</label>
        <input id={`${idPrefix}-title`} type="text" value={title} disabled={disabled} onChange={(event) => { onChange('signingNoticeTitle', event.target.value); }} className={fieldClassName} placeholder="Preview release: signing in progress" />
      </div>
      <div className="space-y-2">
        <label className="text-xs text-app-muted-foreground" htmlFor={`${idPrefix}-body`}>Notice body</label>
        <textarea id={`${idPrefix}-body`} value={body} disabled={disabled} onChange={(event) => { onChange('signingNoticeBody', event.target.value); }} rows={3} className={`${fieldClassName} resize-none`} placeholder="Explain that the build is unsigned while signing is completed, and how to verify it." />
      </div>
      <div className="grid gap-3 md:grid-cols-2">
        <div className="space-y-2">
          <label className="text-xs text-app-muted-foreground" htmlFor={`${idPrefix}-link-label`}>Link label</label>
          <input id={`${idPrefix}-link-label`} type="text" value={linkLabel} disabled={disabled} onChange={(event) => { onChange('signingNoticeLinkLabel', event.target.value); }} className={fieldClassName} placeholder="Review the source" />
        </div>
        <div className="space-y-2">
          <label className="text-xs text-app-muted-foreground" htmlFor={`${idPrefix}-link-url`}>Link URL</label>
          <input id={`${idPrefix}-link-url`} type="url" value={linkUrl} disabled={disabled} onChange={(event) => { onChange('signingNoticeLinkUrl', event.target.value); }} className={fieldClassName} placeholder="https://github.com/Vrooli/Vrooli/tree/master/scenarios/web-console" />
        </div>
      </div>
      <div className="space-y-2">
        <label className="text-xs text-app-muted-foreground" htmlFor={`${idPrefix}-severity`}>Severity</label>
        <select id={`${idPrefix}-severity`} value={severity} disabled={disabled} onChange={(event) => { onChange('signingNoticeSeverity', event.target.value); }} className={fieldClassName}>
          <option value="info">Info</option>
          <option value="warning">Warning</option>
        </select>
      </div>
    </div>
  );
}


interface AppCardProps {
  form: AppFormState;
  index: number;
  draggingKey: string | null;
  dragOverKey: string | null;
  onFieldChange: (key: string, field: keyof AppFormValues, value: string | number | boolean) => void;
  onPlatformChange: (key: string, platformKey: PlatformKey, field: keyof PlatformFormValues, value: string | boolean) => void;
  onSave: (key: string) => Promise<void>;
  onReset: (key: string) => void;
  onDelete: (key: string) => Promise<void>;
  onDragStart: (key: string) => (e: React.DragEvent) => void;
  onDragOver: (key: string) => (e: React.DragEvent) => void;
  onDragLeave: () => void;
  onDrop: (targetKey: string) => (e: React.DragEvent) => void;
  onDragEnd: () => void;
  onManageDownloads: (appKey: string) => void;
}

export function DownloadAppCard({
  form,
  index,
  draggingKey,
  dragOverKey,
  onFieldChange,
  onPlatformChange,
  onSave,
  onReset,
  onDelete,
  onDragStart,
  onDragOver,
  onDragLeave,
  onDrop,
  onDragEnd,
  onManageDownloads,
}: AppCardProps) {
  const dirty = isFormDirty(form.values, form.original);
  const isDragging = draggingKey === form.key;
  const isDragOver = dragOverKey === form.key;

  return (
    <Card
      className={`border-app-foreground/10 bg-app-foreground/5 transition-all duration-200 ${
        isDragging ? 'opacity-50 scale-[0.98]' : ''
      } ${isDragOver ? 'ring-2 ring-app-focus/50 ring-offset-2 ring-offset-slate-950' : ''}`}
      data-testid={`download-card-${form.key}`}
      draggable
      onDragStart={onDragStart(form.key)}
      onDragOver={onDragOver(form.key)}
      onDragLeave={onDragLeave}
      onDrop={onDrop(form.key)}
      onDragEnd={onDragEnd}
    >
      <CardHeader className="space-y-1">
        <div className="flex items-start justify-between">
          <div className="flex items-start gap-3">
            {/* Drag Handle */}
            <div
              className="cursor-grab active:cursor-grabbing p-1 -ml-1 rounded hover:bg-app-foreground/5 text-app-muted-foreground hover:text-app-muted-foreground transition-colors"
              title="Drag to reorder"
            >
              <GripVertical className="h-5 w-5" />
            </div>
            <div className="space-y-1">
              <CardTitle className="text-2xl text-app-foreground flex items-center gap-2">
                <Download className="h-5 w-5 text-app-primary" />
                {form.values.name || 'Unnamed App'}
                <span className="text-sm font-normal text-app-muted-foreground">#{index + 1}</span>
              </CardTitle>
              <CardDescription className="text-app-muted-foreground">
                App key: {form.values.appKey || 'unset'}
              </CardDescription>
            </div>
          </div>
          <Button
            variant="ghost"
            size="sm"
            onClick={() => { void onDelete(form.key); }}
            disabled={form.saving}
            className="text-app-danger hover:text-app-danger hover:bg-app-danger/10"
            data-testid={`download-delete-${form.key}`}
          >
            <Trash2 className="h-4 w-4" />
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-6">
        <div className="space-y-3">
          <label className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">App key</label>
          <input
            type="text"
            value={form.values.appKey}
            onChange={(event) => { onFieldChange(form.key, 'appKey', event.target.value); }}
            disabled={!form.isNew}
            className={inputLargeDisabledClassName}
            placeholder="automation_suite"
          />
          <p className="text-xs text-app-muted-foreground">
            {form.isNew ? 'Slug used in download APIs. Cannot be changed later.' : 'Slug locked for existing apps.'}
          </p>
        </div>

        <div className="grid gap-4">
          <label className="flex items-start gap-3 rounded-xl border border-app-success/20 bg-app-success/5 p-4 text-sm text-app-muted-foreground">
            <input
              type="checkbox"
              checked={form.values.enabled !== false}
              onChange={(event) => { onFieldChange(form.key, 'enabled', event.target.checked); }}
              className="mt-0.5 rounded border-app-foreground/20 bg-transparent text-app-success focus:ring-app-success"
              data-testid={`download-enabled-${form.key}`}
            />
            <span>
              <span className="block font-medium text-app-success">Advertise this app publicly</span>
              <span className="mt-1 block text-xs text-app-muted-foreground">Keep the catalog record and all release/store metadata when disabled. Enable it only when the app is ready for the landing page.</span>
            </span>
          </label>
          <div className="space-y-2">
            <label className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Name</label>
            <input
              type="text"
              value={form.values.name}
              onChange={(event) => { onFieldChange(form.key, 'name', event.target.value); }}
              className={inputLargeClassName}
            />
          </div>
          <div className="space-y-2">
            <label className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Tagline</label>
            <input
              type="text"
              value={form.values.tagline}
              onChange={(event) => { onFieldChange(form.key, 'tagline', event.target.value); }}
              className={inputLargeClassName}
            />
          </div>
          <div className="space-y-2">
            <label className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Description</label>
            <Textarea
              value={form.values.description}
              onChange={(event) => { onFieldChange(form.key, 'description', event.target.value); }}
              rows={3}
              className={textareaLargeClassName}
            />
          </div>

          <div className={`${surfacePanelClassName} space-y-4`}>
            <div>
              <p className="text-sm font-semibold text-app-foreground">Catalog metadata</p>
              <p className="mt-1 text-xs text-app-muted-foreground">Control how this app is positioned and launched from the Business Suite catalog. These fields stay editable while the app is disabled.</p>
            </div>
            <div className="grid gap-4 md:grid-cols-2">
              <div className="space-y-2">
                <label className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Web app URL</label>
                <input
                  type="url"
                  value={form.values.webUrl}
                  onChange={(event) => { onFieldChange(form.key, 'webUrl', event.target.value); }}
                  className={inputLargeClassName}
                  placeholder="/app/web-console"
                  data-testid={`download-web-url-${form.key}`}
                />
              </div>
              <div className="space-y-2">
                <label className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Catalog status</label>
                <input
                  type="text"
                  value={form.values.catalogStatus}
                  onChange={(event) => { onFieldChange(form.key, 'catalogStatus', event.target.value); }}
                  className={inputLargeClassName}
                  placeholder="planned, enabling, or live"
                  data-testid={`download-catalog-status-${form.key}`}
                />
              </div>
            </div>
            <div className="space-y-2">
              <label className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Feature gates</label>
              <input
                type="text"
                value={form.values.featureGates}
                onChange={(event) => { onFieldChange(form.key, 'featureGates', event.target.value); }}
                className={inputLargeClassName}
                placeholder="subscription, ai_credits"
                data-testid={`download-feature-gates-${form.key}`}
              />
              <p className="text-xs text-app-muted-foreground">Comma-separated keys used by the app’s entitlement and credit UX. Enforcement remains owned by the app and LPBS.</p>
            </div>
            <label className="flex items-start gap-3 text-sm text-app-muted-foreground">
              <input
                type="checkbox"
                checked={form.values.agentPlugin}
                onChange={(event) => { onFieldChange(form.key, 'agentPlugin', event.target.checked); }}
                className="mt-0.5 rounded border-app-foreground/20 bg-transparent text-app-success focus:ring-app-success"
                data-testid={`download-agent-plugin-${form.key}`}
              />
              <span>
                <span className="block font-medium text-app-foreground">Agent-facing plugin capability</span>
                <span className="mt-1 block text-xs text-app-muted-foreground">Marks this entry as suitable for Scenario to Plugin publication and agent discovery.</span>
              </span>
            </label>
          </div>

          {/* App Images Section */}
          <div className={`space-y-4 ${surfacePanelClassName}`}>
            <div className="flex items-center gap-2 text-sm font-semibold text-app-foreground">
              <ImageIcon className="h-4 w-4 text-app-primary" />
              App Images
            </div>
            <div className="grid gap-4 md:grid-cols-2">
              <div className="space-y-2">
                <label className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Icon</label>
                <p className="text-xs text-app-muted-foreground mb-2">Small icon shown in the download section (recommended: 128x128px)</p>
                <ImageUploader
                  value={form.values.iconUrl}
                  onChange={(url) => { onFieldChange(form.key, 'iconUrl', url ?? ''); }}
                  category="general"
                  placeholder="No icon set"
                  uploadLabel="Upload icon"
                  previewSize="md"
                  allowUrlInput
                  clearable
                />
              </div>
              <div className="space-y-2">
                <label className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Screenshot</label>
                <p className="text-xs text-app-muted-foreground mb-2">Preview image shown in expanded view (recommended: 1280x720px)</p>
                <ImageUploader
                  value={form.values.screenshotUrl}
                  onChange={(url) => { onFieldChange(form.key, 'screenshotUrl', url ?? ''); }}
                  category="general"
                  placeholder="No screenshot set"
                  uploadLabel="Upload screenshot"
                  previewSize="lg"
                  allowUrlInput
                  clearable
                />
              </div>
            </div>
          </div>

          <div className="space-y-2">
            <label className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Install overview</label>
            <Textarea
              value={form.values.installOverview}
              onChange={(event) => { onFieldChange(form.key, 'installOverview', event.target.value); }}
              rows={3}
              className={textareaLargeClassName}
            />
          </div>
          <div className="space-y-2">
            <label className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Install steps (one per line)</label>
            <Textarea
              value={form.values.installSteps}
              onChange={(event) => { onFieldChange(form.key, 'installSteps', event.target.value); }}
              rows={4}
              className={textareaLargeClassName}
            />
          </div>
        </div>

        <div className={`${surfacePanelClassName} space-y-4`}>
          <div>
            <p className="text-sm font-semibold text-app-foreground">Signing notice</p>
            <p className="mt-1 text-xs text-app-muted-foreground">Shown where a download actually happens, never on the marketing page. Use it for preview builds that are not code-signed yet. Each installer card below can override or hide this default.</p>
          </div>
          <label className="flex items-start gap-3 text-sm text-app-muted-foreground">
            <input
              type="checkbox"
              checked={form.values.signingNoticeEnabled}
              onChange={(event) => { onFieldChange(form.key, 'signingNoticeEnabled', event.target.checked); }}
              className="mt-0.5 rounded border-app-foreground/20 bg-transparent text-app-success focus:ring-app-success"
              data-testid={`download-signing-notice-enabled-${form.key}`}
            />
            <span>
              <span className="block font-medium text-app-foreground">Show as the default for every platform</span>
              <span className="mt-1 block text-xs text-app-muted-foreground">Needs a title and body to appear. A per-platform override can replace or hide it.</span>
            </span>
          </label>
          {form.values.signingNoticeEnabled && (
            <SigningNoticeEditor
              idPrefix={`${form.key}-app-notice`}
              title={form.values.signingNoticeTitle}
              body={form.values.signingNoticeBody}
              linkLabel={form.values.signingNoticeLinkLabel}
              linkUrl={form.values.signingNoticeLinkUrl}
              severity={form.values.signingNoticeSeverity}
              onChange={(field, value) => { onFieldChange(form.key, field, value); }}
            />
          )}
        </div>

        <div className="space-y-3">
          <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Mobile store links</p>
          <div className="grid gap-4 md:grid-cols-2">
            <DownloadStorefrontFields
              title="Apple App Store"
              enabled={form.values.appleEnabled}
              onEnabledChange={(value) => { onFieldChange(form.key, 'appleEnabled', value); }}
              labelValue={form.values.appleLabel}
              urlValue={form.values.appleUrl}
              badgeValue={form.values.appleBadge}
              onLabelChange={(value) => { onFieldChange(form.key, 'appleLabel', value); }}
              onUrlChange={(value) => { onFieldChange(form.key, 'appleUrl', value); }}
              onBadgeChange={(value) => { onFieldChange(form.key, 'appleBadge', value); }}
            />
            <DownloadStorefrontFields
              title="Google Play"
              enabled={form.values.googleEnabled}
              onEnabledChange={(value) => { onFieldChange(form.key, 'googleEnabled', value); }}
              labelValue={form.values.googleLabel}
              urlValue={form.values.googleUrl}
              badgeValue={form.values.googleBadge}
              onLabelChange={(value) => { onFieldChange(form.key, 'googleLabel', value); }}
              onUrlChange={(value) => { onFieldChange(form.key, 'googleUrl', value); }}
              onBadgeChange={(value) => { onFieldChange(form.key, 'googleBadge', value); }}
            />
          </div>
        </div>

        <div className="space-y-3">
          <div className="flex items-center justify-between">
            <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">Desktop installers</p>
            {!form.isNew && (
              <Button
                variant="outline"
                size="sm"
                onClick={() => { onManageDownloads(form.values.appKey); }}
                className="gap-2 text-app-primary border-app-primary/30 hover:bg-app-primary/10"
              >
                <Upload className="h-3.5 w-3.5" />
                Manage Downloads
                <ArrowRight className="h-3.5 w-3.5" />
              </Button>
            )}
          </div>
          <div className="grid gap-4 md:grid-cols-3">
            {PLATFORM_KEYS.map((platformKey) => {
              const platform = form.values.platforms[platformKey];
              const isDisabled = !platform.enabled;
              const hasArtifact = platform.artifactSource === 'managed' && platform.artifactId;
              const formatBytes = (bytes: number) => {
                if (bytes === 0) return '0 B';
                const k = 1024;
                const sizes = ['B', 'KB', 'MB', 'GB'];
                const i = Math.floor(Math.log(bytes) / Math.log(k));
                return `${String(parseFloat((bytes / Math.pow(k, i)).toFixed(1)))} ${sizes[i] ?? 'B'}`;
              };
              return (
                <div
                  key={`${form.key}-${platformKey}`}
                  className={`space-y-3 rounded-2xl border p-4 transition-opacity ${
                    platform.enabled
                      ? 'border-app-foreground/10 bg-surface-darker'
                      : 'border-app-foreground/5 bg-surface-darker/50 opacity-60'
                  }`}
                >
                  <div className="flex items-center justify-between">
                    <div className="flex items-center gap-2">
                      <p className="text-sm font-semibold text-app-foreground">{platformKey.toUpperCase()}</p>
                      {platform.releaseVersion && platform.enabled && (
                        <span className="rounded-full bg-app-accent/20 px-2 py-0.5 text-xs text-app-accent">
                          v{platform.releaseVersion}
                        </span>
                      )}
                    </div>
                    <label className="flex items-center gap-2 text-xs text-app-muted-foreground">
                      <input
                        type="checkbox"
                        checked={platform.enabled}
                        onChange={(event) =>
                          { onPlatformChange(form.key, platformKey, 'enabled', event.target.checked); }
                        }
                        className="rounded border-app-foreground/20 bg-transparent text-app-success focus:ring-app-success"
                      />
                      Enabled
                    </label>
                  </div>

                  {/* Artifact summary for managed source */}
                  {platform.artifactSource === 'managed' && hasArtifact && platform.artifactFilename && (
                    <div className="rounded-lg bg-app-success/10 border border-app-success/20 p-2.5 space-y-1">
                      <div className="flex items-center gap-2">
                        <Star className="h-3.5 w-3.5 text-app-success" />
                        <span className="text-xs font-medium text-app-success">Current artifact</span>
                      </div>
                      <p className="text-xs text-app-muted-foreground truncate" title={platform.artifactFilename}>
                        {platform.artifactFilename}
                      </p>
                      <div className="flex flex-wrap gap-2 text-xs text-app-muted-foreground">
                        {platform.artifactSizeBytes && (
                          <span>{formatBytes(platform.artifactSizeBytes)}</span>
                        )}
                        {platform.artifactCount && platform.artifactCount > 1 && (
                          <span className="text-app-primary">
                            {platform.artifactCount} version{platform.artifactCount !== 1 ? 's' : ''} available
                          </span>
                        )}
                      </div>
                    </div>
                  )}

                  <div className="space-y-2">
                    <label className="text-xs text-app-muted-foreground">Source</label>
                    <select
                      value={platform.artifactSource}
                      disabled={isDisabled}
                      onChange={(event) => {
                        const nextValue = event.target.value;
                        if (isArtifactSource(nextValue)) {
                          onPlatformChange(form.key, platformKey, 'artifactSource', nextValue);
                        }
                      }}
                      className="w-full rounded-lg border border-app-foreground/10 bg-transparent px-3 py-2 text-sm text-app-foreground disabled:opacity-50"
                    >
                      <option value="managed">Managed artifact (recommended)</option>
                      <option value="direct">External URL (advanced)</option>
                    </select>
                  </div>
                  {platform.artifactSource === 'direct' ? (
                    <div className="space-y-2">
                      <label className="text-xs text-app-muted-foreground">Artifact URL</label>
                      <input
                        type="text"
                        value={platform.artifactUrl}
                        disabled={isDisabled}
                        onChange={(event) =>
                          { onPlatformChange(form.key, platformKey, 'artifactUrl', event.target.value); }
                        }
                        className="w-full rounded-lg border border-app-foreground/10 bg-transparent px-3 py-2 text-sm text-app-foreground disabled:opacity-50"
                        placeholder="https://example.com/app.exe"
                      />
                    </div>
                  ) : (
                    <div className="space-y-2">
                      {!hasArtifact && (
                        <p className="text-xs text-app-warning">
                          No artifact set. Use "Manage Downloads" to upload and apply one.
                        </p>
                      )}
                    </div>
                  )}
                  <div className="space-y-2">
                    <label className="text-xs text-app-muted-foreground">Release version</label>
                    <input
                      type="text"
                      value={platform.releaseVersion}
                      disabled={isDisabled}
                      onChange={(event) =>
                        { onPlatformChange(form.key, platformKey, 'releaseVersion', event.target.value); }
                      }
                      className="w-full rounded-lg border border-app-foreground/10 bg-transparent px-3 py-2 text-sm text-app-foreground disabled:opacity-50"
                      placeholder="e.g. 2.1.0"
                    />
                  </div>
                  <div className="space-y-2">
                    <label className="text-xs text-app-muted-foreground">Release notes</label>
                    <Textarea
                      value={platform.releaseNotes}
                      disabled={isDisabled}
                      onChange={(event) =>
                        { onPlatformChange(form.key, platformKey, 'releaseNotes', event.target.value); }
                      }
                      rows={2}
                      className="w-full bg-transparent text-sm disabled:opacity-50"
                      placeholder="What's new in this version..."
                    />
                  </div>
                  <div className="space-y-2">
                    <label className="flex items-center gap-2 text-xs text-app-muted-foreground">
                      <input
                        type="checkbox"
                        checked={platform.requiresEntitlement}
                        disabled={isDisabled}
                        onChange={(event) =>
                          { onPlatformChange(form.key, platformKey, 'requiresEntitlement', event.target.checked); }
                        }
                        className="rounded border-app-foreground/20 bg-transparent text-app-success focus:ring-app-success disabled:opacity-50"
                      />
                      Requires entitlement
                    </label>
                  </div>
                  <div className="space-y-2 border-t border-app-foreground/5 pt-3">
                    <label className="text-xs text-app-muted-foreground" htmlFor={`${form.key}-${platformKey}-notice-mode`}>Signing notice</label>
                    <select
                      id={`${form.key}-${platformKey}-notice-mode`}
                      value={platform.signingNoticeMode}
                      disabled={isDisabled}
                      onChange={(event) => { onPlatformChange(form.key, platformKey, 'signingNoticeMode', event.target.value); }}
                      className="w-full rounded-lg border border-app-foreground/10 bg-transparent px-3 py-2 text-sm text-app-foreground disabled:opacity-50"
                    >
                      <option value="inherit">Inherit app default</option>
                      <option value="override">Custom for this platform</option>
                      <option value="hide">Hide for this platform</option>
                    </select>
                    {platform.signingNoticeMode === 'override' && (
                      <SigningNoticeEditor
                        idPrefix={`${form.key}-${platformKey}-notice`}
                        title={platform.signingNoticeTitle}
                        body={platform.signingNoticeBody}
                        linkLabel={platform.signingNoticeLinkLabel}
                        linkUrl={platform.signingNoticeLinkUrl}
                        severity={platform.signingNoticeSeverity}
                        disabled={isDisabled}
                        onChange={(field, value) => { onPlatformChange(form.key, platformKey, field, value); }}
                      />
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <Button
            onClick={() => { void onSave(form.key); }}
            disabled={form.saving || !dirty}
            className="gap-2"
            data-testid={`download-save-${form.key}`}
          >
            {form.saving ? (
              <>
                <RefreshCw className="h-4 w-4 animate-spin" />
                Saving…
              </>
            ) : (
              <>
                <Save className="h-4 w-4" />
                Save
              </>
            )}
          </Button>
          <Button
            variant="outline"
            onClick={() => { onReset(form.key); }}
            disabled={!dirty}
            data-testid={`download-reset-${form.key}`}
          >
            Reset
          </Button>
          {form.lastSavedAt && (
            <div className="flex items-center gap-1 text-xs text-app-success">
              <CheckCircle2 className="h-4 w-4" />
              Saved {new Date(form.lastSavedAt).toLocaleTimeString()}
            </div>
          )}
          {form.error && (
            <div className="flex items-center gap-1 text-xs text-app-danger">
              <AlertCircle className="h-4 w-4" />
              {form.error}
            </div>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
