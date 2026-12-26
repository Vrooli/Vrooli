# Security: Compute Manager

This app can make servers that cost money, and delete them. So it holds as little as it
can: no provider key, no card, no wallet, no SSH key and no permission on another computer.
Its database tells a thief what is rented. It can't rent or end anything.

## Data Sensitivity

| Data | Why it matters |
|---|---|
| Rentals, their addresses and receipts | An address names a real machine on the internet. A receipt shows what a person spends |
| Reviews and operations | A digest and a key let nobody in. Every call is checked again |
| Computers and their hours of use | They show when a person works |
| Files of ended rentals | A person's own files, kept for 30 days. Data Backup Manager holds them |
| A server's first start | It holds Bridge's public key. The provider can read it, so nothing secret goes in |

What this app doesn't hold, and who does: provider keys, the credential authority; sign-ins,
`scenario-authenticator`; trust and SSH, `vrooli-bridge`; what agents may spend, `treasury`;
credit and cards, `landing-page-business-suite`.

## Auth And Authorization

The API decides. The pages and the CLI only pass things on.

| Caller | May | Proof |
|---|---|---|
| Anyone at this computer | Look, review, test a key with calls that only read, see the tasks, and plan one that costs nothing | None |
| A device in the home network | Look, and see what an offer would cost. Of a task it sees the title, the times, how far it is and who asked. It plans none | None |
| The owner, from anywhere | All of that, and rent, change, end, set the limit, connect accounts, choose the watcher, answer agents | `authn.ProvenOwner`: their typed password, the packaged app's own session, or their Cloudflare Access identity through the tunnel |
| A person the owner's own tunnel lets in | Look, also at the accounts | Their Cloudflare Access identity |
| Another signed-in person | Their own rentals and credit | An account with `compute-manager:read` |
| An agent | Look, end what it rented, and spend inside its allowance | A verified agent identity. `treasury` decides about money, with the agent's own proof |
| Deployment Manager | Its own servers, through `InstanceService` | A token for its own audience and scope |

- **Money always needs the owner**, also at this computer. A granted scope is not enough, because an account can be given one without that person.
- **An agent never counts as a person.** It can't answer its own request, keep a computer on without an end, agree to later rounds or raise a limit.
- **The CLI** asks for the password in the terminal when a command needs it and stores nothing. It never asks an agent or a script.
- Without proof the answer is `Unauthenticated`. Somebody else who is signed in gets `PermissionDenied`.

### Which page asks

Every request first meets one gate, `front` in `api/internal/app/app.go`. A browser adds the
sign-in cookie by itself, whichever page asks. So the gate refuses a request from a page of
another address, "this page may not ask that", unless it carries a proof of its own in a
header. `api/internal/app/doors_test.go` tries every address of the app as a foreign page.

The session cookie is HttpOnly and SameSite=Lax. Cookies ignore ports, so another server on
this computer can receive it when the browser visits it.

### What "at this computer" is worth

A request counts as made here when every address on it is this computer's. It says where a
request comes from and never who made it: every program here looks the same, agents too.

