# hostreq

This governed Go package is owned by the Vrooli repository. Its package
manifest is the machine-readable adoption and lifecycle record.

Desktop bundle callers should pass the actual target platform to
`EvaluateEligibility`. A declared platform list is a support boundary: an
unsupported target returns `ineligible` with the declared platforms and keeps
the resolved requirement available for a later supported-target retry. An
empty platform list remains platform-agnostic.
