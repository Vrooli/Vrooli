# Compute Manager

Use [the experience contract](experience/index.json) for pages and testable behaviour. The pictures this look was agreed from are kept with the [redesign](../../.vrooli/work/compute-manager-redesign/screens/).

## Intent

A person should see which computers they have, what each one costs and when it ends, and be able to rent, keep, park or end one knowing the price before and the proof after. Compute Manager is about computers. System Monitor is about the work on them. Both draw a computer, a task and a price with [the same pieces](../../packages/compute-ui/README.md).

## Pages

| Page | Question | First thing to do |
| --- | --- | --- |
| Your computers at `/` | What do I have, and does anything need me? | Open a computer, or answer what needs you. |
| A computer at `/computers/:id` | How is it doing, and what does it cost? | Plan a task on it, or change when it ends. |
| Get more at `/get-more` | Where can this run? | Choose what to run and for how long. |
| Costs at `/costs` | Where does the money go? | Read a day, or take a saving. |
| Accounts at `/accounts` | Who may spend, and who keeps watch? | Connect a provider or set the limit. |

Activity opens from the header over any page. An address that leads nowhere shows Your computers. What a person picked on Get more is in the address, so a link or a reload gives the same page.

## Rules

- Start from what someone runs. Fill in what it needs and say where the figure comes from: measured, from the model's size, typed, or only a guess.
- A computer the person has is tried first. A paid place is never picked while a free one works.
- Every cost is shown before it happens: one price for the whole job, its end, and the most it can cost, beside the button that agrees to it.
- There is no way to turn a rental off. **End** means gone, confirmed by the provider. **Park** means cheap to keep. Never write stop, pause or suspend about a computer.
- An end names every task on the computer and where it goes. Files are copied first.
- Say when something isn't known. Never show an old reading as new, and never write zero for unknown.
- A figure is "our count" until the provider agrees.
- Offer Undo only where the server can really take it back.
- One word for one thing: provider, end, park, limit, watcher.
- Nothing is shown switched off for later.
- Say less. If a sentence only repeats what the screen shows, leave it out.

## Look

Plain and calm, in the family of Device Control: warm paper, white cards, and a deep green for what a person should press. Red is only for what costs money by mistake or can't be undone. State is always written as well as coloured.

Colours are the `--vc-*` values. The light ones are [the shared defaults](../../packages/compute-ui/src/styles.css); the dark ones are in [look.css](ui/src/look.css). System Monitor gives the same names its own values.

| Role | Name | Light | Dark |
| --- | --- | --- | --- |
| Page | `--vc-bg` | `#f6f6f2` | `#0c1513` |
| Card | `--vc-card` | `#fff` | `#14201d` |
| Line | `--vc-line` | `#dfe5e0` | `#273833` |
| Text | `--vc-ink` | `#192c29` | `#e7f1ed` |
| Quiet text | `--vc-soft` | `#576a64` | `#a5b8b1` |
| What to press, and text on it | `--vc-accent`, `--vc-on` | `#116254`, `#fff` | `#5ccbab`, `#06231b` |
| Chosen | `--vc-tint`, `--vc-tintink` | `#e6f0ea`, `#116254` | `#1b322c`, `#8fe0c6` |
| Empty part of a bar | `--vc-track` | `#dce2dd` | `#2a3c37` |
| Costs money, or is lost for good | `--vc-hot`, `--vc-hotbg` | `#a53629`, `#fff2ee` | `#ff9b88`, `#33201c` |
| Used, and paid for but unused | `--vc-used`, `--vc-idle` | `#1c8a72`, `#d07f28` | `#4fbe9e`, `#e2974a` |
| Focus ring | `--vc-focus` | `#07836c` | `#8fe0c6` |

Dark is its own green, never the light one turned over. Light, dark or the computer's own choice is one button in the header.

The type is Plus Jakarta Sans for Latin letters, kept in the app, and the system's own for other scripts. A stand-in of the same width holds its place, so nothing moves when it arrives. Figures that are compared line up.

A computer is drawn as the hardware it is: a tower, a laptop, a mini or a server. The ground behind it says whether it is owned, rented until a time, or kept. Dim the picture when the computer isn't answering.

[design-tokens.css](ui/src/design-tokens.css) is generated and only serves pieces taken from the component library. Change this app's look in `look.css`.

## Layout

- Wide: pages across the top, cards in a grid, a computer's money beside its tasks. A panel comes in from the side and the page stays where it was.
- Phone: pages along the bottom, cards in one column, the panel covers the screen, and its button stays above the safe area. Everything a computer can do, a phone can do.
- Many computers become a list, and the idle ones fold into one line. One that is paid for and unused stays out.
- Every target is at least 44 pixels. The smallest width is 360.

## UX-State Contract

| State | What the person sees |
| --- | --- |
| `loading` | Shapes with the size of what is coming. Nothing jumps when it arrives. |
| `empty` | What would be here, and one way to begin. |
| `partial` | What is known, and the name of what couldn't be read. |
| `stale` | The last answer, with the time it was given, and **Try now**. |
| `request-error` | What isn't answering. The page keeps trying by itself. |

A press that costs something is sent once. If its answer is lost, the page says it isn't sure, finds out, and never buys twice, also after a reload. A change that takes time is followed to its end and said out loud wherever the person is by then.

## Accessibility

The focus moves into a panel and back to what opened it. Escape and the phone's Back close it. A new page puts the focus on its name. Curves, the day chart and bars are read with arrow keys and say their value and time in words. Changes are announced. With reduced motion, nothing slides.

Words, money, sizes, times and percentages come from one place in the person's language and time zone, with the day whenever it isn't today. English, Japanese and Arabic are complete, and Arabic runs right to left.

## Checking it

In development, `/?scene=<name>` opens any state of an invented world, and [the scripts](ui/scripts/) use it: `shots.mjs` pictures every state at computer and phone size and reports what a person would trip over, and `stories.mjs` walks whole stories by what is on the screen. None of it is in the shipped app.
