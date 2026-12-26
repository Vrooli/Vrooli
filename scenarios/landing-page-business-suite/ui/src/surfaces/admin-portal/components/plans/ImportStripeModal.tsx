import { useEffect, useMemo, useRef, useState } from 'react';
import { AlertCircle, Check, Download, Loader2 } from 'lucide-react';
import { Button } from '../../../../shared/ui/button';
import { Dialog } from '@vrooli/react-component-library/Dialog/1';
import { Input } from '../../../../shared/ui/input';
import type { StripeProductWithPrices } from '../../../../shared/api/billing';
import { cn } from '../../../../shared/lib/utils';
import { AdminCallout } from '../AdminCallout';
import type { UseStripeImportReturn } from '../../hooks/useStripeImport';
import { OverlayActionBar } from '@vrooli/react-component-library/OverlayActionBar/1';

type PriceFilter = 'all' | 'active' | 'existing' | 'inactive';
const PRICE_FILTERS: Array<{ key: PriceFilter; label: string }> = [
  { key: 'all', label: 'All' },
  { key: 'active', label: 'Active' },
  { key: 'existing', label: 'Existing' },
  { key: 'inactive', label: 'Inactive' },
];

interface ImportStripeModalProps {
  stripeImport: UseStripeImportReturn;
}

