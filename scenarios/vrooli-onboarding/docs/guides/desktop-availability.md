# Optional desktop availability

Desktop availability is an optional choice on the Windows computer itself. It
is separate from joining another computer through a look-only invitation and
separate from the small Windows connection for approved inventory.

## What it changes

Device Control should show a linked computer even before anyone shares a screen.
That listing does not start sharing or grant access. What you can do on the
computer depends on the access the desktop owner allows and on an active
sign-in, consent, sharing status and any permissions granted separately.

Turning on desktop availability changes only this computer's availability
choice and reconciles the existing per-account Bridge agent service. It does not
pair a computer, open a session, start capture or grant a permission. The
desktop's own owner approval and Device Control's session checks still apply.

Turning it off stops this choice for this computer. It does not revoke
permissions already granted or end a session that is already open.

## What is needed

This choice is for Windows x64 with the full local Vrooli installation and its
matching signed release, including the signed desktop companion. The small
look-only Windows connection cannot turn it on. On other platforms, or when the
matching signed release or companion is missing or changed, Onboarding says so
plainly and offers no shortcut.

## How to use it

1. Open **Computers**, then **Desktop availability**, or open **House rules >
   Windows connection** and scroll to **Desktop availability**.
2. Review the current state. Blockers say what is missing and name the supported
   next step.
3. Choose **Review turning on** or **Review turning off**. Review changes
   nothing and shows what will happen, including whether the existing agent
   service restarts and whether local owner approval is still needed.
4. Confirm the exact review, or leave it as it is. If the state changed while
   you read, Onboarding asks you to review again. A refused or failed change is
   reported without claiming that permissions or sessions changed.

Only the person at that computer who may change it can turn desktop availability
on or off. Opening the page or joining another computer never triggers a review,
control request or permission request.
