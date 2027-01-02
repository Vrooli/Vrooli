import { AdminLayout } from '../components/AdminLayout';
import { PageHeader } from '../components/PageHeader';
import { FormField } from '../components/FormField';
import { AdminCallout } from '../components/AdminCallout';
import { LAYOUT } from '../config/layout.constants';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '../../../shared/ui/card';
import { Button } from '../../../shared/ui/button';
import { EmptyState } from '@vrooli/react-component-library/EmptyState/1';
import { StatusBadge } from '@vrooli/react-component-library/StatusBadge/1';
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1';
import { Input } from '../../../shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../../../shared/ui/select';
import { useNotifications } from '../../../shared/ui/useNotifications';
import { Key, Trash2, RefreshCw, Power, PowerOff, Plus, Check, X } from 'lucide-react';
import { formatDateOnly } from '../../../shared/lib/dateFormatters';
import { useAPIKeysForm } from '../hooks/useAPIKeysForm';
import { getProviderLabel, getProviderDescription } from '../services/apiKeys.service';
import { useActionDialogs } from '../../../shared/ui/ActionDialogProvider';

export function APIKeysSettings() {
  const { requestConfirmation } = useActionDialogs();
  const { addToast } = useNotifications();
  const {
    keys,
    testResults,
    availableProviders,
    showAddModal,
    newKeyProvider,
    newKeyValue,
    loading,
    testingProvider,
    addingKey,
    handleAddKey,
    handleDeleteKey,
    handleTestKey,
    handleToggleKey,
    setShowAddModal,
    setNewKeyProvider,
    setNewKeyValue,
    clearAddForm,
  } = useAPIKeysForm();

  const onAddKey = async () => {
    const result = await handleAddKey();
    addToast({
      type: result.success ? 'success' : 'error',
      message: result.message || (result.success ? 'Key added' : 'Failed to add key'),
    });
  };

  const onDeleteKey = async (provider: string) => {
    if (!await requestConfirmation({ title: 'Delete API key?', message: `Are you sure you want to delete the ${provider} API key?`, danger: true })) {
      return;
    }
    const result = await handleDeleteKey(provider);
    addToast({
      type: result.success ? 'success' : 'error',
      message: result.message || (result.success ? 'Key deleted' : 'Failed to delete key'),
    });
  };

  const onTestKey = async (provider: string) => {
    const result = await handleTestKey(provider);
    addToast({
      type: result.success ? 'success' : 'error',
      message: result.message,
    });
  };

  const onToggleKey = async (provider: string, currentActive: boolean) => {
    const result = await handleToggleKey(provider, currentActive);
    addToast({
      type: result.success ? 'success' : 'error',
      message: result.message || (result.success ? 'Key toggled' : 'Failed to toggle key'),
    });
  };

  return (
    <AdminLayout maxWidth="default">
      <div className={LAYOUT.pageSpacing}>
        <PageHeader
          title="API Keys"
          description="Manage AI provider API keys for Vrooli-hosted AI services"
          icon={Key}
          iconBgClass="bg-app-warning/10"
          iconColorClass="text-app-warning"
          testId="apikeys-header"
          actions={
            <Button
              onClick={() => { setShowAddModal(true); }}
              disabled={availableProviders.length === 0}
              className="gap-2"
            >
              <Plus className="h-4 w-4" />
              Add API Key
            </Button>
          }
        />

        <AdminCallout
          type="info"
          title="How API Keys Work"
          message="These provider keys are used for supported BYOK fallbacks and are encrypted at rest. OpenRouter is managed separately by the shared resource credential authority so hosted metering and other scenarios use one provider credential path."
        />

        {/* Keys List */}
        {loading ? (
          <div className="text-center py-8 text-app-muted-foreground">Loading API keys...</div>
        ) : keys.length === 0 ? (
          <EmptyState
            title="No API keys configured yet"
            icon={<Key className="h-12 w-12" />}
            action={(
              <Button onClick={() => { setShowAddModal(true); }} className="gap-2">
                <Plus className="h-4 w-4" />
                Add Your First API Key
              </Button>
            )}
            className={`${LAYOUT.card.base} items-center border-dashed text-center`}
          />
        ) : (
          <div className={LAYOUT.sectionSpacing}>
            {keys.map((key) => (
              <Card key={key.id} className={`${LAYOUT.card.base} ${!key.is_active ? 'opacity-60' : ''}`}>
                <CardHeader className="pb-3">
                  <div className="flex items-center justify-between">
                    <div className="flex items-center gap-3">
                      <div
                        className={`p-2 rounded-lg ${
                          key.is_active ? 'bg-app-success/20' : 'bg-app-surface/20'
                        }`}
                      >
                        <Key className={`h-5 w-5 ${key.is_active ? 'text-app-success' : 'text-app-muted-foreground'}`} />
                      </div>
                      <div>
                        <CardTitle className="text-lg">{getProviderLabel(key.provider)}</CardTitle>
                        <CardDescription>{getProviderDescription(key.provider)}</CardDescription>
                      </div>
                    </div>
                    <div className="flex items-center gap-2">
                      {(() => {
                        const result = testResults[key.provider];
                        if (!result) return null;
                        return (
                          <StatusBadge
                            tone={result.success ? 'success' : 'danger'}
                            className="gap-1"
                          >
                            {result.success ? (
                              <Check className="h-4 w-4" />
                            ) : (
                              <X className="h-4 w-4" />
                            )}
                            {result.message}
                          </StatusBadge>
                        );
                      })()}
                    </div>
                  </div>
                </CardHeader>
                <CardContent>
                  <div className="flex items-center justify-between">
                    <div className="space-y-1 text-sm text-app-muted-foreground">
                      <p>
                        <span className="text-app-muted-foreground">Key:</span>{' '}
                        <code className="bg-app-surface px-2 py-0.5 rounded">{key.key_hint}</code>
                      </p>
                      {key.last_verified_at && (
                        <p>
                          <span className="text-app-muted-foreground">Last verified:</span>{' '}
                          {formatDateOnly(key.last_verified_at)}
                        </p>
                      )}
                    </div>
                    <div className="flex items-center gap-2">
                      <Button
                        variant="outline"
                        size="sm"
                        onClick={() => { void onTestKey(key.provider); }}
                        disabled={testingProvider === key.provider}
                        className="gap-1"
                      >
                        <RefreshCw
                          className={`h-4 w-4 ${testingProvider === key.provider ? 'animate-spin' : ''}`}
                        />
                        Test
                      </Button>
                      <Button
                        variant="outline"
                        size="sm"
                        onClick={() => { void onToggleKey(key.provider, key.is_active); }}
                        className="gap-1"
                      >
                        {key.is_active ? (
                          <>
                            <PowerOff className="h-4 w-4" />
                            Disable
                          </>
                        ) : (
                          <>
                            <Power className="h-4 w-4" />
                            Enable
                          </>
                        )}
                      </Button>
                      <Button
                        variant="outline"
                        size="sm"
                        onClick={() => { void onDeleteKey(key.provider); }}
                        className="gap-1 text-app-danger hover:text-app-danger hover:border-app-danger/50"
                      >
                        <Trash2 className="h-4 w-4" />
                        Delete
                      </Button>
                    </div>
                  </div>
                </CardContent>
              </Card>
            ))}
          </div>
        )}

        {/* Add Key Modal */}
        {showAddModal && (
          <ResponsiveDialog
            open
            onClose={clearAddForm}
            title="Add API Key"
            subheader="Configure an AI provider API key for Vrooli-hosted services"
            closeLabel="Close API key form"
            size="md"
            contentClassName={LAYOUT.contentSpacing}
          >
                <FormField label="Provider" htmlFor="provider">
                  <Select
                    value={newKeyProvider}
                    onValueChange={setNewKeyProvider}
                  >
                    <SelectTrigger id="provider" className="mt-1">
                      <SelectValue placeholder="Select a provider..." />
                    </SelectTrigger>
                    <SelectContent>
                      {availableProviders.map((provider) => (
                        <SelectItem key={provider.value} value={provider.value}>
                          {provider.label} - {provider.description}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </FormField>
                <FormField label="API Key" htmlFor="key" helpText="The key will be encrypted before storage">
                  <Input
                    id="key"
                    type="password"
                    value={newKeyValue}
                    onChange={(e) => { setNewKeyValue(e.target.value); }}
                    placeholder="sk-..."
                    className="mt-1 font-mono"
                  />
                </FormField>
                <div className="flex justify-end gap-2 pt-4">
                  <Button variant="outline" onClick={clearAddForm}>
                    Cancel
                  </Button>
                  <Button onClick={() => { void onAddKey(); }} disabled={addingKey || !newKeyProvider || !newKeyValue}>
                    {addingKey ? 'Adding...' : 'Add Key'}
                  </Button>
                </div>
          </ResponsiveDialog>
        )}
      </div>
    </AdminLayout>
  );
}
