# Source Ledger proto contracts

These schemas are the wire contract for the extracted, scope-aware ledger
service. They are authored here and generated into Go, Connect-Go,
TypeScript, JavaScript, and Python bindings by the repository proto pipeline.

Corpus operations carry a scope for authorization and storage selection.
Publication mutations use the source scope. Publication retrieval uses the
publication ID and verifies recipient access independently of the original
corpus. Health and error messages are shared contracts.

Run `cd packages/proto && make generate && make lint` after changing these
schemas. Generated files under `packages/proto/gen/` are outputs and must not
be hand-edited.
