import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { request } from "./shops";

interface Settings {
  phases: string[];
  active: Record<string, string>;
}

export function PhasePauses({ app }: { app: string }) {
  const client = useQueryClient();
  const key = ["deployment-pauses", app];
  const path = "build-pauses/" + encodeURIComponent(app);
  const [choice, choose] = useState("");
  const [hours, setHours] = useState(1);
  const info = useQuery({
    queryKey: key,
    queryFn: () => request<Settings>(path),
    retry: false,
    refetchInterval: 60000,
    enabled: !!app,
  });
  const update = useMutation({
    mutationFn: (change: { phase: string; hours: number }) =>
      request<Settings>(path, change),
    onSuccess: (settings) => client.setQueryData(key, settings),
  });
  const phases = info.data?.phases ?? [];
  const phase = phases.includes(choice)
    ? choice
    : phases.includes("integration")
      ? "integration"
      : phases[0];
  const active = Object.entries(info.data?.active ?? {}).filter(
    ([, until]) => Date.parse(until) > Date.now(),
  );
  return (
    <details>
      <summary>
        Test Genie ·{" "}
        {info.error
          ? "Check connection"
          : info.isPending
            ? "Checking phases…"
            : active.length
              ? active.map(([name]) => name).join(", ") + " paused"
              : "Full suite"}
      </summary>
      {info.error ? (
        <button className="b" onClick={() => void info.refetch()}>
          Retry loading phases
        </button>
      ) : (
        phase && (
          <>
            <p>
              Applies to future deployment checks for {app}. Paused tests stay
              visible in Review.
            </p>
            {active.map(([name, until]) => (
              <div className="drow" key={name}>
                <div>
                  <strong>{name}</strong>
                  <small>Paused until {new Date(until).toLocaleString()}</small>
                </div>
                <button
                  className="b sm"
                  disabled={update.isPending}
                  onClick={() => update.mutate({ phase: name, hours: 0 })}
                >
                  Resume
                </button>
              </div>
            ))}
            <label>
              Test phase
              <select value={phase} onChange={(e) => choose(e.target.value)}>
                {phases.map((name) => (
                  <option key={name}>{name}</option>
                ))}
              </select>
            </label>
            <label>
              Pause for
              <select
                value={hours}
                onChange={(e) => setHours(Number(e.target.value))}
              >
                <option value={1}>1 hour</option>
                <option value={24}>1 day</option>
                <option value={72}>3 days</option>
              </select>
            </label>
            <button
              className="b"
              disabled={update.isPending}
              onClick={() => update.mutate({ phase, hours })}
            >
              Pause {phase}
            </button>
            {update.error && <p role="alert">{update.error.message}</p>}
          </>
        )
      )}
    </details>
  );
}
