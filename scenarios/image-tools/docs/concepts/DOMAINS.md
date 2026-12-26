# What each part owns

## Pictures

An asset connects an original with its locations. A picture records decisions about that asset or a new creation. Joining albums changes membership only. A selected version can change while the original stays intact.

## Tools and makers

A tool says what the person wants. A maker supplies a way to do it. Change the maker to change local requirements, expected time, price or applicable licence. A saved tool packages steps with questions to ask on the next use.

## Execution

A recipe identifies reusable work. A job records an attempt. A revision keeps the person's choices. A decision records whether an action can proceed and which obligations apply. Treating these identifiers as interchangeable loses information when an edit changes, a job restarts or the audience changes.

## Ownership

The owner controls the library and its guest restrictions. Other apps state their intended use. A model or an input may impose restrictions even when the person owns the picture. See [permissions](../reference/permissions.md).

## Domain Inventory

| Domain | Responsibility | Primary Archetype | Source Paths |
|---|---|---|---|
| Library | Originals, names, albums, searches, imports and recovery | service | `api/internal/library` |
| Pictures | Revisions and the dependencies of each step | mutation | `api/internal/steps` |
| Tools | Published inputs, makers, runtime bindings and examples | query | `api/internal/capability` |
| Decisions | Review, agreements, visible covers and delivery conditions | validation | `api/internal/safety` |
| Jobs | Queue, cancellation, retries and receipts | orchestration | `api/internal/jobs` |
| Installation | Local, shared and guest access | validation | `api/internal/access` |
| Models | Inventory, acquisition and explicit offload | provider | `api/internal/models` |
| Presentation | Photos, Studio, Make, Toolkit and settings | composition-root | `ui/src` |

See [architecture](ARCHITECTURE.md), [flows](FLOWS.md), [data](DATA.md) and [test boundaries](../internal/SEAMS.md).
