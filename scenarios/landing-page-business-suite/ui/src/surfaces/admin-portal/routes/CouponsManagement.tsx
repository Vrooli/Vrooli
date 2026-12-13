import { useState, useCallback } from 'react';
import { Tag, Plus, RefreshCcw, CheckCircle, AlertTriangle, Settings, Download } from 'lucide-react';
import { AdminLayout } from '../components/AdminLayout';
import { PageHeader } from '../components/PageHeader';
import { AdminCallout } from '../components/AdminCallout';
import { Card, CardContent } from '../../../shared/ui/card';
import { Button } from '../../../shared/ui/button';
import { LAYOUT } from '../config/layout.constants';
import { CouponCard, CreateCouponModal, EditCouponModal, ImportCouponModal } from '../components/coupons';
import { useCouponsManagement, type CouponFilter } from '../hooks/useCouponsManagement';
import { useCouponImport } from '../hooks/useCouponImport';
import { updateCoupon, type StripeCoupon } from '../../../shared/api/billing';

const filterOptions: { value: CouponFilter; label: string }[] = [
  { value: 'all', label: 'All' },
  { value: 'active', label: 'Active' },
  { value: 'expired', label: 'Expired' },
];

export function CouponsManagement() {
  const {
    filteredCoupons,
    introCouponMap,
    usageStats,
    filter,
    setFilter,
    totalCount,
    activeCount,
    introConfiguredCount,
    loading,
    error,
    createModalOpen,
    creating,
    createError,
    deletingId,
    loadCoupons,
    openCreateModal,
    closeCreateModal,
    handleCreate,
    handleDelete,
  } = useCouponsManagement();

  const couponImport = useCouponImport();

  // Edit modal state
  const [editingCoupon, setEditingCoupon] = useState<StripeCoupon | null>(null);
  const [editModalOpen, setEditModalOpen] = useState(false);
  const [editSaving, setEditSaving] = useState(false);

  const handleOpenEdit = useCallback((coupon: StripeCoupon) => {
    setEditingCoupon(coupon);
    setEditModalOpen(true);
  }, []);

  const handleCloseEdit = useCallback(() => {
    setEditModalOpen(false);
    setEditingCoupon(null);
  }, []);

  const handleSaveEdit = useCallback(
    async (couponId: string, name: string): Promise<{ success: boolean; error?: string }> => {
      setEditSaving(true);
      try {
        await updateCoupon(couponId, { name });
        // Refresh the list to show updated name
        await loadCoupons();
        return { success: true };
      } catch (err) {
        return {
          success: false,
          error: err instanceof Error ? err.message : 'Failed to update coupon',
        };
      } finally {
        setEditSaving(false);
      }
    },
    [loadCoupons]
  );

  // Create a map for quick lookup of usage stats
  const usageStatsMap = Object.fromEntries(usageStats.map((s) => [s.coupon_id, s]));

  if (loading) {
    return (
      <AdminLayout>
        <div className="flex items-center justify-center min-h-[400px]">
          <p className="text-app-muted-foreground">Loading coupons...</p>
        </div>
      </AdminLayout>
    );
  }

  if (error) {
    const isAuthError = error.toLowerCase().includes('authentication');
    return (
      <AdminLayout>
        <div className="space-y-4">
          <div className="rounded-xl border border-app-danger/20 bg-app-danger/10 p-4">
            <p className="text-app-danger">Error: {error}</p>
            <Button onClick={() => { void loadCoupons(); }} variant="outline" className="mt-4">
              Retry
            </Button>
          </div>
          {isAuthError && (
            <AdminCallout
              type="info"
              title="Using a Restricted Stripe Key?"
              message="If you're using a restricted API key, ensure it has Coupons permissions enabled in the Stripe dashboard: Developers → API keys → Edit key → Coupons → Read and Write."
            />
          )}
        </div>
      </AdminLayout>
    );
  }

  return (
    <AdminLayout maxWidth="wide">
      <div className={LAYOUT.pageSpacing}>
        <div className="flex items-start justify-between gap-4">
          <PageHeader
            title="Coupon Management"
            description="Create, view, and manage Stripe coupons for discounts and intro pricing."
            icon={Tag}
            iconBgClass="bg-app-success/10"
            iconColorClass="text-app-success"
            testId="coupons-management-header"
          />
          <div className="flex items-center gap-2 flex-shrink-0">
            <Button
              size="sm"
              onClick={openCreateModal}
              className="gap-2"
            >
              <Plus className="h-4 w-4" />
              Create Coupon
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => { void couponImport.openModal(); }}
              className="gap-2"
            >
              <Download className="h-4 w-4" />
              View Stripe Coupons
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => { void loadCoupons(); }}
              className="gap-2"
            >
              <RefreshCcw className="h-4 w-4" />
              Refresh
            </Button>
          </div>
        </div>

        {/* Stats summary row */}
        <div className="grid grid-cols-2 gap-4 md:grid-cols-3" data-testid="coupons-stats">
          <StatCard
            label="Total Coupons"
            value={totalCount}
            icon={Tag}
            iconColor="text-app-success"
            iconBg="bg-app-success/20"
          />
          <StatCard
            label="Active"
            value={activeCount}
            icon={CheckCircle}
            iconColor={activeCount > 0 ? 'text-app-success' : 'text-app-muted-foreground'}
            iconBg={activeCount > 0 ? 'bg-app-success/20' : 'bg-app-surface/20'}
          />
          <StatCard
            label="Intro Configured"
            value={introConfiguredCount}
            icon={Settings}
            iconColor={introConfiguredCount > 0 ? 'text-app-info' : 'text-app-muted-foreground'}
            iconBg={introConfiguredCount > 0 ? 'bg-app-info/20' : 'bg-app-surface/20'}
          />
        </div>

        {/* Intro pricing callout */}
        {introCouponMap && Object.keys(introCouponMap).length > 0 && (
          <AdminCallout
            type="info"
            title="Intro Pricing Configured"
            message={`Environment variables are set for ${String(Object.keys(introCouponMap).length)} tier(s): ${Object.entries(introCouponMap)
              .map(([tier, couponId]) => `${tier} = ${couponId}`)
              .join(', ')}`}
          />
        )}

        {/* Filter tabs */}
        <Card className={LAYOUT.card.base}>
          <CardContent className="py-3">
            <div className="flex items-center gap-2">
              {filterOptions.map((option) => (
                <button
                  key={option.value}
                  onClick={() => { setFilter(option.value); }}
                  className={`px-3 py-1.5 text-sm rounded-lg transition-colors ${
                    filter === option.value
                      ? 'bg-app-success/20 text-app-success border border-app-success/30'
                      : 'text-app-muted-foreground hover:text-app-foreground hover:bg-app-foreground/5'
                  }`}
                >
                  {option.label}
                </button>
              ))}
            </div>
          </CardContent>
        </Card>

        {/* Coupon list */}
        {filteredCoupons.length === 0 ? (
          <Card className={LAYOUT.card.base}>
            <CardContent className="py-12 text-center">
              <Tag className="h-12 w-12 mx-auto text-app-muted-foreground mb-4" />
              <p className="text-app-muted-foreground">No coupons found</p>
              <p className="text-sm text-app-muted-foreground mt-1">
                {filter !== 'all'
                  ? 'Try adjusting your filter'
                  : 'Create a coupon to get started'}
              </p>
              {filter === 'all' && (
                <Button onClick={openCreateModal} className="mt-4 gap-2">
                  <Plus className="h-4 w-4" />
                  Create Coupon
                </Button>
              )}
            </CardContent>
          </Card>
        ) : (
          <div className="space-y-3">
            {filteredCoupons.map((coupon) => (
              <CouponCard
                key={coupon.id}
                coupon={coupon}
                usageStats={usageStatsMap[coupon.id]}
                onDelete={handleDelete}
                onEdit={handleOpenEdit}
                isDeleting={deletingId === coupon.id}
              />
            ))}
          </div>
        )}

        {/* Warning for missing intro coupons */}
        {introCouponMap && Object.keys(introCouponMap).length > 0 && filteredCoupons.length > 0 && (
          <>
            {Object.entries(introCouponMap)
              .filter(([, couponId]) => !filteredCoupons.some((c) => c.id === couponId))
              .map(([tier, couponId]) => (
                <AdminCallout
                  key={tier}
                  type="warning"
                  title="Missing Intro Coupon"
                  message={`Coupon "${couponId}" is configured for the ${tier} tier but does not exist in Stripe. Create this coupon or update the INTRO_COUPON_${tier.toUpperCase()} environment variable.`}
                  icon={AlertTriangle}
                />
              ))}
          </>
        )}
      </div>

      {/* Create modal */}
      <CreateCouponModal
        isOpen={createModalOpen}
        onClose={closeCreateModal}
        onCreate={handleCreate}
        creating={creating}
        error={createError}
      />

      {/* Import modal */}
      <ImportCouponModal couponImport={couponImport} />

      {/* Edit modal */}
      <EditCouponModal
        coupon={editingCoupon}
        isOpen={editModalOpen}
        onClose={handleCloseEdit}
        onSave={handleSaveEdit}
        saving={editSaving}
      />
    </AdminLayout>
  );
}

interface StatCardProps {
  label: string;
  value: number;
  icon: React.ElementType;
  iconColor: string;
  iconBg: string;
}

function StatCard({
  label,
  value,
  icon: Icon,
  iconColor,
  iconBg,
}: StatCardProps) {
  return (
    <div className="rounded-xl border border-app-foreground/10 bg-app-surface/40 p-4">
      <div className="flex items-center gap-3 mb-3">
        <div className={`p-2 rounded-lg ${iconBg}`}>
          <Icon className={`h-5 w-5 ${iconColor}`} />
        </div>
        <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">{label}</p>
      </div>
      <p className="text-3xl font-semibold text-app-foreground">{value}</p>
    </div>
  );
}
