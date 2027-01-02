# Public Website Workflow

Use this workflow for a new public website or a meaningful redesign. Keep the working brief, design decision, code, and review evidence in the website's existing home. Do not create a second project tracker for routine design work.

| Stage | Work | Exit evidence |
|---|---|---|
| 1. Frame the offer | Record visitor, offer, outcome, evidence, boundaries, next action, constraints, and desired result. Mark unknowns. For each material claim, record its source, exact version/date, and evidence state. | A fresh reader can explain who it serves, what it offers, why it is credible, and the next step. Unknown claims stay visible. |
| 2. Choose a direction | Read the offer and proof, then use [the direction catalog](directions.md) to shortlist options. Compare both when exactly two directions fit; if three or more fit, compare the three that differ most in visual medium, composition, and proof. If only one fits, record why and continue. | A one-sentence visual thesis ties the page's image or object, type, color, layout, proof, and motion choice together. Concepts differ in medium or story, not only color. |
| 3. Prototype the risky part | Build a runnable first-screen and proof-section draft in the lightest form that exposes hierarchy, imagery, interaction, and responsive behavior. A static HTML page is often enough. Use a clickable prototype only when flow uncertainty needs it. | The draft can be inspected at target desktop and phone sizes. The primary action is illustrative unless its real destination exists. |
| 4. Implement the complete page | Keep the working stack when it fits. Use semantic structure, visible keyboard focus, accessible names, and truthful states. Show the decision-relevant proof sample in the default reading path; put secondary raw rows, hashes, and methodology behind clearly named disclosures. Keep price, scope, material limitations, and the effect of the primary action visible before it. Describe success, validation, failure, retry, and recovery only at the level the actual action owner supports. | The page works in its intended delivery shape. Offer, proof, limits, and primary action agree. No placeholder claim looks real or implies stronger evidence than exists. |
| 5. Inspect the served page | Review desktop, phone, the first screen, strongest proof, primary action, and page flow. When content or artwork depends on hydration, media, canvas, SVG, or animation, capture the actual rendered page after startup and after motion settles; DOM text alone does not prove the visual appeared. Operate links and controls. Where authorized, inspect the action's success, validation, failure, retry, and recovery states; otherwise label a local demonstration as illustrative. Check keyboard access, reduced motion, image behavior, and narrow or awkward widths when relevant. | Findings point to a specific layer: offer, art direction, content, composition, interaction, asset, responsive behavior, or implementation. A failed visual layer has a useful fallback instead of an empty hero or proof area. Keep screenshots and measurement context beside the work. |
| 6. Refine and repeat | Fix the highest-impact finding first. Return to the brief when the offer is unclear; return to the direction when the page feels generic; return to the layout when hierarchy fails; return to code for a contained defect. Re-serve the changed page and review the affected view. | No material comprehension, trust, task, accessibility, responsive, or functional defect remains. Remaining uncertainty is named. Stop when another pass would add preference changes without better evidence. |
| 7. Audit the delivery | Check links, forms, responsive overflow, assets, contrast, focus, keyboard operation, reduced-motion behavior, and page performance with available tools. Choose deeper SEO, privacy, security, or analytics checks only when the page requires them. | Record exactly what was measured, in which browser/environment, and what was not measured. A local result is not a field Core Web Vital. |
| 8. Handoff | Point to the page entry point, brief, selected direction, served review evidence, working interactions, illustrative behavior, known limits, and run instructions. Keep publication or external contact as a separate authorized action. | Another agent can resume the work without reconstructing the offer or design decision. |

## Keep claims at their evidence level

For each material product, performance, buyer, or commercial claim, track what the artifact actually shows:

| Evidence state | What it supports | What it does not support by itself |
|---|---|---|
| Product brief, source, or test specification | The intended offer or behavior; a reason to inspect it | A working current release, a successful run, or a customer outcome |
| Local run on a named version | The observed behavior under that recorded setup | Independent repeatability, field performance, or buyer demand |
| Independent replay on the same version | A second operator could reproduce the recorded path | General availability, human comprehension, or sales |
| Uncoached audience task | What those participants understood and completed in that trial | Conversion or broad market demand |
| Field measurement or paid delivery | The specific observed result in that population and period | Results outside its recorded scope |

Bind captures and measurements to the page, product version, and source artifacts they show. A mockup or screenshot proves appearance; it does not prove the depicted action works. A test assertion proves only what its recorded run actually exercised. Keep evidence age and known failure states visible, and recheck evidence when its version or validity window changes.

## Route findings to their owner

| Finding | Route |
|---|---|
| Visitor, offer, claim, or action is unclear | Return to the brief and content order. |
| Page is polished but forgettable or mismatched | Return to the visual thesis and compare a materially different direction. |
| Task journey or user behavior is unknown | Use `prompt-manager skill read ux` and gather usability evidence. |
| Page has substantial product-like interaction or scenario UI | Use `prompt-manager skill read experiential-ui-design`. |
| Motion is part of the selected idea | Use `prompt-manager skill read web-motion-design` and [the motion catalog](motion.md). |
| Direction holds but finish is inconsistent | Use `prompt-manager skill read polish`. |
| A specific page or interaction has measured performance problems | Use `prompt-manager skill read performance`. |

Do not promote every stage into a separate skill. Keep orchestration in the common practice, reusable options in the catalogs, deterministic checks in tools, and specialist decisions in conditional skills.
