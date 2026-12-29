# Quickstart — Prose Studio

Open **Library** to find work, start a piece or review a draft. If the studio is running, skip to **3 — Open**.

## Prerequisites

Run these commands from `scenarios/prose-studio` in an initialized Vrooli checkout. Before upgrading an installation with existing work, review the [storage rehearsal](operations/DESK.md).

## 1 — Setup

```bash
make setup
```

## 2 — Start

```bash
make start
vrooli scenario wait prose-studio
```

## 3 — Open

```bash
make open
```

Choose **New**, enter a title and paste a paragraph. Open the piece, give feedback and save a note. Find that note through search. Try [reviewing an edit](guides/studio-v5.md) and inspect **Versions** before exporting. Manual editing works without model access.

## 4 — Inspect the same library

```bash
prose-studio status
prose-studio write desk list --json
```

Keep the output private. Use a returned piece ID when following the [CLI guide](reference/cli-commands.md).

## 5 — Run the tests

```bash
make test
```

For a failing phase, see [testing](internal/TESTING.md) and [troubleshooting](guides/troubleshooting.md).
