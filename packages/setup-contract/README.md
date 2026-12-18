# setup-contract

`setup-contract` is the shared authority for canonical Vrooli host setup
profiles, profile aliases, environment names, the setup/v1 Selection schema
version, and the machine-readable profile query surface.

The control-plane CLI (`vrooli setup profiles`), installers, and Bridge
onboarding resolve this registry instead of restating profile names, aliases,
or phase policy in their own modules. It is a leaf package in the repository Go
module and carries no dependencies of its own.
