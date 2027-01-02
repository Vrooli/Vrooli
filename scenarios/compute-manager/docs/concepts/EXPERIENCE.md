# Experience Design

What Compute Manager is compared to, which page matters most and what the design
answers for. [`experience/`](../../experience/README.md) is the contract a
validator reads and [`DESIGN.md`](../../DESIGN.md) is the look. Where this page
disagrees with either, they win.

## The Comparison

A provider's own list of servers, and the moment in it where you notice
something has been running since March.

Those lists are good at showing what exists and poor at showing what it has cost,
because the money lives in a billing section nobody opens until the invoice
comes. Compute Manager puts the money and the end on the card. For finish, the
bar is Device Control.

## The Primary Surface

**Your computers**, at `/`. It answers two questions: what do I have, and does
anything need me?

What needs the person comes first, with what to press. Below it is every computer
once, owned or rented, with what it is doing, how full it is, its price and its
end. Many computers become a list you can search, and the idle ones fold away.
On a phone it is the same page in one column, and nothing is left out.

A computer that went quiet says since when. **An old reading shown as new, and
zero shown for unknown, are the failures this page exists to prevent.**

## What The Design Is Accountable For

1. **Every cost is shown before it happens.** One price for the whole job, its
   end and the most it can cost stand beside the button that agrees to them. A
   lost answer never buys twice.
2. **Gone means gone.** A rental is called ended when the provider confirms it.
   Until then it is still charging, and the first page says so.
3. **There is no turn off.** A server that is only switched off costs the same.
   A rental ends, or it is parked for less. An end says what it takes with it,
   and copies the files home first.

## Information Architecture

| Page | Address | The question it answers |
|---|---|---|
| Your computers | `/` | What do I have, and does anything need me? |
| A computer | `/computers/:id` | How is it doing, and what does it cost? |
| Get more | `/get-more` | Where can this run, and for how much? |
| Costs | `/costs` | Where does the money go? |
| Accounts | `/accounts` | Who may spend, and who keeps watch? |

Activity, planning a task, ending, parking and receipts are panels over any page,
so a person is never sent away from what they were doing. System Monitor uses the
same panels for the same things.

## Cross-References

- `path:DESIGN.md`: the look, the rules and the states
- `path:experience/README.md`: the typed contract
- `path:docs/concepts/UI-ARCHITECTURE.md`: where the code is
- `path:docs/concepts/FLOWS.md`: the journeys behind these pages
