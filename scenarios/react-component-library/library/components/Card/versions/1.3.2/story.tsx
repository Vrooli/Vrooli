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
