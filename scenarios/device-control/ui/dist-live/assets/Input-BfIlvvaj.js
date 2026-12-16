import{r as c,u as m,j as v}from"./index-XsTu406m.js";import{c as b}from"./strings.generated-CTj8h55G.js";import{S as h,m as y,r as x,a as w}from"./Button-CTrt3x5m.js";function g(t){return typeof t=="function"}function S({value:t,defaultValue:s,onChange:o}){const[n,l]=c.useState(s),r=t!==void 0,e=r?t:n,d=c.useCallback(a=>{const i=g(a)?a(e):a;r||l(i),o==null||o(i)},[r,e,o]);return[e,d]}const E=`
[data-rcl-input] {
  box-sizing: border-box;
  width: 100%;
  min-height: var(--tap-target-min);
  border: var(--border-hairline) solid var(--color-border);
  border-radius: var(--radius-control);
  background: var(--color-field);
  box-shadow: var(--elev-raised);
  color: ${h.foreground};
  padding-inline: var(--space-sm);
  font: inherit;
  transition: ${y(["border-color","box-shadow","background"])};
}
[data-rcl-input]::placeholder { color: var(--color-muted-foreground); opacity: var(--opacity-muted); }
[data-rcl-input]:hover:not(:disabled):not(:focus-visible):not([aria-invalid="true"]):not(:read-only) { border-color: var(--color-primary); }
[data-rcl-input]:focus-visible { border-color: var(--color-focus); outline: var(--border-strong) solid color-mix(in srgb, var(--color-focus) 30%, transparent); outline-offset: var(--space-3xs); }
[data-rcl-input][aria-invalid="true"],
[data-rcl-input][aria-invalid="true"]:hover:not(:disabled) { border-color: var(--color-danger); }
[data-rcl-input]:read-only:not(:disabled) {
  background: var(--color-surface-muted);
  border-color: var(--color-border);
  color: var(--color-muted-foreground);
}
[data-rcl-input]:disabled { cursor: not-allowed; opacity: var(--opacity-disabled); }
@media (prefers-reduced-motion: reduce) { [data-rcl-input] { transition: none; } }
@media (forced-colors: active) {
  [data-rcl-input]:focus-visible { outline: 2px solid Highlight; outline-offset: 2px; box-shadow: none; }
}

/* The "mobile-safe font sizing" this component has always advertised, finally
   implemented. iOS zooms the whole viewport when a text control smaller than
   16px receives focus, which on a fixed-position layout is a one-way trip.
   Deliberately at the component's own weight, so a consumer that states a size
   still wins: the promise is that the *default* is safe, not that the library
   overrules a product decision. '1em' resolves against the parent, so this is
   a floor and never an enlargement. */
@media (pointer: coarse) {
  [data-rcl-input] { font-size: max(16px, 1em); }
}
`,I=x(w.raised),k=c.forwardRef(function({className:s,type:o,value:n,defaultValue:l,onChange:r,"data-testid":e,...d},a){m("react-component-library:Input","1.3.8",E);const[i,p]=S({value:n,defaultValue:l??""}),f=u=>{p(u.currentTarget.value),r==null||r(u)};return v.jsx("input",{ref:a,type:o,value:i,"data-testid":e??"forms.input","data-rcl-input":"true",className:b(I,s),onChange:f,...d})});export{k as I};
