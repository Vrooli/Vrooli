import { AdminLayout } from '../components/AdminLayout';
import { useActionDialogs } from '../../../shared/ui/ActionDialogProvider';
import { PageHeader } from '../components/PageHeader';
import { FormSection } from '../components/FormSection';
import { FormField } from '../components/FormField';
import { inputClassName } from '../components/formFieldClasses';
import { AdminCallout } from '../components/AdminCallout';
import { LAYOUT } from '../config/layout.constants';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '../../../shared/ui/card';
import { Button } from '../../../shared/ui/button';
import { Input } from '../../../shared/ui/input';
import { Label } from '../../../shared/ui/label';
import { useNotifications } from '../../../shared/ui/useNotifications';
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1';
import { AppWindow, Save, Infinity as InfinityIcon, DollarSign, Plus, Trash2 } from 'lucide-react';
import { formatDollars, TIER_OPTIONS } from '../../../shared/api';
import {
  getEditKey,
  getTierLabel,
  getTierColor,
  isUnlimitedValue,
} from '../../../shared/lib/tierUtils';
import { useAppLimitsForm } from '../hooks/useAppLimitsForm';
import {
  getAppMeterKind,
} from '../services/appLimits.service';

export function AppLimitsSettings() {
  const { requestConfirmation } = useActionDialogs();
  const { addToast } = useNotifications();
  const {
    appKeys,
    loadFailed,
    refreshLimits,
    selectedApp,
    limits,
    newLimit,
    limitKeys,
    loading,
    saving,
    showAddLimit,
    setSelectedApp,
    setEditedValue,
    setNewLimit,
    setShowAddLimit,
    handleSave,
    handleAddLimit,
    handleDeleteLimit,
    resetNewLimitForm,
    getEditedOrDisplayValue,
    isEdited,
  } = useAppLimitsForm();

  const onSave = async (tierID: string, limit: typeof limits[string][number]) => {
    const result = await handleSave(tierID, limit);
    addToast({ type: result.success ? 'success' : 'error', message: result.message });
  };

  const onAddLimit = async () => {
    const result = await handleAddLimit();
    addToast({ type: result.success ? 'success' : 'error', message: result.message });
  };

  const onDeleteLimit = async (tierID: string, limitKey: string) => {
    if (!await requestConfirmation({ title: 'Delete limit?', message: `Delete the ${limitKey} limit for ${selectedApp} on tier ${tierID}?`, danger: true })) return;
    const result = await handleDeleteLimit(tierID, limitKey);
    addToast({ type: result.success ? 'success' : 'error', message: result.message });
  };

  return (
    <AdminLayout maxWidth="default">
      <div className={LAYOUT.pageSpacing}>
        <PageHeader
          title="App Limits"
          description="Configure per-app limits for each subscription tier"
          icon={AppWindow}
          iconBgClass="bg-app-danger/10"
          iconColorClass="text-app-danger"
          testId="applimits-header"
        />

        {appKeys.length > 0 && (
          <FormField label="Application" htmlFor="metered-app">
            <select
              id="metered-app"
              value={selectedApp}
              className={inputClassName}
              disabled={saving !== null || loading}
              onChange={(event) => { setSelectedApp(event.target.value); }}
            >
              {appKeys.map((key) => <option key={key} value={key}>{key}</option>)}
            </select>
          </FormField>
        )}

        <AdminCallout
          type="info"
          title="Understanding App Limits"
          message="App limits allow you to set specific restrictions for individual applications beyond the global AI credit limits. Cost limits use dollars and count quotas use whole units. Limits with an unspecified meter kind must be classified before they can be edited."
        />

        {loading ? (
          <div className="text-center py-8 text-app-muted-foreground">Loading app limits...</div>
        ) : loadFailed ? (
          <div role="alert" className="flex items-center gap-3">
            Could not load application limits.
            <Button variant="outline" onClick={() => { void refreshLimits(); }}>Retry</Button>
          </div>
        ) : !selectedApp ? (
          <p>No applications have registered a meter or a limit.</p>
        ) : limitKeys.size === 0 ? (
          <Card className={`${LAYOUT.card.base} border-dashed`}>
            <CardContent className="pt-6 text-center">
              <AppWindow className="h-12 w-12 text-app-muted-foreground mx-auto mb-4" />
              <p className="text-app-muted-foreground mb-4">
                No app-specific limits configured for {selectedApp}
              </p>
              <Button onClick={() => { setShowAddLimit(true); }} className="gap-2">
                <Plus className="h-4 w-4" />
                Add First Limit
              </Button>
            </CardContent>
          </Card>
        ) : (
          <div className={LAYOUT.sectionSpacing}>
            <Button disabled={saving !== null} onClick={() => { setShowAddLimit(true); }} className="gap-2">
              <Plus className="h-4 w-4" />
              Add Limit
            </Button>
            {Array.from(limitKeys).map((limitKey) => (
              <FormSection
                key={limitKey}
                title={limitKey.replace(/_/g, ' ')}
                description={`Per-tier limits for ${limitKey}`}
                icon={DollarSign}
                iconColorClass="text-app-accent"
                className="capitalize"
              >
                  <div className="grid gap-4">
                    {TIER_OPTIONS.map((tierOption) => {
                      const tierID = tierOption.value;
                      const tierLimits = limits[tierID] || [];
                      const limit = tierLimits.find((l) => l.limit_key === limitKey);

                      if (!limit) return null;

                      const editKey = getEditKey(tierID, limitKey);
                      const meterKind = getAppMeterKind(limit);
                      const currentValue = limit.limit_value;
                      const isUnlimited = isUnlimitedValue(currentValue);

                      return (
                        <div
                          key={tierID}
                          className="flex items-center justify-between p-4 bg-app-surface/50 rounded-lg border border-app-border"
                        >
                          <div className="flex items-center gap-4">
                            <div className={`font-medium ${getTierColor(tierID)}`}>
                              {getTierLabel(tierID)}
                            </div>
                            <div className="text-sm text-app-muted-foreground">
                              Current:{' '}
                              <span className="text-app-foreground">
                                {isUnlimited ? (
                                  <span className="flex items-center gap-1">
                                    <InfinityIcon className="h-4 w-4" /> Unlimited
                                  </span>
                                ) : (
                                  meterKind === null ? 'Meter kind required' : meterKind === 'count_based' ? `${currentValue.toLocaleString()} units` : formatDollars(currentValue, limit.cost_multiplier)
                                )}
                              </span>
                              /month
                            </div>
                          </div>
                          <div className="flex items-center gap-2">
                            <div className="flex items-center gap-2">
                              <Label htmlFor={editKey} className="sr-only">
                                Limit
                              </Label>
                              <div className="relative">
                                {meterKind === 'cost_based' && <DollarSign className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-app-muted-foreground" />}
                                <Input
                                  id={editKey}
                                  type="text"
                                  value={getEditedOrDisplayValue(editKey, limit)}
                                  onChange={(e) => { setEditedValue(editKey, e.target.value); }}
                                  className={meterKind === 'cost_based' ? 'w-32 pl-8' : 'w-32'}
                                  disabled={meterKind === null || saving !== null}
                                  placeholder={meterKind === 'count_based' ? '0' : '0.00'}
                                />
                              </div>
                            </div>
                            <Button
                              size="sm"
                              onClick={() => { void onSave(tierID, limit); }}
                              disabled={meterKind === null || !isEdited(editKey) || saving !== null}
                              className="gap-1"
                            >
                              <Save className="h-4 w-4" />
                              {saving === editKey ? 'Saving...' : 'Save'}
                            </Button>
                            <Button
                              size="sm"
                              variant="destructive"
                              aria-label={`Delete ${limitKey} limit for ${getTierLabel(tierID)}`}
                              onClick={() => { void onDeleteLimit(tierID, limitKey); }}
                              disabled={saving !== null}
                            >
                              <Trash2 className="h-4 w-4" />
                            </Button>
                          </div>
                        </div>
                      );
                    })}
                  </div>
              </FormSection>
            ))}

            {/* Add New Limit Button */}
            <Button onClick={() => { setShowAddLimit(true); }} variant="outline" className="gap-2 w-full">
              <Plus className="h-4 w-4" />
              Add New Limit Type
            </Button>
          </div>
        )}

        {/* Add Limit Modal */}
        {showAddLimit && (
          <ResponsiveDialog
            open
            onClose={() => { setShowAddLimit(false); resetNewLimitForm(); }}
            title="Add New Limit"
            subheader={`Create a new app-specific limit for ${selectedApp}`}
            closeLabel="Close limit form"
            size="md"
            contentClassName={LAYOUT.contentSpacing}
          >
                <FormField label="Tier" htmlFor="new-tier">
                  <select
                    id="new-tier"
                    value={newLimit.tier_id}
                    onChange={(e) => { setNewLimit({ tier_id: e.target.value }); }}
                    className={inputClassName}
                  >
                    {TIER_OPTIONS.map((tier) => (
                      <option key={tier.value} value={tier.value}>
                        {tier.label}
                      </option>
                    ))}
                  </select>
                </FormField>
                <FormField
                  label="Limit Key"
                  htmlFor="new-limit-key"
                  helpText="Use the exact cost meter key registered by the application."
                >
                  <input
                    id="new-limit-key"
                    value={newLimit.limit_key}
                    onChange={(e) => { setNewLimit({ limit_key: e.target.value }); }}
                    placeholder="e.g., ai_credits"
                    className={inputClassName}
                  />
                </FormField>
                <FormField
                  label="Dollar Value"
                  htmlFor="new-display-dollars"
                  helpText='Enter "unlimited" or -1 for no limit'
                >
                  <div className="relative">
                    <DollarSign className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-app-muted-foreground" />
                    <input
                      id="new-display-dollars"
                      type="text"
                      value={newLimit.display_dollars}
                      onChange={(e) => { setNewLimit({ display_dollars: e.target.value }); }}
                      placeholder="0.00"
                      className={`${inputClassName} pl-8`}
                    />
                  </div>
                </FormField>
                <div className="flex gap-2 justify-end pt-4">
                  <Button
                    variant="outline"
                    onClick={() => {
                      setShowAddLimit(false);
                      resetNewLimitForm();
                    }}
                  >
                    Cancel
                  </Button>
                  <Button onClick={() => { void onAddLimit(); }} disabled={saving !== null}>
                    {saving === 'new' ? 'Creating...' : 'Create Limit'}
                  </Button>
                </div>
          </ResponsiveDialog>
        )}
      </div>
    </AdminLayout>
  );
}
