# Cross-owner package fixture

`lpbs-basic/` is a synthetic package emitted by Landing Page Business Suite's
`presentationpackage.Build` and `presentationpackage.Write` owner functions.
RCL tests import it through the normal workspace create route, exercising the
actual LPBS manifest field order, canonical digest, packet JSON bytes, and
producer region identity. It has no image bytes or external material.

Regenerate it from `scenarios/landing-page-business-suite/cli` with:

```bash
go run /absolute/path/to/scenarios/react-component-library/cli/domains/workspaces/testdata/generate-lpbs-basic.go /new/output/directory
```

The output path must not already exist. Copy the emitted directory to
`testdata/lpbs-basic/` after reviewing its text files.