**It is only as good as the page servers in front.** One that passes a call on without saying
where it came from, also another app's that embeds this one, makes the network look like this
computer, and nothing here can tell. So nothing that costs money rests on it.
[DEPLOYMENT.md](../operations/DEPLOYMENT.md#runtime-requirements) says how to check.

### What "in the home network" is worth

A device at home looks without a sign-in, a guest's phone too. `api/internal/ownership/home.go`
decides who that is. System Monitor has the same functions, and `TestBothAppsKnowTheSameHome`
fails when one of the two changes alone. The device's address and the address it asked
for must both exist only inside a local network, or it asked by this computer's own name. That
keeps out a website that points its own name here, anything through a tunnel or a proxy, and a
call that Bridge brought. `TestWhatIsOpenWithoutASignIn` holds the list of what is open. A new
call stays closed until somebody adds it there.

No answer in that list holds a key, a token or a link with a proof. It does hold the addresses
of rented servers and the names of computers.

Three things that look like reading are closed or cut short for such a device:

- **Testing a key** asks the provider with the stored key and keeps the answer. From anywhere but
  this computer it needs the owner.
- **A review** is only worked out for renting an offer. It has no digest and leaves no row, so there
  is nothing to press. Every other review asks the provider or the rented computer, and needs a sign-in.
- **A task that nobody named** is called "A task". System Monitor calls it by its command, and a
  command can hold a password. The owner, a verified agent and the person at this computer read the
  command. No rental, receipt or computer's name keeps it.
  A computer rented for tasks keeps the name in its rent only when System Monitor knows every
  task and a person named them. Otherwise it is called by its size, and gets the title a
  person gave as soon as System Monitor has saved the task.

Prices are read at a provider at most once in ten minutes, however many devices look,
and at most once a minute while it does not answer.

### Passed on to other apps

The browser only calls this app. `api/internal/app/signin.go` lists each call it passes on, by
name: joining a computer to Bridge, tasks to System Monitor. The caller's own proof goes along,
never one of this app's, and an agent's call is never passed on. Seeing tasks and planning a
free one need this computer or the owner. System Monitor closes them to other devices at home
too, because a task holds its command as it was typed. What a task costs comes back here as a review.

## Secrets

| Secret | Where it is | Used for |
|---|---|---|
| A provider's keys: only look, rent, and the watcher's own | The credential authority, under `vrooli/compute-manager`. The fields are in `.vrooli/service.json` | Read at each call. Where a provider has no smaller key, what the person allowed binds the full one |
| The watcher's key | Sealed by Bridge into the credential store of the computer that keeps watch. Taken back when the watcher is removed | Ending rentals while this computer is off |
| The subscription session | The credential authority, `vrooli/lpbs-account` | Vrooli credit |
| The owner's proof for Bridge | Their sign-in session on this computer (`operatorsession`), else the credential authority or `VROOLI_BRIDGE_API_TOKEN` | Joining a rental, starting System Monitor, moving files and serving the watcher once the person's request is over. While it is there, their own proof is passed on, except a sign-in through the tunnel, which Bridge can't read. It's wider than it should be: see [PROBLEMS.md](PROBLEMS.md#background-work-uses-the-owners-whole-sign-in) |

- **A key is typed on its own page,** never here, in a chat, or in a command.
- **A key is never in the database, a setting, an argument, a log or an answer.**
- **No provider key goes to a rented computer.** It could rent more. A rental can't be the watcher.
- **A pretend key goes only to a pretend provider, and a real one only to a real one.** `api/internal/provider/rentable/rentable.go` checks it for every program.

## Threat Model

| Threat | What stands against it |
|---|---|
| A page on the internet, or of another app here, uses the owner's sign-in | The gate above. A foreign page gets nowhere |
| An agent, or a text it read, wants to rent | Off until a person allows it. Then Treasury's allowance, the monthly limit, and a question above it |
| The same request twice, or a lost answer | One key and one review make one rental. The record is written before the provider hears of it |
| A server is deleted by mistake | Only by exact id, only what the rental's own create request made, and only while it carries our mark |
| A provider key of another account | The account is checked before anything is ended. "Not found" there proves nothing |
| The app forgets a server | Every account is compared with our rentals. A stranger is shown and never deleted |
| This computer is off when a rental ends | A watcher on another computer. Without one the review says so before a person rents |
| The watcher's computer is stolen | Its key can end rentals. At DigitalOcean it can't create any. Elsewhere it can do more, and choosing it says so |
| A server on the internet is broken into | It holds no key of ours. Bridge owns what it may do |

## Security Gaps

| Gap | What it means |
|---|---|
| **A hostile program under the person's own user account** | It can read the signing key, the databases and the browser's cookies. No app can stop that. It needs a separate account for keys, which belongs to the Secrets Manager. The sign-in stops agents, web pages, other devices and accidents |
| **A page server that hides its caller** | See [above](#what-at-this-computer-is-worth) |
| **No limit on how often a caller may ask** | A program here can keep the providers busy. It can't spend |
| **No real provider has been tried** | The keys' limits are those of the documentation |
| **Not made for several customers** | One installation belongs to one person |

## Cross-References

- [DATA.md](../concepts/DATA.md): what is stored and for how long
- [Identity and authentication](../../../../docs/concepts/IDENTITY-AND-AUTHENTICATION.md)
- [ERROR-HANDLING.md](ERROR-HANDLING.md): what never appears in an error or a log
- [RUNBOOK.md](../operations/RUNBOOK.md#rotate-a-provider-credential): changing a key
