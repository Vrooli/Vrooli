# Contributing to Trace

## Initialization Protocol

Read the [product requirements](../PRD.md), start with the [first project](QUICKSTART.md) and inspect the result on a narrow screen. For isolated testing, import the [broken section link](reference/private-execution.md) using a disposable project. No browser account, publishing permission or model key is necessary for source inspection.

## Architecture Rules

Keep user intent and records in PostgreSQL. Validate the caller, project and revision in the API before a change. Release a database lock before calling a peer. On return, check project access and scope again. Only a receiving owner can confirm that its side effect happened.

## Where to change a workflow

Find the boundary in [domains](concepts/DOMAINS.md). A new observation needs a source, time and invalidation rule. A new action also needs an access check, a duplicate-handling rule, an observable result and a recovery path. Map the action to [test evidence](internal/TESTING.md) and update the [workflow guide](concepts/FLOWS.md).
