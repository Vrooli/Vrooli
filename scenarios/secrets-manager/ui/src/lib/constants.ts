export const severityAccent: Record<string, string> = {
  critical: "border-app-danger/60 bg-app-danger/10 text-app-danger",
  high: "border-app-warning/60 bg-app-warning/10 text-app-warning",
  medium: "border-app-warning/40 bg-app-warning/5 text-app-warning",
  low: "border-app-success/50 bg-app-success/5 text-app-success"
};

export type Intent = "good" | "warn" | "danger" | "info";

export const intentAccent: Record<Intent, string> = {
  good: "border-app-success/30 bg-app-success/5 text-app-success",
  warn: "border-app-warning/40 bg-app-warning/10 text-app-warning",
  danger: "border-app-danger/40 bg-app-danger/10 text-app-danger",
  info: "border-app-info/40 bg-app-info/10 text-app-info"
};

export const classificationTone: Record<string, string> = {
  infrastructure: "bg-app-info/15 text-app-info border-app-info/40",
  service: "bg-app-accent/10 text-app-accent border-app-accent/40",
  user: "bg-app-warning/10 text-app-warning border-app-warning/40"
};
