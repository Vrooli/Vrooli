import { useState } from 'react';
import { inputBaseClassName } from '../formFieldClasses';
import { AWS_REGIONS, type StorageFormValues, type StorageProviderId } from '../../services/downloads.service';
import { AdminCallout } from '../AdminCallout';
import { HelpModal } from './HelpModal';
import { AwsS3SetupHelp, CloudflareR2SetupHelp, MinioSetupHelp } from './help-content';

interface StepConfigurationProps {
  provider: StorageProviderId;
  form: StorageFormValues;
  cloudflareAccountId: string;
  onFormChange: (form: Partial<StorageFormValues>) => void;
  onCloudflareAccountIdChange: (accountId: string) => void;
}

export function StepConfiguration({
  provider,
  form,
  cloudflareAccountId,
  onFormChange,
  onCloudflareAccountIdChange,
}: StepConfigurationProps) {
  const [showSetupHelp, setShowSetupHelp] = useState(false);

  const getProviderTitle = () => {
    switch (provider) {
      case 'aws-s3':
        return 'Configure AWS S3';
      case 'cloudflare-r2':
        return 'Configure Cloudflare R2';
      case 'minio':
        return 'Configure MinIO';
      case 'custom':
        return 'Configure S3-Compatible Storage';
    }
  };

  const getProviderDescription = () => {
    switch (provider) {
      case 'aws-s3':
        return 'Enter your S3 bucket name and select the region where your bucket is located.';
      case 'cloudflare-r2':
        return 'Enter your R2 bucket name and Cloudflare account ID (found in your dashboard URL).';
      case 'minio':
        return 'Enter your MinIO bucket name and the endpoint URL of your MinIO server.';
      case 'custom':
        return 'Enter your bucket name and endpoint URL for your S3-compatible storage provider.';
    }
  };

  const getSetupHelpContent = () => {
    switch (provider) {
      case 'aws-s3':
        return <AwsS3SetupHelp />;
      case 'cloudflare-r2':
        return <CloudflareR2SetupHelp />;
      case 'minio':
        return <MinioSetupHelp />;
      default:
        return null;
    }
  };

  const getSetupHelpTitle = () => {
    switch (provider) {
      case 'aws-s3':
        return 'Setting Up AWS S3';
      case 'cloudflare-r2':
        return 'Setting Up Cloudflare R2';
      case 'minio':
        return 'Setting Up MinIO';
      default:
        return 'Setup Guide';
    }
  };

  const getSetupCalloutMessage = () => {
    switch (provider) {
      case 'aws-s3':
        return "Need to create an S3 bucket? We'll walk you through the AWS Console setup.";
      case 'cloudflare-r2':
        return "New to R2? Follow our step-by-step guide to create a bucket and get your Account ID.";
      case 'minio':
        return "Setting up MinIO? We'll show you how to install, create buckets, and configure access.";
      default:
        return null;
    }
  };

  const setupCalloutMessage = getSetupCalloutMessage();

  return (
    <div className="space-y-6">
      <div className="text-center">
        <h3 className="text-lg font-semibold text-app-foreground">{getProviderTitle()}</h3>
        <p className="mt-1 text-sm text-app-muted-foreground">{getProviderDescription()}</p>
      </div>

      {setupCalloutMessage && (
        <AdminCallout
          type="info"
          message={setupCalloutMessage}
          actions={[{ label: 'Setup guide', onClick: () => { setShowSetupHelp(true); } }]}
        />
      )}

      <div className="space-y-4">
        {/* Bucket - always shown */}
        <div className="space-y-2">
          <label className="text-sm font-medium text-app-muted-foreground">
            Bucket name <span className="text-app-danger">*</span>
          </label>
          <input
            value={form.bucket}
            onChange={(e) => { onFormChange({ bucket: e.target.value }); }}
            className={inputBaseClassName}
            placeholder={
              provider === 'cloudflare-r2'
                ? 'my-r2-bucket'
                : provider === 'minio'
                  ? 'my-minio-bucket'
                  : 'my-download-bucket'
            }
          />
          <p className="text-xs text-app-muted-foreground">
            The name of your storage bucket where artifacts will be stored
          </p>
        </div>

        {/* AWS S3: Region dropdown */}
        {provider === 'aws-s3' && (
          <div className="space-y-2">
            <label className="text-sm font-medium text-app-muted-foreground">Region</label>
            <select
              value={form.region}
              onChange={(e) => { onFormChange({ region: e.target.value }); }}
              className={inputBaseClassName}
            >
              {AWS_REGIONS.map((region) => (
                <option key={region.value} value={region.value}>
                  {region.label} ({region.value})
                </option>
              ))}
            </select>
            <p className="text-xs text-app-muted-foreground">
              Select the AWS region where your bucket is located
            </p>
          </div>
        )}

        {/* Cloudflare R2: Account ID */}
        {provider === 'cloudflare-r2' && (
          <div className="space-y-2">
            <label className="text-sm font-medium text-app-muted-foreground">
              Cloudflare Account ID <span className="text-app-danger">*</span>
            </label>
            <input
              value={cloudflareAccountId}
              onChange={(e) => { onCloudflareAccountIdChange(e.target.value); }}
              className={inputBaseClassName}
              placeholder="abc123def456"
            />
            <p className="text-xs text-app-muted-foreground">
              Found in your Cloudflare dashboard URL: dash.cloudflare.com/
              <span className="text-app-primary">[account-id]</span>
            </p>
            {form.endpoint && (
              <p className="text-xs text-app-success">
                Endpoint: {form.endpoint}
              </p>
            )}
          </div>
        )}

        {/* MinIO: Endpoint (required) */}
        {provider === 'minio' && (
          <>
            <div className="space-y-2">
              <label className="text-sm font-medium text-app-muted-foreground">
                Endpoint URL <span className="text-app-danger">*</span>
              </label>
              <input
                value={form.endpoint}
                onChange={(e) => { onFormChange({ endpoint: e.target.value }); }}
                className={inputBaseClassName}
                placeholder="https://minio.example.com:9000"
              />
              <p className="text-xs text-app-muted-foreground">
                The URL of your MinIO server including port (e.g., https://minio.example.com:9000)
              </p>
            </div>

            <div className="rounded-lg border border-app-foreground/10 bg-app-foreground/5 p-3">
              <label className="flex items-center gap-3">
                <input
                  type="checkbox"
                  checked={form.forcePathStyle}
                  onChange={(e) => { onFormChange({ forcePathStyle: e.target.checked }); }}
                  className="rounded border-app-foreground/20 bg-transparent text-app-success focus:ring-app-success"
                />
                <div>
                  <span className="text-sm font-medium text-app-foreground">Force path-style URLs</span>
                  <p className="text-xs text-app-muted-foreground mt-0.5">
                    Required for most MinIO installations. Uses bucket/key format instead of bucket.domain/key.
                  </p>
                </div>
              </label>
            </div>
          </>
        )}

        {/* Custom: Endpoint and Region */}
        {provider === 'custom' && (
          <>
            <div className="space-y-2">
              <label className="text-sm font-medium text-app-muted-foreground">Endpoint URL</label>
              <input
                value={form.endpoint}
                onChange={(e) => { onFormChange({ endpoint: e.target.value }); }}
                className={inputBaseClassName}
                placeholder="https://s3.provider.com"
              />
              <p className="text-xs text-app-muted-foreground">
                The S3-compatible endpoint URL. Leave empty for AWS S3.
              </p>
            </div>

            <div className="space-y-2">
              <label className="text-sm font-medium text-app-muted-foreground">Region</label>
              <input
                value={form.region}
                onChange={(e) => { onFormChange({ region: e.target.value }); }}
                className={inputBaseClassName}
                placeholder="us-east-1 or auto"
              />
              <p className="text-xs text-app-muted-foreground">
                Region identifier. Use "auto" for providers that auto-detect, or leave empty if not required.
              </p>
            </div>

            <div className="rounded-lg border border-app-foreground/10 bg-app-foreground/5 p-3">
              <label className="flex items-center gap-3">
                <input
                  type="checkbox"
                  checked={form.forcePathStyle}
                  onChange={(e) => { onFormChange({ forcePathStyle: e.target.checked }); }}
                  className="rounded border-app-foreground/20 bg-transparent text-app-success focus:ring-app-success"
                />
                <div>
                  <span className="text-sm font-medium text-app-foreground">Force path-style URLs</span>
                  <p className="text-xs text-app-muted-foreground mt-0.5">
                    Enable for providers that require path-style addressing (bucket in URL path rather than subdomain).
                  </p>
                </div>
              </label>
            </div>
          </>
        )}

        {/* Default prefix - shown for all providers */}
        <div className="space-y-2">
          <label className="text-sm font-medium text-app-muted-foreground">Default prefix</label>
          <input
            value={form.defaultPrefix}
            onChange={(e) => { onFormChange({ defaultPrefix: e.target.value }); }}
            className={inputBaseClassName}
            placeholder="downloads/"
          />
          <p className="text-xs text-app-muted-foreground">
            Optional path prefix for all uploaded artifacts (e.g., "downloads/" or "artifacts/v1/")
          </p>
        </div>
      </div>

      {provider !== 'custom' && (
        <HelpModal
          open={showSetupHelp}
          onClose={() => { setShowSetupHelp(false); }}
          title={getSetupHelpTitle()}
        >
          {getSetupHelpContent()}
        </HelpModal>
      )}
    </div>
  );
}
