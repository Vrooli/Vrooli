import { useState, useEffect } from 'react';
import { Tag } from 'lucide-react';
import { Dialog } from '@vrooli/react-component-library/Dialog/1';
import { FormField } from '../FormField';
import { inputClassName } from '../formFieldClasses';
import { AdminCallout } from '../AdminCallout';
import type { StripeCoupon } from '../../../../shared/api/billing';
import { OverlayActionBar } from '@vrooli/react-component-library/OverlayActionBar/1';

interface EditCouponModalProps {
  coupon: StripeCoupon | null;
  isOpen: boolean;
  onClose: () => void;
  onSave: (couponId: string, name: string) => Promise<{ success: boolean; error?: string }>;
  saving: boolean;
}

/**
 * Format discount amount for display
 */
function formatDiscount(coupon: StripeCoupon): string {
  if (coupon.percent_off != null) {
    return `${String(coupon.percent_off)}% off`;
  }
  if (coupon.amount_off != null) {
    const currency = (coupon.currency || 'usd').toUpperCase();
    const amount = coupon.amount_off / 100;
    return `$${amount.toFixed(2)} ${currency} off`;
  }
  return 'Unknown discount';
}

export function EditCouponModal({
  coupon,
  isOpen,
  onClose,
  onSave,
  saving,
}: EditCouponModalProps) {
  const [name, setName] = useState('');
  const [error, setError] = useState<string | null>(null);

  // Reset form when coupon changes
  useEffect(() => {
    if (coupon) {
      setName(coupon.name || '');
      setError(null);
    }
  }, [coupon]);

  const handleSave = async () => {
    if (!coupon) return;
    setError(null);

    const result = await onSave(coupon.id, name);
    if (result.success) {
      onClose();
    } else {
      setError(result.error || 'Failed to update coupon');
    }
  };

  const handleClose = () => {
    if (!saving) {
      setError(null);
      onClose();
    }
  };

  if (!coupon) return null;

  return (
    <Dialog
      open={isOpen}
      onClose={handleClose}
      title="Edit Coupon"
      description="Update the display name for this coupon. Note: Discount amount, duration, and other settings cannot be changed after creation."
      closeLabel="Close coupon editor"
      panelClassName="max-w-md"
      footer={<OverlayActionBar actions={[
        { id: 'save', label: saving ? 'Saving...' : 'Save Changes', onSelect: () => { void handleSave(); }, disabled: saving, primary: true },
        { id: 'cancel', label: 'Cancel', onSelect: handleClose, disabled: saving },
      ]} />}
    >

        <div className="py-4 space-y-4">
          {/* Coupon ID (read-only) */}
          <FormField label="Coupon ID">
            <input
              type="text"
              value={coupon.id}
              disabled
              className={`${inputClassName} opacity-60 cursor-not-allowed`}
            />
          </FormField>

          {/* Discount info (read-only) */}
          <div className="p-3 rounded-md bg-app-surface/50 border border-app-border/50">
            <p className="text-sm text-app-muted-foreground">Discount</p>
            <p className="text-lg font-semibold text-app-success">{formatDiscount(coupon)}</p>
            <p className="text-xs text-app-muted-foreground mt-1">
              Duration: {coupon.duration}
              {coupon.duration === 'repeating' && coupon.duration_in_months
                ? ` (${String(coupon.duration_in_months)} months)`
                : ''}
            </p>
          </div>

          {/* Editable name */}
          <FormField label="Display Name">
            <input
              type="text"
              value={name}
              onChange={(e) => { setName(e.target.value); }}
              placeholder="Enter a display name (optional)"
              className={inputClassName}
              disabled={saving}
            />
            <p className="mt-1 text-xs text-app-muted-foreground">
              A friendly name shown to customers. Leave blank to use the coupon ID.
            </p>
          </FormField>

          {error && <AdminCallout type="error" message={error} />}
        </div>

    </Dialog>
  );
}
