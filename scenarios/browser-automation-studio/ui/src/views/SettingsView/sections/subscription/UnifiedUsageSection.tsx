import { Sparkles, Calendar, TrendingUp } from 'lucide-react';
import { useEntitlementStore, useAICredits } from '@stores/entitlementStore';
import { UsageMeter } from '@shared/ui';
import { formatDistanceToNow } from 'date-fns';

export function UnifiedUsageSection() {
  const { status } = useEntitlementStore();
  const aiCredits = useAICredits();

  if (!status) {
    return null;
  }

  const aiIsUnlimited = aiCredits.isUnlimited;

  // Calculate days until reset
  const resetDate = aiCredits.resetDate ? new Date(aiCredits.resetDate) : null;
  const daysUntilReset = resetDate ? formatDistanceToNow(resetDate, { addSuffix: false }) : null;

  // Calculate usage percentages for warnings
  const aiPercentage = aiCredits.percentUsed;

  const showAIWarning = aiCredits.hasAccess && !aiIsUnlimited && aiPercentage >= 80;
  const aiLimitReached = aiCredits.hasAccess && !aiIsUnlimited && aiCredits.remaining === 0;

  return (
    <div className="space-y-4">
      <div>
        <h3 className="text-lg font-medium text-surface flex items-center gap-2">
          <TrendingUp size={20} className="text-flow-accent" />
          Current Period Usage
        </h3>
        <p className="text-sm text-[color:var(--color-neutral-gray-400)] mt-1">
          Track your AI credits for the current billing period.
        </p>
      </div>

      <div className="rounded-xl border border-[color:var(--color-neutral-gray-700)] bg-[color:var(--color-neutral-gray-800)]/50 p-6">
        <div className="space-y-6">
          <div className="space-y-3">
            <div className="flex items-center gap-2">
              <Sparkles size={16} className="text-[color:var(--color-accent-purple-400)]" />
              <span className="text-sm font-medium text-[color:var(--color-neutral-gray-300)]">AI Credits</span>
            </div>
            {aiCredits.hasAccess ? (
              <>
                <UsageMeter
                  used={aiCredits.used}
                  limit={aiCredits.limit}
                  size="md"
                />
                <div className="flex justify-between text-xs text-[color:var(--color-neutral-gray-400)]">
                  <span>{aiCredits.used} used</span>
                  <span>{aiIsUnlimited ? 'Unlimited' : `${aiCredits.remaining} remaining`}</span>
                </div>
              </>
            ) : (
              <div className="text-sm text-[color:var(--color-neutral-gray-500)] italic">
                AI features not available on your plan
              </div>
            )}
          </div>

          {/* Reset Date */}
          {resetDate && (
            <div className="flex items-center justify-center gap-2 text-sm text-[color:var(--color-neutral-gray-400)] pt-2 border-t border-[color:var(--color-neutral-gray-700)]">
              <Calendar size={14} />
              <span>
                Resets {daysUntilReset} ({resetDate.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' })})
              </span>
            </div>
          )}

          {/* Warning Messages */}
          {aiLimitReached && (
            <div className="flex items-center gap-2 p-3 rounded-lg bg-[color:var(--color-danger-red-900)]/20 border border-[color:var(--color-danger-red-800)]/50 text-[color:var(--color-danger-red-400)] text-sm">
              <Sparkles size={16} />
              You&apos;ve used all your AI credits. Upgrade for more AI features.
            </div>
          )}

          {showAIWarning && !aiLimitReached && (
            <div className="flex items-center gap-2 p-3 rounded-lg bg-[color:var(--color-warning-amber-900)]/20 border border-[color:var(--color-warning-amber-800)]/50 text-[color:var(--color-warning-amber-400)] text-sm">
              <Sparkles size={16} />
              You&apos;re approaching your AI credit limit ({aiPercentage}% used).
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

export default UnifiedUsageSection;