export function ImportStripeModal({ stripeImport }: ImportStripeModalProps) {
  const {
    isModalOpen,
    closeModal,
    preview,
    loading,
    error,
    selectedProductId,
    selectedProduct,
    selectProduct,
    selections,
    setPriceSelected,
    setSelectionsForPrices,
    selectActive,
    selectExisting,
    clearSelections,
    importing,
    importResult,
    handleImport,
  } = stripeImport;

  const [filter, setFilter] = useState<PriceFilter>('all');
  const [productQuery, setProductQuery] = useState('');
  const [priceQuery, setPriceQuery] = useState('');
  const [confirmReplace, setConfirmReplace] = useState(false);

  const formatPrice = (amountCents: number, currency: string) => {
    const safeAmount = Number.isFinite(amountCents) ? amountCents : 0;
    const safeCurrency = currency.toUpperCase() || 'USD';
    try {
      return new Intl.NumberFormat('en-US', {
        style: 'currency',
        currency: safeCurrency,
      }).format(safeAmount / 100);
    } catch {
      return `${(safeAmount / 100).toFixed(2)} ${safeCurrency}`;
    }
  };

  const formatInterval = (interval?: string) => {
    if (!interval) return 'one-time';
    return interval === 'month' ? '/mo' : interval === 'year' ? '/yr' : `/${interval}`;
  };

  const currentBundleProductId = preview?.bundle_product_id ?? '';
  const bundlePlanCount = preview?.bundle_plan_count ?? 0;
  const bundleProductFound = preview?.bundle_product_found ?? false;
  const isSwitchingProduct = Boolean(
    selectedProductId && currentBundleProductId && selectedProductId !== currentBundleProductId
  );

  const selectionStats = useMemo(() => {
    if (!selectedProduct) {
      return {
        total: 0,
        active: 0,
        inactive: 0,
        existing: 0,
        selected: 0,
        selectedActive: 0,
        selectedInactive: 0,
        selectedExisting: 0,
      };
    }

    let total = 0;
    let active = 0;
    let inactive = 0;
    let existing = 0;
    let selected = 0;
    let selectedActive = 0;
    let selectedInactive = 0;
    let selectedExisting = 0;

    selectedProduct.prices.forEach((price) => {
      total += 1;
      if (price.active) {
        active += 1;
      } else {
        inactive += 1;
      }
      if (price.exists_locally) {
        existing += 1;
      }

      if (!selections[price.price_id]) return;
      selected += 1;
      if (price.active) selectedActive += 1;
      if (!price.active) selectedInactive += 1;
      if (price.exists_locally) selectedExisting += 1;
    });

    return {
      total,
      active,
      inactive,
      existing,
      selected,
      selectedActive,
      selectedInactive,
      selectedExisting,
    };
  }, [selectedProduct, selections]);

  useEffect(() => {
    if (!isModalOpen) {
      setFilter('all');
      setProductQuery('');
      setPriceQuery('');
      setConfirmReplace(false);
    }
  }, [isModalOpen]);

  useEffect(() => {
    if (selectionStats.selected === 0) {
      setConfirmReplace(false);
    }
  }, [selectionStats.selected]);

  useEffect(() => {
    setConfirmReplace(false);
  }, [selectedProductId]);

  const filteredProducts = useMemo(() => {
    if (!preview) return [];
    const normalizedQuery = productQuery.trim().toLowerCase();
    if (!normalizedQuery) return preview.products;
    return preview.products.filter((product) => {
      const productText = `${product.product_name} ${product.product_id}`.toLowerCase();
      return productText.includes(normalizedQuery);
    });
  }, [preview, productQuery]);

  const filteredPrices = useMemo(() => {
    if (!selectedProduct) return [];
    const normalizedQuery = priceQuery.trim().toLowerCase();

    return selectedProduct.prices.filter((price) => {
      const matchesFilter = (() => {
        if (filter === 'active') return price.active;
        if (filter === 'existing') return price.exists_locally;
        if (filter === 'inactive') return !price.active;
        return true;
      })();

      if (!matchesFilter) return false;
      if (!normalizedQuery) return true;
      const priceText = `${price.price_id} ${price.lookup_key ?? ''}`.toLowerCase();
      return priceText.includes(normalizedQuery);
    });
  }, [selectedProduct, filter, priceQuery]);

  const requiresConfirm = selectionStats.selected > 0 && (bundlePlanCount > 0 || isSwitchingProduct);
  const canImport = selectionStats.selected > 0 && (!requiresConfirm || confirmReplace);
  const footer = (
    <div className="flex flex-col gap-2 text-sm text-app-muted-foreground">
      <div className="flex items-center gap-2">
        <Check className="h-4 w-4 text-app-success" />
        <span>{selectionStats.selected} selected</span>
        {selectionStats.selectedExisting > 0 && <><span className="text-app-muted-foreground">|</span><AlertCircle className="h-4 w-4 text-app-warning" /><span>{selectionStats.selectedExisting} existing</span></>}
        {selectionStats.selectedInactive > 0 && <><span className="text-app-muted-foreground">|</span><AlertCircle className="h-4 w-4 text-app-danger" /><span>{selectionStats.selectedInactive} inactive</span></>}
      </div>
      {requiresConfirm && (
        <label className="flex items-start gap-2 text-xs text-app-warning">
          <input type="checkbox" className="mt-0.5 h-4 w-4 rounded border-app-warning/60 bg-app-surface text-app-warning focus:ring-2 focus:ring-app-warning/60" checked={confirmReplace} onChange={(event) => { setConfirmReplace(event.target.checked); }} />
          <span>{isSwitchingProduct ? 'I understand this will relink the bundle to the selected Stripe product and replace existing plans.' : 'I understand this will replace existing plans in this bundle.'}</span>
        </label>
      )}
      <OverlayActionBar className="sm:w-auto sm:min-w-64" actions={[
        { id: 'import-selected', label: importing ? 'Importing...' : 'Import Selected', onSelect: () => { void handleImport(); }, disabled: importing || loading || !canImport, primary: true },
        { id: 'cancel', label: 'Cancel', onSelect: closeModal, disabled: importing },
      ]} />
    </div>
  );

  return (
    <Dialog
      open={isModalOpen}
      onClose={closeModal}
      title="Import Plans from Stripe"
      description="Choose a Stripe product, then select the prices you want to keep. Import replaces existing plans for this bundle."
      closeLabel="Close Stripe plan import"
      panelClassName="max-h-[80vh] max-w-3xl"
      footer={footer}
    >

        <div className="flex-1 overflow-y-auto space-y-4 py-4">
          {loading && (
            <div className="flex items-center justify-center py-8">
              <Loader2 className="h-8 w-8 animate-spin text-primary" />
              <span className="ml-2 text-app-muted-foreground">Loading Stripe products...</span>
            </div>
          )}

          {error && (
            <AdminCallout type="error" message={error} />
          )}

          {importResult && (
            <AdminCallout
              type={importResult.errors?.length ? 'warning' : 'success'}
              message={`Imported: ${String(importResult.imported)} | Overwritten: ${String(importResult.overwritten)} | Skipped: ${String(importResult.skipped)}${
                importResult.errors?.length ? ` | Errors: ${String(importResult.errors.length)}` : ''
              }`}
            />
          )}

          {preview && !loading && (
            <>
              {preview.products.length === 0 ? (
                <div className="text-center py-8 text-app-muted-foreground">
                  No products found in your Stripe account.
                </div>
              ) : (
                <div className="space-y-6">
                  {!bundleProductFound && currentBundleProductId && (
                    <AdminCallout
                      type="warning"
                      message={`Current bundle product ${currentBundleProductId} was not found in this Stripe account. Select a product below to link and import.`}
                    />
                  )}

                  <div className="space-y-3">
                    <div className="flex flex-col gap-2 md:flex-row md:items-center md:justify-between">
                      <div>
                        <p className="text-sm font-semibold text-app-foreground">Step 1 · Choose a Stripe product</p>
                        <p className="text-xs text-app-muted-foreground">
                          This links the bundle to a single Stripe product.
                        </p>
                      </div>
                      <div className="w-full md:w-64">
                        <Input
                          placeholder="Search products"
                          value={productQuery}
                          onChange={(event) => { setProductQuery(event.target.value); }}
                        />
                      </div>
                    </div>
                    <div className="grid gap-3 md:grid-cols-2">
                      {filteredProducts.map((product) => (
                        <ProductSelectCard
                          key={product.product_id}
                          product={product}
                          selected={product.product_id === selectedProductId}
                          onSelect={() => { selectProduct(product.product_id); }}
                        />
                      ))}
                    </div>
                    {filteredProducts.length === 0 && (
                      <div className="text-center py-6 text-app-muted-foreground">
                        No products match your search.
                      </div>
                    )}
                  </div>

                  <div className="space-y-3">
                    <div>
                      <p className="text-sm font-semibold text-app-foreground">Step 2 · Select prices to keep</p>
                      <p className="text-xs text-app-muted-foreground">
                        Import replaces existing plans for this bundle.
                      </p>
                    </div>

                    {!selectedProduct ? (
                      <div className="text-center py-8 text-app-muted-foreground">
                        Select a product to view prices.
                      </div>
                    ) : (
                      <>
                        <div className="rounded-lg border border-app-border/60 bg-app-surface/50 p-4">
                          <div className="grid grid-cols-2 gap-3 text-center md:grid-cols-4">
                            <div className="rounded-lg bg-app-surface/50 p-3">
                              <div className="text-2xl font-bold text-app-foreground">{selectionStats.total}</div>
                              <div className="text-xs text-app-muted-foreground">Total Prices</div>
                            </div>
                            <div className="rounded-lg bg-app-success/10 p-3">
                              <div className="text-2xl font-bold text-app-success">{selectionStats.active}</div>
                              <div className="text-xs text-app-muted-foreground">Active</div>
                            </div>
                            <div className="rounded-lg bg-app-warning/10 p-3">
                              <div className="text-2xl font-bold text-app-warning">{selectionStats.existing}</div>
                              <div className="text-xs text-app-muted-foreground">Existing</div>
                            </div>
                            <div className="rounded-lg bg-app-surface/50 p-3">
                              <div className="text-2xl font-bold text-app-foreground">{selectionStats.inactive}</div>
                              <div className="text-xs text-app-muted-foreground">Inactive</div>
                            </div>
                          </div>
                          <div className="mt-3 flex flex-wrap items-center gap-2">
                            <Button
                              variant="outline"
                              size="sm"
                              onClick={selectActive}
                              className="text-xs"
                            >
                              Select Active
                            </Button>
                            <Button
                              variant="outline"
                              size="sm"
                              onClick={selectExisting}
                              className="text-xs"
                            >
                              Select Existing
                            </Button>
                            <Button
                              variant="outline"
                              size="sm"
                              onClick={clearSelections}
                              className="text-xs"
                            >
                              Clear Selection
                            </Button>
                            <span className="text-xs text-app-muted-foreground">Inactive prices are not auto-selected.</span>
                          </div>
                        </div>

                        {isSwitchingProduct && (
                          <AdminCallout
                            type="warning"
                            message="Switching products will relink this bundle and replace all current plans with the selected prices."
                          />
                        )}

                        {bundlePlanCount > 0 && (
                          <AdminCallout
                            type="warning"
                            message={`Import will replace ${String(bundlePlanCount)} existing plan${bundlePlanCount === 1 ? '' : 's'} in the catalog.`}
                          />
                        )}

                        <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
                          <div className="flex flex-wrap gap-2">
                            {PRICE_FILTERS.map((option) => {
                              const isActive = filter === option.key;
                              return (
                                <Button
                                  key={option.key}
                                  variant="outline"
                                  size="sm"
                                  onClick={() => { setFilter(option.key); }}
                                  className={cn(
                                    'text-xs',
                                    isActive
                                      ? 'border-app-border bg-app-surface text-app-foreground'
                                      : 'border-app-border text-app-muted-foreground'
                                  )}
                                >
                                  {option.label}
                                </Button>
                              );
                            })}
                          </div>
                          <div className="w-full md:w-56">
                            <Input
                              placeholder="Search price IDs or lookup keys"
                              value={priceQuery}
                              onChange={(event) => { setPriceQuery(event.target.value); }}
                            />
                          </div>
                        </div>

                        <div className="space-y-4">
                          <div className="border border-app-border rounded-lg overflow-hidden">
                            <ProductHeader
                              product={selectedProduct}
                              prices={selectedProduct.prices}
                              selections={selections}
                              onSelectionChange={(selected) => {
                                const priceIds = selectedProduct.prices
                                  .filter((price) => price.active)
                                  .map((price) => price.price_id);
                                setSelectionsForPrices(priceIds, selected);
                              }}
                            />
                            <div className="divide-y divide-app-border/50">
                              {filteredPrices.map((price) => (
                                <div
                                  key={price.price_id}
                                  className={`px-4 py-3 flex items-start gap-4 ${price.active ? '' : 'opacity-70'}`}
                                >
                                  <input
                                    type="checkbox"
                                    className="mt-1 h-4 w-4 rounded border-app-border bg-app-surface text-app-success focus:ring-2 focus:ring-app-success/60"
                                    checked={Boolean(selections[price.price_id])}
                                    onChange={(event) => { setPriceSelected(price.price_id, event.target.checked); }}
                                  />
                                  <div className="flex-1 min-w-0 space-y-1">
                                    <div className="flex flex-wrap items-center gap-2">
                                      <span className="font-mono text-sm text-app-foreground">
                                        {formatPrice(price.amount_cents, price.currency)}
                                        <span className="text-app-muted-foreground">{formatInterval(price.interval)}</span>
                                      </span>
                                      {price.exists_locally && (
                                        <span className="inline-flex items-center rounded px-2 py-0.5 text-xs font-medium bg-app-warning/20 text-app-warning">
                                          Existing
                                        </span>
                                      )}
                                      {!price.active && (
                                        <span className="inline-flex items-center rounded px-2 py-0.5 text-xs font-medium bg-app-danger/20 text-app-danger">
                                          Inactive
                                        </span>
                                      )}
                                    </div>
                                    <p className="text-xs text-app-muted-foreground font-mono truncate">{price.price_id}</p>
                                    {price.lookup_key && (
                                      <p className="text-xs text-app-muted-foreground">lookup_key: {price.lookup_key}</p>
                                    )}
                                    {price.exists_locally && (
                                      <div className="flex items-center gap-1 text-xs text-app-warning">
                                        <AlertCircle className="h-3.5 w-3.5" />
                                        Already in the current plan catalog
                                      </div>
                                    )}
                                    {!price.active && (
                                      <p className="text-xs text-app-muted-foreground">Inactive in Stripe - not auto-selected.</p>
                                    )}
                                  </div>
                                </div>
                              ))}
                            </div>
                          </div>

                          {filteredPrices.length === 0 && (
                            <div className="text-center py-8 text-app-muted-foreground">
                              No prices match your filters.
                            </div>
                          )}
                        </div>
                      </>
                    )}
                  </div>
                </div>
              )}
            </>
          )}
        </div>

    </Dialog>
  );
}

