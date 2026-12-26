import { useState, useEffect, useCallback, useMemo, useRef } from 'react';
import {
  createTierLimit,
  deleteTierLimit,
  getAllTierLimits,
  updateTierLimit,
  type LimitCatalog,
  type TierLimit,
} from '../../../shared/api';
import {
  getEditKey,
  limitsForScope,
  parseEditedValue,
  buildTierLimitUpdate,
} from '../../../shared/lib/tierUtils';
import {
  DEFAULT_NEW_LIMIT,
  validateNewLimitForm,
  buildCreateLimitPayload,
  collectLimitKeys,
  getAppMeterKind,
  type NewLimitFormState,
} from '../services/appLimits.service';

export interface UseAppLimitsFormReturn {
  // Data state
  appKeys: string[];
  selectedApp: string;
  loadFailed: boolean;
  limits: Record<string, TierLimit[]>;
  editedValues: Record<string, string>;
  newLimit: NewLimitFormState;
  limitKeys: Set<string>;

  // UI state
  loading: boolean;
  saving: string | null;
  showAddLimit: boolean;

  // Actions
  setSelectedApp: (app: string) => void;
  setEditedValue: (editKey: string, value: string) => void;
  setNewLimit: (update: Partial<NewLimitFormState>) => void;
  setShowAddLimit: (show: boolean) => void;
  handleSave: (tierID: string, limit: TierLimit) => Promise<{ success: boolean; message: string }>;
  handleAddLimit: () => Promise<{ success: boolean; message: string }>;
  handleDeleteLimit: (tierID: string, limitKey: string) => Promise<{ success: boolean; message: string }>;
  refreshLimits: () => Promise<void>;
  resetNewLimitForm: () => void;
  clearEditedValue: (editKey: string) => void;
  getEditedOrDisplayValue: (editKey: string, limit: TierLimit) => string;
  isEdited: (editKey: string) => boolean;
}

/**
 * Reactive hook for app limits form management
 *
 * Provides state and handlers for:
 * - Loading app limits by app bundle key
 * - Editing limit values inline
 * - Creating new limits
 * - Deleting limits
 */
