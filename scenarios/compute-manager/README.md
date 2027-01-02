# Compute Manager

Shows the computers you own and rent, what they cost, and rents more when you need them.

- **What it costs is beside every computer**, with its end time. Nothing is rented before a review shows the price, and nothing past the monthly limit.
- **A rental ends on time, and there is no stop.** A server that is switched off usually still costs the full price. End deletes it. Park saves an image first, so it can come back.
- **It deletes only what its own rental made.** A server it finds in your account and did not rent is shown, and you decide.

Connecting a computer you already own is free. Renting uses your own account at a provider,
or Vrooli credit for servers that other Vrooli apps order.

> **Nothing has been rented from a real provider yet.** Everything is tested against pretend
> providers. What is open is in [PROBLEMS.md](docs/internal/PROBLEMS.md), and what each target
> is proved by is in [requirements](requirements/README.md).

## What You Get

- Five pages: your computers, one computer, get more, costs and accounts. System Monitor shares their parts, from [`packages/compute-ui`](../../packages/compute-ui/README.md).
- A CLI that can do everything the pages can.
- A watcher for another computer, which ends rentals while this one is off.
- An API for Deployment Manager, System Monitor and other apps.

## Run It

```bash
make setup
make start
make open
```

[QUICKSTART.md](docs/QUICKSTART.md) has the steps, and `make help` lists the rest.

## Rent A Computer

Look with `compute-manager rental offers`, review one with
`compute-manager rental rent <offer> --for 3h`, and do it with the `apply` command the
review prints. See [the runbook](docs/operations/RUNBOOK.md#review-a-provider-purchase).

For the worker behind the website checks that LPBS sells, see
[compare a website verification worker](docs/operations/RUNBOOK.md#compare-a-website-verification-worker).

## Who May Do What

On the computer itself anyone may look, and plan a task that costs nothing. Money, limits and accounts need the
person who runs this installation: their password sign-in, their Cloudflare
Access identity through the tunnel, or the packaged app's session. The page
asks only when a button needs it, and the review stays on screen. An agent
acts only inside the allowance a person gave it. Deployment Manager uses its
own authority for the servers it ordered. An id or a key alone gives no access.
A web page of another address is refused, whoever is signed in.

The CLI asks for the password at the terminal when a command needs it and
stores nothing. It never asks an agent or a script.

## Customize Safely

- Business rules live in `api/internal/<domain>`. The pages, the CLI and the handlers only translate.
- Contracts live in `packages/proto/schemas/compute-manager/v1`. Change them there, then run `make -C packages/proto generate SCENARIO=compute-manager` from the repository root, and `make endpoints` here.
- Every endpoint is a Connect call. A plain HTTP path needs a `RESTException` with a reason.
- A provider's name appears only in its own adapter folder and its one row in `api/internal/provider/catalog/catalog.go`. See [provider support](docs/reference/provider-support.md).
- Colours, type and rules are in [DESIGN.md](DESIGN.md), and where the page code is in [UI-ARCHITECTURE.md](docs/concepts/UI-ARCHITECTURE.md).
- Before any test, read [what keeps it away from the live store and your keys](docs/internal/TESTING.md#before-any-test).
- Change [PRD.md](PRD.md) and `requirements/` with the behaviour, and dependencies only through Scenario Dependency Analyzer.

## Documentation Map

| Need | Read |
|---|---|
| What it should do | [PRD.md](PRD.md), [requirements](requirements/README.md) |
| How it is built | [ARCHITECTURE.md](docs/concepts/ARCHITECTURE.md), [DOMAINS.md](docs/concepts/DOMAINS.md), [FLOWS.md](docs/concepts/FLOWS.md), [DATA.md](docs/concepts/DATA.md), [INTEGRATIONS.md](docs/concepts/INTEGRATIONS.md) |
| The pages | [EXPERIENCE.md](docs/concepts/EXPERIENCE.md), [experience](experience/README.md) |
| Run it and repair it | [RUNBOOK.md](docs/operations/RUNBOOK.md), [troubleshooting](docs/guides/troubleshooting.md), [DEPLOYMENT.md](docs/operations/DEPLOYMENT.md), [OBSERVABILITY.md](docs/operations/OBSERVABILITY.md) |
| Look something up | [CLI](docs/reference/cli-commands.md), [API](docs/reference/api-endpoints.md), [settings](docs/reference/configuration.md) |
| Test it | [TESTING.md](docs/internal/TESTING.md), [SEAMS.md](docs/internal/SEAMS.md) |
| Why it is so | [DECISIONS.md](docs/internal/DECISIONS.md), [SECURITY.md](docs/internal/SECURITY.md) |
| Selling compute | [MONETIZATION.md](docs/business/MONETIZATION.md), [GO-TO-MARKET.md](docs/business/GO-TO-MARKET.md), [provider terms](docs/reference/provider-survey.md) |
| Which providers it supports | [provider support](docs/reference/provider-support.md) |
