import { SurfaceProvider } from "@vrooli/react-component-library/Contracts/1";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "./Card";

export function Default() {
  return (
    <Card>
      <CardHeader>
        <CardTitle>Adoption health</CardTitle>
        <CardDescription>Current coverage across active scenarios</CardDescription>
      </CardHeader>
      <CardContent>8 scenarios have current checks.</CardContent>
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