interface ProductHeaderProps {
  product: StripeProductWithPrices;
  prices: StripeProductWithPrices['prices'];
  selections: Record<string, boolean>;
  onSelectionChange: (selected: boolean) => void;
}

function ProductHeader({ product, prices, selections, onSelectionChange }: ProductHeaderProps) {
  const inputRef = useRef<HTMLInputElement>(null);

  const stats = useMemo(() => {
    let activeCount = 0;
    let existingCount = 0;
    let inactiveCount = 0;
    let selectedActiveCount = 0;

    prices.forEach((price) => {
      if (price.active) {
        activeCount += 1;
        if (selections[price.price_id]) {
          selectedActiveCount += 1;
        }
      } else {
        inactiveCount += 1;
      }
      if (price.exists_locally) {
        existingCount += 1;
      }
    });

    return { activeCount, existingCount, inactiveCount, selectedActiveCount };
  }, [prices, selections]);

  const allSelected = stats.activeCount > 0 && stats.selectedActiveCount >= stats.activeCount;
  const isIndeterminate = stats.selectedActiveCount > 0 && !allSelected;

  useEffect(() => {
    if (inputRef.current) {
      inputRef.current.indeterminate = isIndeterminate;
    }
  }, [isIndeterminate]);

  return (
    <div className="bg-app-surface/50 px-4 py-3 border-b border-app-border flex flex-col gap-2 md:flex-row md:items-center md:justify-between">
      <div className="flex items-start gap-3">
        <input
          ref={inputRef}
          type="checkbox"
          className="mt-1 h-4 w-4 rounded border-app-border bg-app-surface text-app-success focus:ring-2 focus:ring-app-success/60"
          checked={allSelected}
          onChange={(event) => { onSelectionChange(event.target.checked); }}
        />
        <div>
          <h3 className="font-medium text-app-foreground">{product.product_name}</h3>
          <p className="text-xs text-app-muted-foreground">{product.product_id}</p>
        </div>
      </div>
      <div className="flex flex-wrap gap-2 text-xs text-app-muted-foreground">
        <span>{prices.length} prices</span>
        <span className="text-app-success">{stats.activeCount} active</span>
        <span className="text-app-warning">{stats.existingCount} existing</span>
        {stats.inactiveCount > 0 && <span className="text-app-danger">{stats.inactiveCount} inactive</span>}
      </div>
    </div>
  );
}

