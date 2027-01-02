# Inspect your first customer journey

## Prerequisites

Use a Vrooli installation with PostgreSQL. Pick one meaningful action, such as reaching a booking form. For an unpublished page, keep a copy of its HTML locally. Check for private information before importing it.

## 1 — Setup

Choose a test project name that distinguishes the audience and goal. A website can be shared by several projects. Each has separate evidence and permissions.

## 2 — Start

Run from the repository root.

```sh
vrooli scenario start seo-optimizer
vrooli scenario wait seo-optimizer
vrooli scenario port seo-optimizer
```

## 3 — Open

Open the UI port and choose **Add site**. Provide the exact URL and customer action. Use **Save without visiting** when you want to inspect saved HTML first. Choose **Plan without a website** for an idea without a destination.

## 4 — Check one action

In **Checks**, inspect the response, desktop and phone separately. For a reproducible failure use the [winter guide example](reference/private-execution.md). Open **Now**, select the failed action, and review the private proposal. Verify that the replacement reaches the expected section with keyboard and touch. A candidate remains private until the site owner reviews and releases it.

## 5 — Run the tests

Run `test-genie execute seo-optimizer unit docs --wait`. For database and browser prerequisites, see [testing](internal/TESTING.md). If the app cannot open, follow [troubleshooting](guides/troubleshooting.md).
