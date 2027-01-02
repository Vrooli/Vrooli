import { ProviderKeys } from "./ProviderKeys";
import { KeyLimitForm } from "../../KeyLimitForm";
import { RotationControl } from "../checkup/RotationControl";
import { useConfirmation } from "../asking/confirmationContext";
import { useEffect, useMemo, useState } from "react";
import { Clipboard, KeyRound, Lock } from "lucide-react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import {
  listVaultItemHistory,
  restoreVersion,
  setItemWho,
  type VaultItem,
} from "../../lib/passwordManagerApi";
import { getTotpCode } from "../../lib/passwordManagerApi";
import { productName } from "../../lib/product";
import { itemLabels } from "./itemLabels";

export function ItemDetail({
  item,
  locked,
  onBack,
  onReveal,
  onEdit,
  onTrash,
}: {
  item: VaultItem;
  locked: boolean;
  onBack: () => void;
  onReveal: (item: VaultItem) => void;
  onEdit: (item: VaultItem) => void;
  onTrash: (item: VaultItem) => void;
}) {
  const confirm = useConfirmation();
  const restricted = ["bank", "main_email", "card", "passkey"].includes(item.type);
  const [restored, setRestored] = useState(false);
  const [copyMessage, setCopyMessage] = useState("");
  const copy = async (value: string) => {
    try {
      await navigator.clipboard.writeText(value);
      setCopyMessage("Copied.");
    } catch {
      setCopyMessage("Couldn’t copy. Select the text instead.");
    }
  };
  const website = useMemo(() => {
    try {
      const url = new URL(item.uri || "");
      return url.protocol === "https:" && !url.username && !url.password ? url.href : null;
    } catch {
      return null;
    }
  }, [item.uri]);
  const revealed = (item as VaultItem & { __revealed?: Record<string, string> }).__revealed;
  const [history, setHistory] = useState<Awaited<ReturnType<typeof listVaultItemHistory>>["history"]>([]);
  const [totpCode, setTotpCode] = useState<{ code: string; expires_at: string } | null>(null);
  const [totpError, setTotpError] = useState("");
  useEffect(() => {
    void listVaultItemHistory(item.id)
      .then((response) => setHistory(response.history || []))
      .catch(() => setHistory([]));
  }, [item.id, item.revision]);
  const [who, setWho] = useState<"only_me" | "some_agents" | "every_agent">(
    (item.who as "only_me" | "some_agents" | "every_agent") || "only_me",
  );
  useEffect(() => {
    if (!totpCode) return;
    const timer = window.setTimeout(
      () => setTotpCode(null),
      Math.max(0, Date.parse(totpCode.expires_at) - Date.now()),
    );
    return () => clearTimeout(timer);
  }, [totpCode]);
  const [previous, setPrevious] = useState<VaultItem["who"]>();
  const [whoError, setWhoError] = useState("");
  useEffect(() => {
    setWho((item.who as "only_me" | "some_agents" | "every_agent") || "only_me");
  }, [item.id, item.who]);
  const chooseWho = async (next: "only_me" | "some_agents" | "every_agent") => {
    setWhoError("");
    try {
      const updated = await setItemWho(item.id, next);
      setPrevious(previous === next ? undefined : who);
      setWho((updated.who as "only_me" | "some_agents" | "every_agent") || next);
    } catch (caught) {
      setWhoError(caught instanceof Error ? caught.message : "That choice could not be saved.");
    }
  };
  return (
    <div>
      <RclButton type="button" className="mobile-back" onClick={onBack} aria-label="Back to passwords">
        ← Passwords
      </RclButton>
      <div className="detail-header">
        <div className="item-icon large">
          {item.type === "login" ? "↗" : item.type === "card" ? "▭" : "✦"}
        </div>
        <div>
          <span className="eyebrow">{itemLabels[item.type] || item.type}</span>
          <h2>{item.name}</h2>
        </div>
      </div>
      <div className="inline-actions">
        {website && (
          <a className="button" target="_blank" rel="noopener noreferrer" href={website}>
            Open website
          </a>
        )}
        {item.username && <RclButton onClick={() => void copy(item.username || "")}>Copy username</RclButton>}
        {copyMessage && <span role="status">{copyMessage}</span>}
      </div>
      <div className="detail-fields">
        {item.type === "card" ? (
          <div>
            <span>Card number</span>
            <strong>Hidden — reveal to see it</strong>
          </div>
        ) : (
          <>
            <div>
              <span>Username</span>
              <strong>{item.username || "Not set"}</strong>
            </div>
            <div>
              <span>Origin</span>
              <strong>{item.uri || "Not set"}</strong>
            </div>
          </>
        )}
        <div>
          <span>Revision</span>
          <strong>{item.revision}</strong>
        </div>
      </div>
      {item.type === "api_credential" && (
        <>
          <KeyLimitForm itemId={item.id} />
          <ProviderKeys key={item.id} id={item.id} onFinish={onBack} />
        </>
      )}
      {item.type === "login" && <RotationControl item={item} onFinish={onBack} />}
      <div className="share-dial" data-testid="item-who">
        <span className="eyebrow">WHO CAN USE IT</span>
        <div className="inline-actions">
          {(
            [
              ["only_me", "Only you"],
              ["some_agents", "Some agents"],
              ["every_agent", "Every agent"],
            ] as const
          ).map(([value, label]) => (
            <RclButton
              key={value}
              data-testid={"who-" + value}
              className={who === value ? "button button-primary" : "button button-quiet"}
              disabled={
                locked ||
                (restricted && value !== "only_me") ||
                (item.acts_for_you && value === "every_agent")
              }
              onClick={() => void chooseWho(value)}
            >
              {label}
            </RclButton>
          ))}
        </div>
        {!restricted && !item.acts_for_you && (
          <p className="muted">
            Every agent makes the name, type and ID public to anyone who can reach this vault.
            {item.type === "login" && " Anyone can fill and submit this login in a protected browser without signing in to the vault. Choose Some agents to restrict access by identity."}
          </p>
        )}
        {item.type === "card" && <p className="muted">Cards stay with you in strict mode.</p>}
        {item.type !== "card" && who === "only_me" && (
          <p className="muted">
            In strict mode, only you. An agent asking for this is told no such login exists.
          </p>
        )}
        {item.acts_for_you && (
          <p className="inline-warning">
            This login can act for you, so it can never be given to every agent.
          </p>
        )}
        {previous && <RclButton onClick={() => void chooseWho(previous)}>Undo</RclButton>}
        {whoError && (
          <p className="inline-warning" role="alert">
            {whoError}
          </p>
        )}
      </div>
      {revealed && (
        <div className="revealed-value">
          {Object.entries(revealed).map(([key, value]) => (
            <div key={key}>
              <code>
                {key === "token" ? "Key" : key}: {value}
              </code>
              <RclButton onClick={() => void copy(value)}>
                <Clipboard size={15} />
                Copy {key === "token" ? "key" : key}
              </RclButton>
            </div>
          ))}
        </div>
      )}
      <div className="detail-actions">
        <RclButton
          data-testid="vault-reveal"
          className="button button-primary"
          shape="pill"
          variant="primary"
          icon={<KeyRound size={15} />}
          disabled={locked}
          onClick={() => onReveal(item)}
        >
          Show saved fields
        </RclButton>
        {revealed?.totp && (
          <RclButton
            className="button button-quiet"
            disabled={locked}
            onClick={() =>
              void confirm("Show a sign-in code")
                .then((pass) => getTotpCode(item.id, "personal", pass))
                .then(setTotpCode)
                .catch((caught: unknown) =>
                  setTotpError(caught instanceof Error ? caught.message : "TOTP unavailable"),
                )
            }
          >
            Show TOTP code
          </RclButton>
        )}
        {revealed?.totp && (
          <RclButton
            className="button button-quiet"
            disabled={locked}
            onClick={() => {
              const raw = revealed.totp || "";
              const uri = raw.startsWith("otpauth://")
                ? raw
                : "otpauth://totp/" +
                  encodeURIComponent(item.name) +
                  "?secret=" +
                  encodeURIComponent(raw) +
                  "&issuer=" +
                  encodeURIComponent(productName);
              void copy(uri);
            }}
          >
            Copy authenticator link
          </RclButton>
        )}
        <RclButton className="button button-quiet" disabled={locked} onClick={() => onEdit(item)}>
          Edit
        </RclButton>
        <RclButton className="button button-danger" onClick={() => onTrash(item)}>
          Move to bin
        </RclButton>
      </div>
      {totpError && <p className="inline-warning">{totpError}</p>}
      {totpCode && (
        <div className="revealed-value">
          <span>Authenticator code (expires {new Date(totpCode.expires_at).toLocaleTimeString()})</span>
          <code>{totpCode.code}</code>
          <RclButton onClick={() => void copy(totpCode.code)}>Copy code</RclButton>
        </div>
      )}
      {history.length > 0 && (
        <div className="history-list">
          <span className="eyebrow">REVISION HISTORY</span>
          {history.map((record) => (
            <div className="history-row" key={record.id}>
              <strong>Revision {record.version}</strong>
              <span>{new Date(record.changed_at).toLocaleString()}</span>
              {!restored && record.version !== item.revision && (
                <RclButton
                  onClick={async () => {
                    try {
                      if (window.confirm("Restore this version?")) {
                        await restoreVersion(item.id, record.version, item.revision);
                        setRestored(true);
                        onBack();
                      }
                    } catch (err) {
                      setTotpError(err instanceof Error ? err.message : "Couldn’t restore.");
                    }
                  }}
                >
                  Restore version {record.version}
                </RclButton>
              )}
            </div>
          ))}
        </div>
      )}
      {locked && (
        <p className="inline-warning">
          <Lock size={14} />
          Unlock to see this.
        </p>
      )}
    </div>
  );
}