interface ProductSelectCardProps {
  product: StripeProductWithPrices;
  selected: boolean;
  onSelect: () => void;
}

function ProductSelectCard({ product, selected, onSelect }: ProductSelectCardProps) {
  const stats = useMemo(() => {
    let activeCount = 0;
    let inactiveCount = 0;
    let existingCount = 0;

    product.prices.forEach((price) => {
      if (price.active) {
        activeCount += 1;
      } else {
        inactiveCount += 1;
      }
      if (price.exists_locally) {
        existingCount += 1;
      }
    });

    return { activeCount, inactiveCount, existingCount };
  }, [product.prices]);

  return (
    <button
      type="button"
      onClick={onSelect}
      className={cn(
        'rounded-lg border px-4 py-3 text-left transition',
        selected
          ? 'border-app-success/60 bg-app-success/10'
          : 'border-app-border bg-app-surface/40 hover:border-app-border'
      )}
    >
      <div className="flex items-start justify-between gap-3">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="font-medium text-app-foreground">{product.product_name}</h3>
            {product.is_current_bundle && (
              <span className="inline-flex items-center rounded px-2 py-0.5 text-xs font-medium bg-app-surface/60 text-app-muted-foreground">
                Current bundle
              </span>
            )}
          </div>
          <p className="text-xs text-app-muted-foreground font-mono">{product.product_id}</p>
        </div>
        {selected && <Check className="h-4 w-4 text-app-success" />}
      </div>
      <div className="mt-2 flex flex-wrap gap-2 text-xs text-app-muted-foreground">
        <span>{product.prices.length} prices</span>
        <span className="text-app-success">{stats.activeCount} active</span>
        {stats.existingCount > 0 && <span className="text-app-warning">{stats.existingCount} existing</span>}
        {stats.inactiveCount > 0 && <span className="text-app-danger">{stats.inactiveCount} inactive</span>}
      </div>
      {selected && (
        <div className="mt-2 text-xs text-app-success">Selected</div>
      )}
    </button>
  );
}
