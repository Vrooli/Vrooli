import{r as v,a6 as o,j as d,a7 as b}from"./main-BADpHxXS.js";const s=globalThis,x=s.__vrooliSurfaceContext??(s.__vrooliSurfaceContext=v.createContext({}));function w(){return v.useContext(x)}const _=`
:where([data-rcl-card]) { min-inline-size: 0; border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-card); background: var(--color-surface); color: var(--color-foreground); }
:where([data-rcl-card] .rcl-card__header) { display: flex; min-inline-size: 0; flex-direction: column; gap: var(--space-2xs); border-block-end: var(--border-hairline) solid var(--color-border); padding: var(--space-sm) var(--space-md); }
:where([data-rcl-card] .rcl-card__title) { color: var(--color-foreground); font-family: var(--font-sans); font-size: var(--text-heading-size); font-weight: 650; line-height: var(--text-heading-line); }
:where([data-rcl-card] .rcl-card__description) { color: var(--color-muted-foreground); font-family: var(--font-sans); font-size: var(--text-body-sm-size); line-height: var(--text-body-sm-line); }
:where([data-rcl-card] .rcl-card__content) { min-inline-size: 0; padding: var(--space-md); }

/* Surface: borderless, soft depth, the product-card treatment. */
:where([data-rcl-card][data-variant="surface"]) { border: 0; box-shadow: var(--elev-raised); }
:where([data-rcl-card][data-variant="surface"] .rcl-card__header) { border-block-end: 0; padding: var(--space-sm) var(--space-md) 0; }
:where([data-rcl-card][data-variant="surface"] .rcl-card__content) { padding: var(--space-xs) var(--space-md) var(--space-md); }

/* Inset: a tinted region inside another surface, never a card-in-card with depth. */
:where([data-rcl-card][data-variant="inset"]) { border: 0; background: var(--color-surface-muted); box-shadow: none; }
:where([data-rcl-card][data-variant="inset"] .rcl-card__header) { border-block-end: 0; padding: var(--space-sm) var(--space-md) 0; }
:where([data-rcl-card][data-variant="inset"] .rcl-card__content) { padding: var(--space-xs) var(--space-md) var(--space-md); }

/* Pastel: one deliberate tint, derived from a semantic role so it adapts. */
:where([data-rcl-card][data-variant="pastel"]) { border: 0; background: var(--rcl-card-tone-surface); color: var(--rcl-card-tone-ink); box-shadow: none; }
:where([data-rcl-card][data-variant="pastel"] .rcl-card__header) { border-block-end: 0; padding: var(--space-sm) var(--space-md) 0; }
:where([data-rcl-card][data-variant="pastel"] .rcl-card__content) { padding: var(--space-xs) var(--space-md) var(--space-md); }
:where([data-rcl-card][data-variant="pastel"] .rcl-card__title) { color: var(--rcl-card-tone-ink); }
:where([data-rcl-card][data-variant="pastel"] .rcl-card__description) { color: var(--rcl-card-tone-muted); }

:where([data-rcl-card][data-variant="pastel"][data-tone="blue"]) { --rcl-card-tone-surface: color-mix(in srgb, var(--color-info) 10%, var(--color-surface)); --rcl-card-tone-ink: color-mix(in srgb, var(--color-info) 58%, var(--color-foreground)); --rcl-card-tone-muted: color-mix(in srgb, var(--color-info) 42%, var(--color-foreground)); }
:where([data-rcl-card][data-variant="pastel"][data-tone="lavender"]) { --rcl-card-tone-surface: color-mix(in srgb, var(--color-accent) 12%, var(--color-surface)); --rcl-card-tone-ink: color-mix(in srgb, var(--color-accent) 62%, var(--color-foreground)); --rcl-card-tone-muted: color-mix(in srgb, var(--color-accent) 44%, var(--color-foreground)); }
:where([data-rcl-card][data-variant="pastel"][data-tone="peach"]) { --rcl-card-tone-surface: color-mix(in srgb, var(--color-warning) 13%, var(--color-surface)); --rcl-card-tone-ink: color-mix(in srgb, var(--color-warning) 58%, var(--color-foreground)); --rcl-card-tone-muted: color-mix(in srgb, var(--color-warning) 44%, var(--color-foreground)); }
:where([data-rcl-card][data-variant="pastel"][data-tone="mint"]) { --rcl-card-tone-surface: color-mix(in srgb, var(--color-success) 11%, var(--color-surface)); --rcl-card-tone-ink: color-mix(in srgb, var(--color-success) 58%, var(--color-foreground)); --rcl-card-tone-muted: color-mix(in srgb, var(--color-success) 44%, var(--color-foreground)); }

/* Raw-child padding, for a card that is not using the compound parts. */
:where([data-rcl-card][data-padding="compact"]) { padding: var(--space-xs); }
:where([data-rcl-card][data-padding="comfortable"]) { padding: var(--space-sm); }
:where([data-rcl-card][data-padding="spacious"]) { padding: var(--space-md); }
:where([data-rcl-card][data-padding]:not([data-padding="none"]) .rcl-card__header) { padding: 0 0 var(--space-2xs); border-block-end: 0; }
:where([data-rcl-card][data-padding]:not([data-padding="none"]) .rcl-card__content) { padding: 0; }

/* Interactive is a claim about the whole card, not a decoration: lift 1 px. */
:where([data-rcl-card][data-interactive="true"]) { transition: transform var(--dur-fast) var(--ease-standard), box-shadow var(--dur-fast) var(--ease-standard); }
:where([data-rcl-card][data-interactive="true"]:hover) { transform: translateY(-1px); box-shadow: var(--elev-floating); }
@media (prefers-reduced-motion: reduce) {
  :where([data-rcl-card][data-interactive="true"]) { transition: none; }
  :where([data-rcl-card][data-interactive="true"]:hover) { transform: none; }
}
`,n=(...c)=>c.filter(Boolean).join(" "),k=o(function({children:r,className:e,as:a="div",variant:t="default",tone:u,padding:p="none",interactive:f=!1,...l}){const{elevation:i="flat"}=w(),h=l["data-testid"],m={...t==="default"?{boxShadow:`var(--elev-${i})`}:{},...l.style},g=a;return d.jsxs(g,{className:n("rcl-card",e),"data-rcl-card":!0,"data-rcl-element":a,"data-variant":t,"data-tone":t==="pastel"?u??"blue":void 0,"data-padding":p,"data-interactive":f?"true":void 0,"data-rcl-surface-elevation":i,...l,"data-testid":h,style:m,children:[d.jsx(b,{libraryId:"react-component-library:Card",version:"1.4.2",css:_}),r]})});o(function({children:r,className:e,...a}){return d.jsx("div",{className:n("rcl-card__header",e),...a,children:r})});const y=o(function({children:r,className:e,as:a="h3",...t}){return d.jsx(a,{className:n("rcl-card__title",e),...t,children:r})}),S=o(function({children:r,className:e,...a}){return d.jsx("p",{className:n("rcl-card__description",e),...a,children:r})}),j=o(function({children:r,className:e,...a}){return d.jsx("div",{className:n("rcl-card__content",e),...a,children:r})});export{k as C,j as a,y as b,S as c};
