# Who can open an address

Cloudflare Access protects managed addresses before requests reach the app. A public asset exception can allow anonymous requests under `/public`. A human declaration of public access is a separate, broader decision.

The manifest records intent. The provider policy describes who is allowed through. An outside request shows what a stranger actually receives. The `access` domain combines those observations. Review warnings in Diagnostics and use the operator tools at `/exposure` for individual findings.

## How an address is checked

**The setup.** All Access applications of the account are read, every page of
the list, with their policies and groups. Access lets the application that names
a host most closely decide and inherits nothing from a broader one. So an
application for exactly one name overrides the wildcard, however weak it is.

**From outside.** A request without any proof of identity asks for `/`, the
health path, one made-up path, and every path the setup raises doubt about. It
counts as a stranger's only if all of this holds:

- the name was looked up at a public resolver, and the connection went to that address,
  which isn't one of this computer's own networks;
- the answer came through Cloudflare (`cf-ray`), and Cloudflare got it from behind the
  tunnel (`cf-cache-status`) instead of making it itself, as it does with a challenge or a block;
- it isn't a server error (HTTP 5xx), which a failing app and a broken tunnel share;
- Cloudflare's own trace for that name says `warp=off` and `gateway=off`;
- the client was fresh: no cookies, no token, no proxy, no redirect followed.

"Open" means that the stranger got the app's own answer, compared with what the
app gives on this computer. An app's own refusal counts as reached.

| Result | Meaning | What happens |
|---|---|---|
| Asks for sign-in | The setup asks, and a stranger is led to our own team's sign-in. | Nothing. |
| Open to everyone | The setup lets everyone in. It is *proven* when a stranger got in as well. | Proven: repaired. Otherwise: told. |
| Open from this network only | A rule for a network, country or device lets some in. | Told. |
| Not known | Something couldn't be read or reached. | Told if it lasts an hour. |

## What a repair does

Only a proven finding is acted on, and only when a second look at least a minute
later says the same. The smallest step that works is taken, and the address is
looked at again:

1. An application for exactly our own names that lets everyone in is saved whole
   and removed, so the wildcard counts again.
2. If the wildcard is gone or lets everyone in, its last good copy goes back
   exactly as it was. That copy is taken while the wildcard asks for the sign-in,
   so a person's own change becomes the new copy.
3. If the address is still open, it is taken off the tunnel. The route's own
   switch stays as it is. The address comes back by itself once its sign-in is
   proven.

Tunnel Manager never writes a rule of its own that lets anybody in, except
`/public`, and never touches an application that also covers a name that isn't
ours.

## What needs a person

- Removing a rule that lets in everyone who signs in, or some by their network,
  country or device, or that can't be judged from here.
- Putting a saved application back. It is refused if it would open an address.
- Declaring an address public, with the reason. Then the check leaves it alone.

An agent may order a repair, because a repair only closes. When it names the
address and its identity is verified, a rule for exactly that name that lets
everyone past without signing in is removed on the setup alone, without waiting
for a second look, also when the route is switched off: nobody should have to
serve an app to strangers to prove that it is open. The rule is saved first, and
the record says who gave the order.

The key may lack the permission to read groups. An address whose policy names
such a group still counts as asking, because that policy always asks; who may
come in after that is what can't be read. `access history` notes it once.

A person is whoever comes with one of these proofs: the verified Cloudflare
sign-in on Tunnel Manager's own address, the packaged app's session, or a
sign-in at this computer with the owner's typed password. A token this computer
gives to any program doesn't count, and neither does a request that also brings
an agent's identity. A terminal alone carries none of these proofs. Use an authenticated operator session for human-only decisions.

## Publishing

`exposure expose` and `config sync` put a new name on the tunnel only once its sign-in is proven. Access stands before the tunnel, so this
can be seen as soon as the DNS record exists. The name is looked at again right
after, and taken off if it doesn't ask.

## Sign-in coordinates for the apps

Tunnel Manager also tells each app which Access audience and team domain to
check a sign-in against. An audience valid for one app must not be accepted by
another. If the Cloudflare credential can't read the organization, set
`VROOLI_CLOUDFLARE_ACCESS_TEAM_DOMAIN` once on Tunnel Manager. A wildcard
application that had to be created again has a new audience; the apps pick it up
within five minutes.
