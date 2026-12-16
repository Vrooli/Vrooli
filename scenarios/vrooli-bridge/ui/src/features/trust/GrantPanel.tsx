import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { create } from "@bufbuild/protobuf";

import {
  CreateGrantRequestSchema,
  grantsClient,
  ListGrantsRequestSchema,
  RevokeGrantRequestSchema,
  type CredentialGrant,
} from "../../api/grants";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";

const GRANTS_QUERY_KEY = ["trust", "credential-grants"] as const;

export function GrantPanel() {
  const queryClient = useQueryClient();
  const [nodeId, setNodeId] = useState("");
  const [logicalId, setLogicalId] = useState("");
  const [field, setField] = useState("");
  const [grantClass, setGrantClass] = useState("user_prompt");
  const [retention, setRetention] = useState("durable");
  const [revokeNotice, setRevokeNotice] = useState<string | null>(null);
  const grants = useQuery({
    queryKey: GRANTS_QUERY_KEY,
    queryFn: async (): Promise<CredentialGrant[]> => (await grantsClient.listGrants(create(ListGrantsRequestSchema))).grants,
  });
  const createGrant = useMutation({
    mutationFn: () => grantsClient.createGrant(create(CreateGrantRequestSchema, { nodeId, logicalId, field, class: grantClass, retention, generation: 1n })),
    onSuccess: async () => { setLogicalId(""); setField(""); await queryClient.invalidateQueries({ queryKey: GRANTS_QUERY_KEY }); },
  });
  const revokeGrant = useMutation({
    mutationFn: (id: string) => grantsClient.revokeGrant(create(RevokeGrantRequestSchema, { id })),
    onMutate: () => setRevokeNotice(null),
    onSuccess: (grant) => {
      setRevokeNotice(grant.purgeState === "pending"
        ? "Grant revoked locally; remote purge is pending until the node reconnects."
        : "Grant revoked locally.");
      void queryClient.invalidateQueries({ queryKey: GRANTS_QUERY_KEY });
    },
  });

  return (
    <div className="flex flex-col gap-4" data-testid="credential-grants-panel">
      <form className="grid gap-2 rounded border border-app-border p-4 md:grid-cols-2" onSubmit={(event) => { event.preventDefault(); createGrant.mutate(); }}>
        <label>Node<RclInput required value={nodeId} onChange={(event) => setNodeId(event.target.value)} /></label>
        <label>Logical identity<RclInput required value={logicalId} onChange={(event) => setLogicalId(event.target.value)} placeholder="namespace/name" /></label>
        <label>Field<RclInput required value={field} onChange={(event) => setField(event.target.value)} /></label>
        <label>Class<RclSelect options={[{ value: "user_prompt", label: "user_prompt" }, { value: "remote_fetch", label: "remote_fetch" }, { value: "infrastructure", label: "infrastructure" }]} value={grantClass} onValueChange={(selectedValue) => setGrantClass(selectedValue)}></RclSelect></label>
        <label>Retention<RclSelect options={[{ value: "durable", label: "durable" }, { value: "ephemeral", label: "ephemeral" }]} value={retention} onValueChange={(selectedValue) => setRetention(selectedValue)}></RclSelect></label>
        <RclButton type="submit" disabled={createGrant.isPending}>Create metadata-only grant</RclButton>
      </form>
      {grants.isError && <p role="alert">Unable to load credential grants.</p>}
      {revokeNotice && <p role="status">{revokeNotice}</p>}
      <div className="flex flex-col gap-2" aria-label="Credential grants">
        {(grants.data ?? []).map((grant) => (
          <div className="flex items-center justify-between rounded border border-app-border p-3" key={grant.id}>
            <span>{grant.nodeId} · {grant.logicalId}:{grant.field} · {grant.class}/{grant.retention} · generation {grant.generation.toString()} · {grant.receiptAccepted && grant.ackedGeneration >= grant.generation ? `held; receipt ${grant.receiptAt ? new Date(Number(grant.receiptAt.seconds) * 1000).toLocaleString() : "recorded"}` : grant.receiptReason ? `refused: ${grant.receiptReason}` : "delivery pending"}</span>
            <RclButton type="button" onClick={() => revokeGrant.mutate(grant.id)} disabled={revokeGrant.isPending}>Revoke</RclButton>
          </div>
        ))}
        {!grants.isLoading && (grants.data ?? []).length === 0 && <p className="text-app-muted-foreground">No active grants.</p>}
      </div>
    </div>
  );
}
