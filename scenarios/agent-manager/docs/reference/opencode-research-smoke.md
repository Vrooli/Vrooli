# OpenCode managed research smoke test

On 2026-12-21 OpenCode 2.3.2 launched through Agent Manager's codec pipe with sandbox mode off. Run `4bc11335-697a-475e-a527-6b1dadb21ee3` recorded a native session and Research Desk verified delivery of the prompt-carried objective. The upstream key had expired. That receipt establishes launch and delivery only.

The installed CLI replay `TestOpenCodeGoalLocalProvider/expired_provider` uses two loopback providers. The first rejects the request with the observed key-expiry message. The second reads the fixture and follows the goal until its turn budget ends. The original activation receipt must still match after the switch. Run from the scenario API directory with

```sh
go test -tags integration ./internal/orchestration -run '^TestOpenCodeGoalLocalProvider$/^expired_provider$' -count=1 -v
```

OpenCode declares only the in-place codec pipe for this path. Agent Manager owns the goal loop. There is no native objective capability in this receipt.
