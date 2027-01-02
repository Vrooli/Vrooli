# Troubleshooting

## I see no apps

In the desktop app, open **Apps** and check the included apps. A problem
reaching the online catalog can leave downloaded suggestions unavailable.
You can still choose an included app when its local package has been verified.

If you run from a source checkout, start Vrooli from that folder or point
`VROOLI_ROOT` at it. See the [runbook](../operations/RUNBOOK.md).

## Vrooli could not verify private access to an app’s folders

Open Cepheus from the account that will use the app. On Windows, use the
Start menu shortcut. If the profile is managed by your organization, ask
the administrator to confirm that the account can create private folders in
its own profile. Keep your existing permissions in place. Taking ownership
of the profile or running setup as an administrator can affect other apps.

If the message persists, record whether it appeared at **Review setup**
or when you chose **Add**, and include the app and Cepheus versions. A
local diagnostic named `desktop folder check refused` identifies the
step, folder role and reason. Share only those three labels. You can
leave out account names, paths and permission lists.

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
