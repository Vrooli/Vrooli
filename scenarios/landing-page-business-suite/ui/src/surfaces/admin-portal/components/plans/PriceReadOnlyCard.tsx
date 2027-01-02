import { Eye, EyeOff, Star } from 'lucide-react';
import { cn } from '../../../../shared/lib/utils';
import { Card, CardContent } from '../../../../shared/ui/card';
import { normalizeInterval, getIntervalLabel, type PriceFormState } from '../../services/pricing.service';
import type { PlanOption } from '../../../../shared/api';

export interface PriceReadOnlyCardProps {
  price: PlanOption;
  formState: PriceFormState;
}

export function PriceReadOnlyCard({ price, formState }: PriceReadOnlyCardProps) {
  const demoPlan = formState.demo;
  const isEnabled = formState.values.displayEnabled;
  const isHighlighted = formState.values.highlight;
  const currencyLabel = price.currency ? price.currency.toUpperCase() : 'USD';

  return (
    <Card className={cn('border-app-foreground/10 bg-app-surface/40 shadow-none', !isEnabled && 'opacity-70')}>
      <CardContent className="p-4">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-3 min-w-0">
            <div
              className={cn(
                'flex h-8 w-8 items-center justify-center rounded-lg',
                isEnabled ? 'bg-app-success/10' : 'bg-app-surface/10'
              )}
            >
              {isEnabled ? (
                <Eye className="h-4 w-4 text-app-success" />
              ) : (
                <EyeOff className="h-4 w-4 text-app-muted-foreground" />
              )}
            </div>
            <div className="min-w-0">
              <div className="flex items-center gap-2">
                <span className="font-medium text-app-foreground truncate">{price.plan_name}</span>
                {isHighlighted && (
                  <Star className="h-3.5 w-3.5 text-app-warning fill-app-warning flex-shrink-0" />
                )}
              </div>
              <div className="flex flex-wrap items-center gap-2 text-xs text-app-muted-foreground">
                <span>{getIntervalLabel(normalizeInterval(price.billing_interval))}</span>
                <span>·</span>
                <span>{currencyLabel}</span>
                {price.stripe_price_id && (
                  <>
                    <span>·</span>
                    <span className="font-mono text-app-muted-foreground truncate max-w-[120px]">
                      {price.stripe_price_id}
                    </span>
                  </>
                )}
              </div>
            </div>
          </div>
          <div className="flex items-center gap-2 flex-shrink-0">
            <span
              className={cn(
                'inline-flex items-center rounded-full px-2 py-0.5 text-xs',
                demoPlan
                  ? 'border border-app-warning/50 bg-app-warning/10 text-app-warning'
                  : isEnabled
                    ? 'bg-app-success/10 text-app-success'
                    : 'bg-app-surface/10 text-app-muted-foreground'
              )}
            >
              {demoPlan ? 'Demo' : isEnabled ? 'Visible' : 'Hidden'}
            </span>
          </div>
        </div>
      </CardContent>
    </Card>
  );
}
