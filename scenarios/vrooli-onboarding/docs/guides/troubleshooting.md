# Troubleshooting

## I see no apps

The files of the apps are not where Vrooli looks. Start it from its own folder, or
set `VROOLI_ROOT` to that folder. More: [Runbook](../operations/RUNBOOK.md).

## A key is missing

An app starts without its key, and says what it cannot do. So you can give the key
later, and start nothing again.

`vrooli credentials doctor` tells apart a key that nobody gave, a store that does
not answer, and a computer without a store. Each has its own remedy, and it is
named.

## This computer has no screen

The key stores of Linux, macOS and Windows need somebody who is signed in on a
screen. A server has nobody. There Vrooli uses an encrypted file. Set it up once:

```bash
vrooli credentials store init
vrooli credentials store status
```

With a TPM it opens by itself after a restart. Without one, open it once after each
sign-in with `vrooli credentials store unlock`.

Vrooli never changes from one store to the other by itself. Keys in two places are
worse than a store that says it is closed.

## Settings cannot be changed on my phone

Sign in first. Being in the same network is not enough:
[who may say yes](../internal/SECURITY.md).
