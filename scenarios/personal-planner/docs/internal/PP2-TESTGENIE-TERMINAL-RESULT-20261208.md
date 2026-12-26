# PP2 Test Genie terminal result — 2026-12-08

The mission check `pp2-acceptance` for target `T01` was first evaluated by
`model_checks.py` from `make test`. The check recorded exit 0 as a pass, but
`make test` had only submitted a server-owned Test Genie run. Its receipt is
`check-pp2-acceptance-t01-20261208T061520485755Z.json` under the Personal
Planner maturity topic's `model/receipts/` directory.

The exact wait command printed at admission was followed once. Test Genie
terminal output for run `20261208-061519-e0657933` reports verdict `FAIL`, with
20 phases passed, 4 failed, 1 skipped and 3 not evaluated. The owner `runs
show` projection identifies the failed phases as `experience`, `docs`, `unit`
and `proto`; `workflow`, `experience-contract` and `launch-video-media` were
not evaluated. The run lasted 567 seconds and ended at 2026-12-08 06:24:50Z.

This terminal result supersedes the command-exit pass for the same `T01`
check. It is evidence that the full current suite did not pass; it is not
evidence that T01's first-use journey has dedicated browser coverage. The
separate `pp2-first-day` check remains unrun for desktop and phone.
