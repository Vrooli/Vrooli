# Device Studio native archive fixture

These exact owner-exported package members are copied from the EX15 run's
`evidence/device-studio-to-rcl-fixture-20261208/device-shot-package/`.
The source is a normal `shots export-bundle` output with package SHA-256
`45a4d6cc51bb053d8b5c1d28007d3fc2544105c3830131748a7bb008aff4edee`.
It contains a synthetic 2x1 PNG and draft-incomplete shot, not a screenshot or
capture. Tests zip the members for the RCL archive REST API and assert exact
readback bytes; this fixture does not establish real-device fidelity.
