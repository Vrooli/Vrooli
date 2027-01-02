import { useEffect } from 'react';
import { AdminLayout } from '../components/AdminLayout';
import { PageHeader } from '../components/PageHeader';
import { FormSection } from '../components/FormSection';
import { AdminCallout } from '../components/AdminCallout';
import { LAYOUT } from '../config/layout.constants';
import { Card, CardContent } from '../../../shared/ui/card';
import { Button } from '../../../shared/ui/button';
import { Input } from '../../../shared/ui/input';
import { Label } from '../../../shared/ui/label';
import { useNotifications } from '../../../shared/ui/useNotifications';
import { Gauge, Save, Infinity as InfinityIcon, DollarSign, Zap } from 'lucide-react';
import { formatDollars } from '../../../shared/api';
import { useTierLimitsForm } from '../hooks/useTierLimitsForm';

export function TierLimitsSettings() {
  const { addToast } = useNotifications();

  const {
    limits,
    creditWarnings,
    loading,
    saving,
    editedValues,
    toasts,
    handleSave,
    updateEditedValue,
    resetToDefaults,
    doubleAllLimits,
    clearToasts,
    getEditKey,
    getTierLabel,
    getTierColor,
    findAICreditsLimit,
    isUnlimitedValue,
    TIER_OPTIONS,
  } = useTierLimitsForm();

  // Forward toasts from hook to toast context
  useEffect(() => {
    toasts.forEach((toast) => {
      addToast(toast);
    });
    if (toasts.length > 0) {
      clearToasts();
    }
  }, [toasts, addToast, clearToasts]);

  return (
    <AdminLayout maxWidth="default">
      <div className={LAYOUT.pageSpacing}>
        <PageHeader
          title="Tier Limits"
          description="Configure AI credit limits for each subscription tier"
          icon={Gauge}
          iconBgClass="bg-app-accent/10"
          iconColorClass="text-app-accent"
          testId="tierlimits-header"
        />

        <AdminCallout
          type="info"
          title="Understanding Credit Limits"
          message='Credits are shared across all Vrooli apps. Enter the monthly dollar value of AI usage each tier should receive. The system converts this to internal units for precise tracking. Set to "unlimited" for business tier or during promotions.'
        />

        {!loading && !creditWarnings && (
          <AdminCallout type="warning" title="Paid credit checks unavailable"
            message="Verify account and app limits before offering paid credits." />
        )}
        {!loading && Object.entries(creditWarnings ?? {}).map(([tier, message]) => (
          <AdminCallout key={tier} type="warning" title={getTierLabel(tier) + ' credit limits'} message={message} />
        ))}
        {loading ? (
          <div className="text-center py-8 text-app-muted-foreground">Loading tier limits...</div>
        ) : Object.keys(limits).length === 0 ? (
          <Card className={`${LAYOUT.card.base} border-dashed`}>
            <CardContent className="pt-6 text-center">
              <Gauge className="h-12 w-12 text-app-muted-foreground mx-auto mb-4" />
              <p className="text-app-muted-foreground">No tier limits configured</p>
            </CardContent>
          </Card>
        ) : (
          <div className={LAYOUT.sectionSpacing}>
            <FormSection
              title="AI Credits (Cost-Based)"
              description="Monthly AI usage limit per tier, measured in dollar value"
              icon={DollarSign}
              iconColorClass="text-app-accent"
            >
              <div className="grid gap-4">
                {TIER_OPTIONS.map((tierOption) => {
                  const tierID = tierOption.value;
                  const aiCreditsLimit = findAICreditsLimit(limits[tierID]);

                  if (!aiCreditsLimit) return null;

                  const editKey = getEditKey(tierID, 'ai_credits');
                  const isEdited = editedValues[editKey] !== undefined;
                  const currentValue = aiCreditsLimit.limit_value;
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
                              formatDollars(currentValue, aiCreditsLimit.cost_multiplier)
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
                            <DollarSign className="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-app-muted-foreground" />
                            <Input
                              id={editKey}
                              type="text"
                              value={
                                editedValues[editKey] ??
                                (isUnlimited
                                  ? 'unlimited'
                                  : aiCreditsLimit.display_dollars?.toFixed(2) ?? '0')
                              }
                              onChange={(e) => { updateEditedValue(editKey, e.target.value); }}
                              className="w-32 pl-8"
                              placeholder="0.00"
                            />
                          </div>
                        </div>
                        <Button
                          size="sm"
                          onClick={() => { void handleSave(tierID, aiCreditsLimit); }}
                          disabled={!isEdited || saving === editKey}
                          className="gap-1"
                        >
                          <Save className="h-4 w-4" />
                          {saving === editKey ? 'Saving...' : 'Save'}
                        </Button>
                      </div>
                    </div>
                  );
                })}
              </div>
            </FormSection>

            <FormSection
              title="Quick Actions"
              description="Bulk operations for tier limits"
              icon={Zap}
              iconColorClass="text-app-warning"
            >
              <div className="flex flex-wrap gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  onClick={resetToDefaults}
                >
                  Reset to Defaults
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={doubleAllLimits}
                >
                  Double All Limits
                </Button>
              </div>
            </FormSection>
          </div>
        )}
      </div>
    </AdminLayout>
  );
}