export function useAppLimitsForm(): UseAppLimitsFormReturn {
  const [catalog, setCatalog] = useState<LimitCatalog>({ limits: {}, app_keys: [] });
  const [selectedApp, select] = useState('');
  const [editedValues, setEditedValues] = useState<Record<string, string>>({});
  const [newLimit, setNewLimitState] = useState(DEFAULT_NEW_LIMIT);
  const [loading, setLoading] = useState(true);
  const [loadFailed, setLoadFailed] = useState(false);
  const [saving, setSaving] = useState<string | null>(null);
  const [showAddLimit, setShowAddLimit] = useState(false);
  const request = useRef(0);
  const limits = useMemo(() => limitsForScope(catalog.limits, selectedApp), [catalog, selectedApp]);

  const refreshLimits = useCallback(async () => {
    const id = ++request.current;
    setLoading(true);
    try {
      const data = await getAllTierLimits();
      if (id !== request.current) return;
      if (!Array.isArray(data.app_keys)) throw new Error('Missing metered applications');
      setCatalog(data);
      select((key) => data.app_keys.includes(key) ? key : data.app_keys[0] ?? '');
      setEditedValues({});
      setLoadFailed(false);
    } catch {
      if (id !== request.current) return;
      setCatalog({ limits: {}, app_keys: [] });
      select('');
      setShowAddLimit(false);
      setLoadFailed(true);
    } finally {
      if (id === request.current) setLoading(false);
    }
  }, []);

  useEffect(() => {
    void refreshLimits();
    return () => { request.current++; };
  }, [refreshLimits]);

  const setSelectedApp = (app: string) => {
    if (saving || !catalog.app_keys.includes(app) || app === selectedApp) return;
    setNewLimitState(DEFAULT_NEW_LIMIT);
    setShowAddLimit(false);
    setEditedValues({});
    select(app);
  };

  /**
   * Update a single edited value
   */
  const setEditedValue = useCallback((editKey: string, value: string) => {
    setEditedValues((prev) => ({
      ...prev,
      [editKey]: value.toLowerCase(),
    }));
  }, []);

  /**
   * Clear an edited value
   */
  const clearEditedValue = useCallback((editKey: string) => {
    setEditedValues((prev) => {
      const next = { ...prev };
      Reflect.deleteProperty(next, editKey);
      return next;
    });
  }, []);

  /**
   * Update new limit form
   */
  const setNewLimit = useCallback((update: Partial<NewLimitFormState>) => {
    setNewLimitState((prev) => ({ ...prev, ...update }));
  }, []);

  /**
   * Reset new limit form to defaults
   */
  const resetNewLimitForm = useCallback(() => {
    setNewLimitState(DEFAULT_NEW_LIMIT);
  }, []);

  /**
   * Get the edited value or display value for a limit
   */
  const getEditedOrDisplayValue = useCallback(
    (editKey: string, limit: TierLimit): string => {
      if (editedValues[editKey] !== undefined) {
        return editedValues[editKey];
      }
      const isUnlimited = limit.limit_value < 0;
      if (isUnlimited) {
        return 'unlimited';
      }
      const kind = getAppMeterKind(limit);
      if (kind === 'count_based') return String(limit.limit_value);
      if (kind === null) return '';
      return (limit.display_dollars ?? limit.limit_value / limit.cost_multiplier / 100).toFixed(2);
    },
    [editedValues]
  );

  /**
   * Check if a value has been edited
   */
  const isEdited = useCallback(
    (editKey: string): boolean => {
      return editedValues[editKey] !== undefined;
    },
    [editedValues]
  );

  const busy = useRef(false);
  const mutate = async (key: string, message: string, save: () => Promise<unknown>) => {
    if (busy.current || loading || !selectedApp) {
      return { success: false, message: 'Wait for the application limits to load' };
    }
    busy.current = true;
    setSaving(key);
    try {
      await save();
      setShowAddLimit(false);
      resetNewLimitForm();
      await refreshLimits();
      return { success: true, message };
    } catch (error) {
      return { success: false, message: error instanceof Error ? error.message : 'Failed to save limit' };
    } finally {
      busy.current = false;
      setSaving(null);
    }
  };

  const handleSave = async (tierID: string, limit: TierLimit) => {
    if (limit.app_bundle_key !== selectedApp || limit.tier_id !== tierID) {
      return { success: false, message: 'Reselect the application and tier before saving' };
    }
    const editKey = getEditKey(tierID, limit.limit_key);
    const editedValue = editedValues[editKey];
    if (editedValue === undefined) return { success: false, message: 'No changes to save' };
    const kind = getAppMeterKind(limit);
    if (kind === null) return { success: false, message: 'This limit needs an explicit meter kind before editing' };
    const parsed = parseEditedValue(editedValue);
    if (!parsed || ('displayDollars' in parsed && kind === 'count_based' && !Number.isSafeInteger(parsed.displayDollars))) {
      return { success: false, message: kind === 'count_based' ? 'Please enter a non-negative whole count' : 'Please enter a valid dollar amount' };
    }
    const update = kind === 'count_based' && 'displayDollars' in parsed
      ? { limit_value: parsed.displayDollars }
      : buildTierLimitUpdate(parsed);
    return mutate(editKey, `Limit for ${tierID}/${limit.limit_key} updated`, () =>
      updateTierLimit(tierID, limit.limit_key, update, selectedApp));
  };

  const handleAddLimit = async () => {
    const error = validateNewLimitForm(newLimit);
    if (error) return { success: false, message: error };
    return mutate('new', 'New limit created', () => createTierLimit(buildCreateLimitPayload(newLimit, selectedApp)));
  };

  const handleDeleteLimit = (tierID: string, limitKey: string) =>
    mutate(`delete:${tierID}:${limitKey}`, 'Limit deleted', () => deleteTierLimit(tierID, limitKey, selectedApp));

  // Computed values
  const limitKeys = useMemo(() => collectLimitKeys(limits), [limits]);

  return {
    appKeys: catalog.app_keys,
    loadFailed,
    selectedApp,
    limits,
    editedValues,
    newLimit,
    limitKeys,

    // UI state
    loading,
    saving,
    showAddLimit,

    // Actions
    setSelectedApp,
    setEditedValue,
    setNewLimit,
    setShowAddLimit,
    handleSave,
    handleAddLimit,
    handleDeleteLimit,
    refreshLimits,
    resetNewLimitForm,
    clearEditedValue,
    getEditedOrDisplayValue,
    isEdited,
  };
}
