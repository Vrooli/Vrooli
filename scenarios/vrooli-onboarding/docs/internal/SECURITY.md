# Security

## Who may say yes

| Who | May look and plan | May change something, use or see a key |
|---|---|---|
| The person at this computer. No sign-in | yes | yes |
| The owner through their own address, where Cloudflare Access says who they are | yes | yes |
| The person at the first computer, on a computer that joined it | yes | yes, unless somebody set a limit on purpose |
| An agent that Vrooli started, or anybody who says that they are one | yes | no, also with a person's session |
| Everybody else: a phone at home, a website that points at this computer, a guest | yes, at this computer only | no. The answer says where to go on |

- A yes belongs to one plan. It names the plan and the digest of everything that
  was read. When something moved, nothing happens.
- An agent that tries to say yes is told on which page a person can.
- An answer about a computer says in `can_change` whether this caller may change it,
  by the same rule. For a joined computer both have to say yes, that one and this one.
- Giving back a rented computer takes its name, and with a name it takes a person.
  Without one the same call only follows a computer that is on its way out.

### Who is the person at this computer

Whoever opens the page or runs a command here is, and is never asked to sign in. The
page server and a tunnel run here too, so every request seems to come from here. Only
`authn.FromThisComputer` decides: each address and name that the request carries has
to be this computer. So has the page that asks (`Origin`), because any website can
post to an address of this computer. `api/internal/signin` has no rule of its own.

A request from elsewhere is not a failed proof, it is none. The owner's identity
from Cloudflare Access is asked next. Tunnel Manager says which address is theirs,
and the owner bindings of the installation say what they may do there. A made-up
proof counts for nothing.

A request may come through several page servers, for example through Portal. Each of
them passes on the first name that is not this computer's
([Who is asking](../../../../packages/api-base/SECURITY.md#who-is-asking)).

### Another computer

Bridge signs for this computer there, so nobody gets that far whom this computer
does not know (`authz.RequireSomebody`). The person here, the owner and an agent that
Vrooli started may look; a change still takes a person. That computer then decides
by its own limit. A joined computer has no way back to the first one.

Bridge takes only a caller with a proof, also from this computer. For the person here
that is a short-lived pass, which Onboarding signs with the owner's key from their
folder (`vrooli/operator-session`), and Bridge checks it against the owner it knows.
So whoever can read that folder can get one: every program of the same user.

The rule is in `api/internal/authz`. Every call is listed there by name, so a new
one is refused until somebody decided what it is.

### An agent

This is what happens, not a protection. An agent that shows the identity Vrooli gave
it only looks and plans, here and on joined computers. An agent without one looks like
the person at this computer, because it runs as the same user. It can do whatever that
person can, on every joined computer too, unless somebody set a limit there. This app
cannot tell the two apart: [known limit](PROBLEMS.md).

## Keys

- A key goes one way: from the person to the key store of the computer, in a
  request or through standard input. Never as an argument of a command.
- It comes back in no answer, log, address, settings file or browser store. One
  exception, for a person who asked: showing one key once, on its own page.
- Trying a key uses it, so it takes the same yes as giving one.
- A store that cannot be opened is said. Keys never go to a second store instead.
- A computer without a screen uses the encrypted store. It has to be set up before
  the first key: [Troubleshooting](../guides/troubleshooting.md).

The recovery sheet is every saved key in one file. Only a person who may change
the computer gets it, never an agent. Its words are made in that person's window,
must have 120 bits, travel to the computer that locks the file and nowhere else,
and are in no answer, log, address or storage. The answer says `no-store`.

Keys that come along with a house travel the same way. `PackKeys` takes what the
sheet takes: a person who may change the computer. Its words are made for that
once on the computer that asks, and the file exists only as long as it is used.

## The computer

- Only what a plan named is done, and only through the control plane.
- What needs the password of the computer is asked for there, for that one thing.
- A setting of a protection is checked against the rules of that protection before
  it is stored.

## The settings file

It holds more than this app knows, such as how far this computer trusts others. A
change names its fields and is merged into the stored file, so nothing else is
lost. An app that Vrooli needs is locked by its own file, and no setting can
unlock it.

## Answers

Every answer, also a refusal, has the headers against framing, guessing of types
and plain connections. An address that is given to a device is one that works on
that device: a phone never gets `localhost`.
