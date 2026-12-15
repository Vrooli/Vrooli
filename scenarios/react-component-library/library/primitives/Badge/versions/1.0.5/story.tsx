import { Badge, type BadgeSize, type BadgeVariant } from "./Badge";

const variants: BadgeVariant[] = [
  "neutral",
  "default",
  "secondary",
  "primary",
  "info",
  "success",
  "warning",
  "danger",
  "destructive",
  "error",
  "outline",
  "staged",
  "unstaged",
  "untracked",
  "conflict",
  "active",
  "paused",
  "ghost",
];
const sizes: BadgeSize[] = ["default", "sm", "lg"];

export function ToneNeutral() {
  return <Badge tone="neutral">Neutral</Badge>;
}
export function ToneInfo() {
  return <Badge tone="info">Info</Badge>;
}
export function ToneSuccess() {
  return <Badge tone="success">Success</Badge>;
}
export function ToneWarning() {
  return <Badge tone="warning">Warning</Badge>;
}
export function ToneDanger() {
  return <Badge tone="danger">Danger</Badge>;
}

export function CustomColor() {
  return <Badge color="#6366f1">Custom color</Badge>;
}

export function VariantMatrix() {
  return (
    <div className="flex flex-wrap gap-2">
      {variants.map((variant) => (
        <Badge key={variant} variant={variant}>
          {variant}
        </Badge>
      ))}
    </div>
  );
}

export function SizeMatrix() {
  return (
    <div className="flex items-center gap-2">
      {sizes.map((size) => (
        <Badge key={size} size={size}>
          {size}
        </Badge>
      ))}
    </div>
  );
}
