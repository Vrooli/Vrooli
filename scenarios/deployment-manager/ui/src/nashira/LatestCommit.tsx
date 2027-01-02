import { useMutation } from "@tanstack/react-query";
import { request } from "./shops";
import { Waiting } from "./feedback";

// Only offer the shortcut while the input is empty. Unmounting this action
// also detaches its completion callback when someone pastes a commit instead.
export function LatestCommit({ select }: { select: (commit: string) => void }) {
  const lookup = useMutation({
    mutationFn: async () => {
      const result = await request<{ commit: string }>("shops/source");
      if (!/^[a-f0-9]{40}$/.test(result.commit))
        throw new Error("Missing Git revision");
      return result.commit;
    },
    retry: false,
  });
  return (
    <div>
      <button
        type="button"
        className="b txt"
        disabled={lookup.isPending}
        onClick={() => lookup.mutate(undefined, { onSuccess: select })}
      >
        {lookup.isPending ? (
          <Waiting>Reading the latest commit…</Waiting>
        ) : (
          "Use latest commit"
        )}
      </button>{" "}
      {lookup.error ? (
        <small role="alert">
          Can’t read the server’s checkout. Paste a full commit ID above.
        </small>
      ) : (
        <small>Selects the deployment server’s last local commit.</small>
      )}
    </div>
  );
}
