import { ResourceDetail, type ResourceDetailProps } from "./ResourceDetail";

/** The retry callback is a function, which args cannot carry; the specimen logs it. */
export function Detail({
  args,
  log,
}: {
  args: Omit<ResourceDetailProps, "onRetry">;
  log: (name: string, ...eventArgs: unknown[]) => void;
}) {
  return <ResourceDetail {...args} onRetry={() => log("retry")} />;
}
