type Step = { engine: string; args: string[] };
export type Preview = {
  job_id: string;
  plan_sha256: string;
  invocations: Step[];
};

export function isPreview(
  data: Record<string, unknown>,
  job: string,
): data is Preview {
  return (
    data.job_id === job &&
    typeof data.plan_sha256 === "string" &&
    /^[a-f0-9]{64}$/.test(data.plan_sha256) &&
    Array.isArray(data.invocations) &&
    data.invocations.length > 0 &&
    data.invocations.every((item: unknown) => {
      if (!item || typeof item !== "object") return false;
      const step = item as Partial<Step>;
      return (
        typeof step.engine === "string" &&
        Array.isArray(step.args) &&
        step.args.every((arg: unknown) => typeof arg === "string")
      );
    })
  );
}
