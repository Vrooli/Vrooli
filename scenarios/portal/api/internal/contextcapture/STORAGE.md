# Context Capture storage behavior

Context Capture stores metadata in Portal's database and original PNG bytes in
the `portal/contextcapture/blobs` artifact directory resolved by `api-core/storage`
as `ClassData`. `VROOLI_STORAGE_ROOT` and `VROOLI_DATA_ROOT` are supported
storage configuration inputs. The runtime resolves the blob directory when
Portal starts.

The database record and blob directory must remain a matched storage set. If a
deployment changes the configured data root without migrating the Context
Capture blobs, reads and import retries return an unavailable result. The
owner retains the database reservation, and delete or expiry cleanup does not
remove its metadata while the selected blob store cannot confirm the original
artifact. Restore the prior root or migrate the complete artifact set before
retrying. No automatic cross-root search or copy is performed.

This contract is covered at current source with a real SQLite metadata owner,
the production storage resolver, and filesystem blob stores. It does not claim
a live Portal restart, automatic root migration, shared/network filesystem
behavior, or served API recovery.
