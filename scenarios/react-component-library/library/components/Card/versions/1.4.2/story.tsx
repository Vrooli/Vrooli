import { SurfaceProvider } from "@vrooli/react-component-library/Contracts/1";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "./Card";

export function Default() {
  return (
    <Card as="div" variant="default" padding="none">
      <CardHeader>
        <CardTitle>Adoption health</CardTitle>
        <CardDescription>Current coverage across active scenarios</CardDescription>
      </CardHeader>
      <CardContent>8 scenarios have current checks.</CardContent>
    </Card>
  );
}

export function SemanticHost({ args }: { args: { as: "div" | "section" | "article" } }) {
  const title = args.as === "article" ? "Incident summary" : "System health";
  return (
    <Card as={args.as} aria-label={title} padding="spacious">
      <CardTitle as="h2">{title}</CardTitle>
      <p>Current host measurements.</p>
    </Card>
  );
}

export function HeaderOnly() {
  return (
    <Card>
      <CardHeader>
        <CardTitle>No drift detected</CardTitle>
        <CardDescription>The review queue is clear.</CardDescription>
      </CardHeader>
    </Card>
  );
}

export function LongContent() {
  return (
    <Card>
      <CardHeader>
        <CardTitle>Workspace configuration review</CardTitle>
        <CardDescription>
          A deliberately long description demonstrates wrapping without breaking the card header or
          pushing the primary content beyond its readable measure.
        </CardDescription>
      </CardHeader>
      <CardContent>
        Review and apply all pending workspace configuration changes before publishing the next
        adoption report.
      </CardContent>
    </Card>
  );
}

export function Raised() {
  return (
    <SurfaceProvider value={{ elevation: "raised" }}>
      <Card role="region" aria-label="Adoption health">
        <CardHeader>
          <CardTitle>Adoption health</CardTitle>
          <CardDescription>Current coverage across active scenarios</CardDescription>
        </CardHeader>
        <CardContent>8 scenarios have current checks.</CardContent>
      </Card>
    </SurfaceProvider>
  );
}

export function Surface() {
  return (
    <Card variant="surface" padding="comfortable">
      <h3>Live now</h3>
      <p>Two commissions are writing.</p>
    </Card>
  );
}

export function SurfaceHeader() {
  return (
    <Card variant="surface">
      <CardHeader>
        <CardTitle>This week</CardTitle>
        <CardDescription>Research writes over seven days</CardDescription>
      </CardHeader>
      <CardContent>187 writes</CardContent>
    </Card>
  );
}

export function Pastel() {
  return (
    <Card variant="pastel" tone="lavender" padding="comfortable">
      <h3>A review is due</h3>
      <p>Experience engineering · seven topics</p>
    </Card>
  );
}

export function Inset() {
  return (
    <Card variant="inset" padding="compact">
      <p>Recommendation: permit exactly one fresh POST.</p>
    </Card>
  );
}

export function Interactive() {
  return (
    <Card
      variant="surface"
      padding="comfortable"
      interactive
      role="link"
      tabIndex={0}
      aria-label="Open live now"
    >
      <h3>Live now</h3>
      <p>Two commissions are writing.</p>
    </Card>
  );
}

export function Spacious() {
  return (
    <Card padding="spacious">
      <h3>Spacious</h3>
      <p>Room for a deliberate pause.</p>
    </Card>
  );
}

export function Blue() {
  return (
    <Card variant="pastel" tone="blue" padding="comfortable">
      <h3>Blue tone</h3>
    </Card>
  );
}

export function Mint() {
  return (
    <Card variant="pastel" tone="mint" padding="comfortable">
      <h3>Mint tone</h3>
    </Card>
  );
}

export function Peach() {
  return (
    <Card variant="pastel" tone="peach" padding="comfortable">
      <h3>Peach tone</h3>
    </Card>
  );
}
