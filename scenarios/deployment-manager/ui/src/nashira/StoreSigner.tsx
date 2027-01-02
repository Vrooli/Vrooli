import { useMutation, useQueryClient } from "@tanstack/react-query";
import { request } from "./shops";
import type { Seller } from "./officeState";

export type Signer = {
  revision: number;
  fingerprint: string;
  updated_at?: string;
};

export function SigningIdentity({
  path,
  signer,
  label,
  done,
}: {
  path: string;
  signer: Signer;
  label: string;
  done: () => void;
}) {
  const client = useQueryClient();
  const save = useMutation({
    mutationFn: (fingerprint: string) =>
      request<Signer>(
        path,
        { fingerprint, expected_revision: signer.revision },
        "PUT",
      ),
    onSuccess: (record) => {
      client.setQueryData([path], record);
      done();
    },
  });
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        const value = new FormData(event.currentTarget).get("fingerprint");
        if (typeof value === "string")
          save.mutate(value.replace(/[:\s]/g, "").toLowerCase());
      }}
    >
      <p>
        Copy the SHA-256 fingerprint of the {label}. Keep private keys in your
        signing service.
      </p>
      <label className="field">
        Public fingerprint
        <input
          name="fingerprint"
          required
          defaultValue={signer.fingerprint}
          spellCheck={false}
          autoComplete="off"
          maxLength={128}
          pattern="(?:[A-Fa-f0-9]{2}[: ]?){31}[A-Fa-f0-9]{2}"
          title="Enter 64 hexadecimal characters, optionally separated by colons or spaces."
        />
      </label>
      <p>
        This records the intended signer. Verify the signature on each build
        before submitting.
      </p>
      {save.error && (
        <p role="alert">
          {save.error.message}{" "}
          <button
            className="b"
            type="button"
            onClick={() => void client.invalidateQueries({ queryKey: [path] })}
          >
            Reload
          </button>
        </p>
      )}
      <div className="dbtn">
        <button className="b pri" disabled={save.isPending}>
          Save fingerprint
        </button>
        {signer.fingerprint && (
          <button
            type="button"
            className="b"
            disabled={save.isPending}
            onClick={() => save.mutate("")}
          >
            Clear selection
          </button>
        )}
      </div>
    </form>
  );
}

export function ManagedLinuxKey({
  seller,
  path,
  signer,
}: {
  seller: Seller;
  path: string;
  signer: Signer;
}) {
  const client = useQueryClient();
  const create = useMutation({
    mutationFn: (values: FormData) =>
      request<Signer>(
        path,
        {
          name: values.get("name"),
          email: values.get("email"),
          confirm_managed_key: true,
        },
        "PUT",
      ),
    retry: false,
    onSuccess: (record) => client.setQueryData([path], record),
  });
  if (signer.fingerprint)
    return (
      <>
        <h2>Managed Linux signer</h2>
        <p>
          Scenario to Desktop uses this GPG fingerprint for every release
          profile of this app.
        </p>
        <code style={{ overflowWrap: "anywhere" }}>{signer.fingerprint}</code>
      </>
    );
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        create.mutate(new FormData(e.currentTarget));
      }}
    >
      <p>
        Scenario to Desktop will create or reuse this app’s managed GPG key. The
        signing name and email are public. Credential Authority keeps the
        private key.
      </p>
      <label className="field">
        Publisher name
        <input
          defaultValue={seller.name}
          name="name"
          required
          maxLength={150}
        />
      </label>
      <label className="field">
        Publisher email
        <input
          defaultValue={seller.email}
          name="email"
          type="email"
          required
          maxLength={254}
        />
      </label>
      <label className="reset-play">
        <input type="checkbox" required />
        Enable signing for all release profiles of this app.
      </label>
      <div className="dbtn">
        <button className="b pri" disabled={create.isPending}>
          {create.isPending ? "Checking managed key…" : "Set up managed key"}
        </button>
      </div>
      {create.error && (
        <p role="alert">
          {create.error.message}{" "}
          <button
            type="button"
            className="b"
            onClick={() => void client.invalidateQueries({ queryKey: [path] })}
          >
            Refresh signing
          </button>
        </p>
      )}
    </form>
  );
}
