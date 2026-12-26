import { useState } from "react";
import { SelectControl } from "../../components/ui/select-control";
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";
import { X } from "lucide-react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Form as RclForm } from "@vrooli/react-component-library/Form/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { PasswordInput as RclPasswordInput } from "@vrooli/react-component-library/PasswordInput/2";
import { generatePassword, updateVaultItem, type VaultItem } from "../../lib/passwordManagerApi";
import { itemLabels } from "./itemLabels";
import { ErrorBoundaryNotice } from "../../components/ui/ErrorBoundaryNotice";

export function CreateItemModal({
  onClose,
  onCreated,
  onImport,
}: {
  onImport: () => void;
  onClose: () => void;
  onCreated: (input: Record<string, unknown>) => Promise<void>;
}) {
  const [type, setType] = useState("login");
  const [name, setName] = useState("");
  const [username, setUsername] = useState("");
  const [uri, setUri] = useState("");
  const [password, setPassword] = useState("");
  const [totp, setTotp] = useState("");
  const [notes, setNotes] = useState("");
  const [cardholder, setCardholder] = useState("");
  const [number, setNumber] = useState("");
  const [expiry, setExpiry] = useState("");
  const [cvc, setCvc] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async () => {
    setBusy(true);
    try {
      if (type === "card") {
        await onCreated({
          type,
          name,
          uri,
          fields: { notes, number: number.replace(/\s+/g, ""), expiry, cvc, cardholder },
        });
        return;
      }
      const fields: Record<string, string> = { notes };
      if (type === "totp") fields.totp = totp;
      else if (type === "passkey") fields.credential_id = password;
      else if (type === "secure_note") fields.notes = notes;
      else {
        fields[type === "api_credential" ? "token" : type === "ssh" ? "private_key" : "password"] = password;
        if (totp.trim()) fields.totp = totp;
      }
      await onCreated({ type, name, username, uri, fields });
    } catch (e) {
      setError(e instanceof Error ? e.message : "Couldn’t save. Try again.");
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="modal-backdrop" role="dialog" aria-modal="true" aria-label="Add item">
      <RclForm className="modal-card" onSubmit={() => void submit()}>
        <div className="modal-header">
          <div>
            <h2>Add a login or key</h2>
          </div>
          <RclButton type="button" className="icon-button" onClick={onClose} aria-label="Close">
            <X size={18} />
          </RclButton>
        </div>
        {error && <ErrorBoundaryNotice message={error} />}
        <RclButton type="button" onClick={onImport}>
          A .env file
        </RclButton>
        <label>
          Item type
          <SelectControl
            value={type}
            onChange={(event) => {
              setType(event.target.value);
              setPassword("");
              setTotp("");
              setNumber("");
              setCvc("");
              setUsername("");
              setUri("");
            }}
          >
            {Object.entries(itemLabels).map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </SelectControl>
        </label>
        <label>
          Name
          <RclInput
            required
            value={name}
            onChange={(event) => setName(event.target.value)}
            placeholder="e.g. Production GitHub"
            autoFocus
          />
        </label>
        {type === "card" && (
          <>
            <label>
              Website for filling (optional)
              <RclInput
                value={uri}
                onChange={(e) => setUri(e.target.value)}
                placeholder="https://shop.example"
              />
            </label>
            <label>
              Name on card
              <RclInput
                value={cardholder}
                onChange={(event) => setCardholder(event.target.value)}
                placeholder="Robin Harbor"
              />
            </label>
            <label>
              Card number
              <RclPasswordInput
                label="Card number"
                value={number}
                onValueChange={setNumber}
                placeholder="4242 4242 4242 4242"
                autoComplete="cc-number"
              />
            </label>
            <label>
              Expiry
              <RclInput
                value={expiry}
                onChange={(event) => setExpiry(event.target.value)}
                placeholder="12/29"
              />
            </label>
            <label>
              Security code
              <RclPasswordInput
                label="Security code"
                value={cvc}
                onValueChange={setCvc}
                placeholder="123"
                autoComplete="cc-csc"
              />
            </label>
          </>
        )}
        {["login", "passkey", "main_email", "bank", "api_credential", "ssh"].includes(type) && (
          <>
            <label>
              {type === "ssh" ? "Server address" : "Website origin"}
              <RclInput
                value={uri}
                onChange={(event) => setUri(event.target.value)}
                placeholder={type === "ssh" ? "ssh://server.example.test:22" : "https://example.com"}
              />
            </label>
            <label>
              Username
              <RclInput
                value={username}
                onChange={(event) => setUsername(event.target.value)}
                placeholder="you@example.com"
              />
            </label>
          </>
        )}
        {!["card", "secure_note"].includes(type) && (
          <>
            <RclPasswordInput
              label={
                type === "totp"
                  ? "Sign-in code setup key"
                  : type === "passkey"
                    ? "Passkey ID (your device keeps the key)"
                    : type === "login"
                      ? "Password"
                      : "Value"
              }
              value={type === "totp" ? totp : password}
              onValueChange={type === "totp" ? setTotp : setPassword}
              placeholder="Paste or generate a value"
              autoComplete="new-password"
            />
            {type === "login" && (
              <label>
                Sign-in code setup key (optional)
                <RclInput
                  value={totp}
                  onChange={(event) => setTotp(event.target.value)}
                  placeholder="Import into an authenticator later"
                />
              </label>
            )}
          </>
        )}
        <label>
          Private notes
          <RclTextarea
            value={notes}
            onChange={(event) => setNotes(event.target.value)}
            placeholder="Only shown after an explicit reveal"
          />
        </label>
        <div className="modal-footer">
          {!["passkey", "card", "secure_note", "totp", "ssh"].includes(type) && (
            <RclButton
              type="button"
              className="button button-quiet"
              onClick={async () => {
                try {
                  setPassword((await generatePassword()).password);
                } catch {
                  setError("Couldn’t make a password. Try again.");
                }
              }}
            >
              Generate
            </RclButton>
          )}
          <span />
          <RclButton type="button" className="button button-quiet" onClick={onClose}>
            Cancel
          </RclButton>
          <RclButton type="submit" className="button button-primary" disabled={busy}>
            {busy ? "Saving…" : "Save encrypted item"}
          </RclButton>
        </div>
      </RclForm>
    </div>
  );
}

export function EditItemModal({
  item,
  onClose,
  onSaved,
}: {
  item: VaultItem;
  onClose: () => void;
  onSaved: () => void;
}) {
  const revealed = (item as VaultItem & { __revealed?: Record<string, string> }).__revealed || {};
  const [name, setName] = useState(item.name);
  const [username, setUsername] = useState(revealed.username || item.username || "");
  const [uri, setUri] = useState(revealed.uri || item.uri || "");
  const [fields, setFields] = useState<Record<string, string>>(() =>
    Object.fromEntries(Object.entries(revealed).filter(([key]) => key !== "username" && key !== "uri")),
  );
  const titles: Record<string, string> = {
    notes: "Notes",
    password: "Password",
    token: "Key",
    private_key: "Private key",
    number: "Card number",
    cvc: "Security code",
    expiry: "Expiry",
    cardholder: "Name on card",
    totp: "Sign-in code setup key",
    credential_id: "Passkey ID",
  };
  const [error, setError] = useState("");
  const submit = async () => {
    try {
      await updateVaultItem(item.id, item.revision, {
        type: item.type,
        name,
        username,
        uri,
        folder: item.folder,
        tags: item.tags,
        favorite: item.favorite,
        fields,
      });
      onSaved();
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "Couldn’t save your changes.");
    }
  };
  return (
    <div className="modal-backdrop" role="dialog" aria-modal="true" aria-label="Edit saved item">
      <RclForm className="modal-card" onSubmit={() => void submit()}>
        <div className="modal-header">
          <div>
            <h2>Edit saved item</h2>
          </div>
          <RclButton type="button" className="icon-button" onClick={onClose} aria-label="Close">
            <X size={18} />
          </RclButton>
        </div>
        <p className="muted">Changes here only update your saved copy.</p>
        {error && <ErrorBoundaryNotice message={error} />}
        <label>
          Name
          <RclInput required value={name} onChange={(event) => setName(event.target.value)} autoFocus />
        </label>
        <label>
          Username
          <RclInput value={username} onChange={(event) => setUsername(event.target.value)} />
        </label>
        <label>
          Origin
          <RclInput value={uri} onChange={(event) => setUri(event.target.value)} />
        </label>
        {Object.entries(fields).map(([key, value]) => (
          <div key={key}>
            {key === "notes" || key === "private_key" ? (
              <label>
                {titles[key]}
                <RclTextarea
                  value={value}
                  onChange={(event) => setFields({ ...fields, [key]: event.target.value })}
                />
              </label>
            ) : (
              <RclPasswordInput
                autoComplete="new-password"
                label={titles[key] || key}
                value={value}
                onValueChange={(next) => setFields({ ...fields, [key]: next })}
              />
            )}
            {key === "password" && (
              <RclButton
                type="button"
                onClick={async () => {
                  try {
                    const generated = await generatePassword();
                    setFields((current) => ({ ...current, password: generated.password }));
                  } catch {
                    setError("Couldn’t make a new password.");
                  }
                }}
              >
                Make a new one
              </RclButton>
            )}
          </div>
        ))}
        <div className="modal-footer">
          <span />
          <RclButton type="button" className="button button-quiet" onClick={onClose}>
            Cancel
          </RclButton>
          <RclButton type="submit" className="button button-primary">
            Save revision
          </RclButton>
        </div>
      </RclForm>
    </div>
  );
}
