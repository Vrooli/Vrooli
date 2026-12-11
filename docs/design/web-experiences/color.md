# Color Selection

Color is chosen after the page's job and visual thesis are clear. There is no house palette that fits every offer.

## Decision sequence

1. Record any existing brand or product colors. Reuse them when the page must belong to that identity.
2. Name the page's visual ground and subject: for example, archival paper and a disputed row, a night field and a bright signal, or a gallery wall and a single object.
3. Create semantic roles: `canvas`, `surface`, `text`, `text-muted`, `accent`, `action`, `focus`, `border`, and `success / warning / error`. A small static page may combine roles; give each role one job.
4. Start with two or three core hues and a neutral range. Add a signal color only if the meaning warrants it. Let the primary subject own the strongest chroma; make the action easy to find without making every section loud.
5. Check text/background contrast, focus indication, and state distinctions after the full palette is applied. Do not encode state by hue alone.
6. Inspect the whole page and a grayscale view. If hierarchy collapses without color, fix scale, spacing, weight, or shape.

WCAG 2.2 AA sets a minimum text contrast ratio of 4.5:1 for ordinary text and 3:1 for large text. Treat these as thresholds, not an aesthetic recipe; calculate each foreground/background pair rather than guessing from hue. See [W3C's contrast guidance](https://www.w3.org/WAI/WCAG22/Understanding/contrast-minimum.html).

## Starting palette families

These are starting relationships, not required themes. Bind values to semantic roles, then verify each text pair and state in the chosen context.

| Palette family | Core relationship | Signal relationship | Useful starting direction |
|---|---|---|---|
| **Ink and paper** | Warm paper against blue-black ink | Cobalt or ultramarine action; vermilion for exceptions; ochre as a rare marker | Editorial, archive, printed artifact |
| **Night signal** | Near-black blue or green against warm light text | One luminous mint, amber, or coral signal | Monitoring, live demo, nocturnal imagery |
| **Field and specimen** | Deep botanical green against bone or muted plant color | Acid citrus or warm orange in small areas | Craft, environment, food, field work |
| **Gallery and object** | Warm neutral wall with restrained black typography | Let the photographed object supply most color | Art, product, portfolio |
| **Laboratory** | Cool pale ground and deep blue-green text | Cyan/teal for process, orange/red for a real exception | Measurement, comparison, technical evidence |
| **Signal poster** | One strong flat field and a high-value text color | A second ink marks one fact, object, or action | A short, high-impact campaign page |

## Six tested starting palettes

Use these as adaptable examples when the brief does not supply brand colors. The listed contrast figures cover only the named text/ground or button pairs; recalculate every other pair after changing any value.

| Name | Canvas / body text | Surface | Action background / label | Signal background / label | Checked pair ratios |
|---|---|---|---|---|---|
| **Evidence paper** | `#F4EEE0` / `#14232A` | `#FFFDF6` | `#174BFA` / `#FFFDF6` | `#C83224` / `#FFFDF6` | Body 13.93:1; action 6.03:1; signal 5.24:1 |
| **Night signal** | `#101820` / `#F5F3E9` | `#17242C` | `#B9EF66` / `#101820` | `#FF886E` / `#101820` | Body 16.09:1; action 13.29:1; signal 7.67:1 |
| **Botanical field** | `#F1F1DC` / `#173C32` | `#FFFFFF` | `#276749` / `#FFFFFF` | `#B64E3A` / `#FFFFFF` | Body 10.62:1; action 6.73:1; signal 5.07:1 |
| **Printed tactile** | `#F1E7D4` / `#29221D` | `#F8F5EC` | `#8D2B32` / `#FFFFFF` | `#B77922` / `#221A10` | Body 12.77:1; action 8.32:1; signal 4.72:1 |
| **Electric dark** | `#161425` / `#F6F4FF` | `#232139` | `#A4F542` / `#161425` | `#FF7849` / `#161425` | Body 16.63:1; action 13.54:1; signal 6.92:1 |
| **Cool technical** | `#EDF4F5` / `#142F3A` | `#FFFFFF` | `#12657A` / `#FFFFFF` | `#A23E2C` / `#FFFFFF` | Body 12.59:1; action 6.63:1; signal 6.44:1 |

Ratios were calculated from the listed sRGB values using the WCAG relative-luminance formula on 2026-12-10. They are not contrast certification for a whole page. Hover, focus, disabled, muted, translucent, and text-over-image states need their own review.

## Avoid these shortcuts

- Do not copy a familiar SaaS palette just because the offer is software.
- Do not pick colors from mood words alone. Translate each word into lightness, chroma, temperature, and material.
- Do not assume a 60/30/10 split is universal. A poster, a landing page, and an application use color differently.
- Do not assign semantic meaning to a color that conflicts with the product's established status colors.
- Do not put body text over detailed imagery without a stable text field or scrim.

## Color review card

```text
Brand colors to preserve:
Visual ground:
Primary subject:
Canvas / surface / text roles:
Action color and reason:
Status colors and labels:
Text contrast pairs checked:
Focus and non-color state cue:
Grayscale hierarchy result:
```
