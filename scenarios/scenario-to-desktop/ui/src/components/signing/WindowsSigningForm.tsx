import { Monitor } from "lucide-react";
import type {
  DiscoveredCertificate,
  WindowsSigningConfig,
} from "../../domain/signing";
import { Label } from "../ui/label";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Checkbox } from "@vrooli/react-component-library/Checkbox/1";
import { Select } from "@vrooli/react-component-library/Select/1";
import { SigningFormWrapper } from "./SigningFormWrapper";
import { DiscoveredCertSelector } from "./DiscoveredCertSelector";
import { selectors } from "../../consts/selectors";

interface WindowsSigningFormProps {
  config?: WindowsSigningConfig;
  onChange: (config: WindowsSigningConfig | undefined) => void;
  discovered?: DiscoveredCertificate[];
  onApplyDiscovered?: (cert: DiscoveredCertificate) => void;
}

const TIMESTAMP_SERVERS = [
  { value: "http://timestamp.digicert.com", label: "DigiCert (Recommended)" },
  { value: "http://timestamp.sectigo.com", label: "Sectigo" },
  {
    value: "http://timestamp.globalsign.com/tsa/r6advanced1",
    label: "GlobalSign",
  },
];

export function WindowsSigningForm({
  config,
  onChange,
  discovered,
  onApplyDiscovered,
}: WindowsSigningFormProps) {
  const handleChange = (updates: Partial<WindowsSigningConfig>) => {
    onChange({
      certificate_source: "file",
      ...config,
      ...updates,
    });
  };

  const handleEnable = (enabled: boolean) => {
    if (enabled) {
      onChange({
        certificate_source: "file",
        timestamp_server: "http://timestamp.digicert.com",
        sign_algorithm: "sha256",
      });
    } else {
      onChange(undefined);
    }
  };

  return (
    <SigningFormWrapper
      platform="Windows"
      platformId="windows"
      icon={Monitor}
      iconClassName="h-4 w-4 text-app-primary"
      isConfigured={!!config}
      onToggle={handleEnable}
      disabledMessage="Enable Windows signing to configure certificate settings."
      testId={selectors.signing.windowsForm}
    >
      {discovered && discovered.length > 0 && onApplyDiscovered && (
        <DiscoveredCertSelector
          label="Discovered certificates"
          discovered={discovered}
          onSelect={onApplyDiscovered}
          expiryWarningText="Some certificates expire within 30 days."
        />
      )}

      {/* Certificate Source */}
      <div>
        <Label htmlFor="win-cert-source" className="text-xs">
          Certificate Source
        </Label>
        <Select
          id="win-cert-source"
          value={config?.certificate_source ?? "file"}
          options={[
            { value: "file", label: "File (.pfx/.p12)" },
            { value: "store", label: "Windows Certificate Store" },
            { value: "azure_keyvault", label: "Azure Key Vault (coming soon)", disabled: true },
            { value: "aws_kms", label: "AWS KMS (coming soon)", disabled: true },
          ]}
          onChange={(e) => {
            handleChange({
              certificate_source: e.target
                .value as WindowsSigningConfig["certificate_source"],
            });
          }}
          className="mt-1 text-sm"
        />
        <p className="mt-1 text-xs text-[color:var(--color-neutral-slate-500)]">
          Cloud certificate signing is not available in this signer yet. Use a
          local certificate file or the Windows Certificate Store.
        </p>
      </div>

      {/* File-based certificate fields */}
      {config?.certificate_source === "file" && (
        <>
          <div>
            <Label htmlFor="win-cert-file" className="text-xs">
              Certificate File Path
            </Label>
            <Input
              id="win-cert-file"
              value={config.certificate_file || ""}
              onChange={(e) => {
                handleChange({ certificate_file: e.target.value });
              }}
              placeholder="/path/to/certificate.pfx"
              className="mt-1 text-sm"
            />
          </div>
          <div>
            <Label htmlFor="win-cert-password-env" className="text-xs">
              Password Environment Variable
            </Label>
            <Input
              id="win-cert-password-env"
              value={config.certificate_password_env || ""}
              onChange={(e) => {
                handleChange({ certificate_password_env: e.target.value });
              }}
              placeholder="WIN_CERT_PASSWORD"
              className="mt-1 text-sm"
            />
            <p className="text-xs text-[color:var(--color-neutral-slate-500)] mt-1">
              Name of environment variable containing the certificate password
            </p>
          </div>
        </>
      )}

      {/* Store-based certificate fields */}
      {config?.certificate_source === "store" && (
        <div>
          <Label htmlFor="win-cert-thumbprint" className="text-xs">
            Certificate Thumbprint
          </Label>
          <Input
            id="win-cert-thumbprint"
            value={config.certificate_thumbprint || ""}
            onChange={(e) => {
              handleChange({ certificate_thumbprint: e.target.value });
            }}
            placeholder="SHA-1 thumbprint"
            className="mt-1 text-sm font-mono"
          />
        </div>
      )}

      {/* Timestamp Server */}
      <div>
        <Label htmlFor="win-timestamp" className="text-xs">
          Timestamp Server
        </Label>
        <Select
          id="win-timestamp"
          value={config?.timestamp_server || "http://timestamp.digicert.com"}
          options={TIMESTAMP_SERVERS.map((server) => ({ value: server.value, label: server.label }))}
          onChange={(e) => {
            handleChange({ timestamp_server: e.target.value });
          }}
          className="mt-1 text-sm"
        />
      </div>

      {/* Sign Algorithm */}
      <div>
        <Label htmlFor="win-algorithm" className="text-xs">
          Signing Algorithm
        </Label>
        <Select
          id="win-algorithm"
          value={config?.sign_algorithm || "sha256"}
          options={[
            { value: "sha256", label: "SHA-256 (Recommended)" },
            { value: "sha384", label: "SHA-384" },
            { value: "sha512", label: "SHA-512" },
          ]}
          onChange={(e) => {
            handleChange({
              sign_algorithm: e.target
                .value as WindowsSigningConfig["sign_algorithm"],
            });
          }}
          className="mt-1 text-sm"
        />
      </div>

      {/* Dual Sign */}
      <div className="flex items-center gap-2">
        <Checkbox
          id="win-dual-sign"
          checked={config?.dual_sign || false}
          onChange={(e) => {
            handleChange({ dual_sign: e.target.checked });
          }}
        />
        <Label htmlFor="win-dual-sign" className="text-xs">
          Dual Sign (SHA-1 + SHA-256 for Windows 7)
        </Label>
      </div>
    </SigningFormWrapper>
  );
}
