import{r as m,j as a,af as x}from"./main-JMaYW3bm.js";const f=`
[data-rcl-select] {
  box-sizing: border-box;
  inline-size: 100%;
  max-inline-size: 100%;
  min-inline-size: 0;
  min-block-size: var(--tap-target-min);
  padding: var(--space-xs) var(--space-sm);
  border: var(--border-hairline) solid var(--color-border);
  border-radius: var(--radius-control);
  background: var(--color-field);
  color: var(--color-foreground);
  font: var(--text-body);
  transition: border-color var(--dur-quick) var(--ease-standard), box-shadow var(--dur-quick) var(--ease-standard);
}
[data-rcl-select]:hover:not(:disabled) { border-color: var(--color-border-strong); }
[data-rcl-select]:focus-visible { outline: none; border-color: var(--color-focus); box-shadow: var(--focus-ring); }
[data-rcl-select][aria-invalid="true"] { border-color: var(--color-danger); }
[data-rcl-select]:disabled { cursor: not-allowed; opacity: var(--opacity-disabled); }
[data-rcl-select][data-variant="compact"] {
  inline-size: auto;
  max-inline-size: 100%;
  min-inline-size: min(10rem, 100%);
  min-block-size: var(--tap-target-min);
  padding-block: var(--space-3xs);
  font: var(--text-body-sm);
}
[data-rcl-select][data-variant="toolbar"] {
  inline-size: auto;
  max-inline-size: 100%;
  min-inline-size: 0;
  min-block-size: var(--tap-target-min);
  padding-block: var(--space-3xs);
  padding-inline: var(--space-2xs);
  font: var(--text-body-sm);
}
@media (pointer: coarse) {
  [data-rcl-select] { font-size: max(16px, var(--text-body-size)); }
  [data-rcl-select]:is([data-variant="compact"], [data-variant="toolbar"]) {
    font-size: max(16px, var(--text-body-sm-size));
  }
}
@media (prefers-reduced-motion: reduce) {
  [data-rcl-select] { transition: none; }
}
@media (forced-colors: active) {
  [data-rcl-select]:focus-visible { outline: 2px solid SelectedItem; outline-offset: 2px; box-shadow: none; }
}
`,y=m.forwardRef(function({options:o,placeholder:r,variant:l="field",testId:c="forms.select","data-testid":n,onChange:t,onValueChange:i,value:d,defaultValue:v,...s},b){const u=e=>{t==null||t(e),i==null||i(e.currentTarget.value)};return a.jsxs(a.Fragment,{children:[a.jsx(x,{libraryId:"react-component-library:Select",version:"2.0.3",css:f}),a.jsxs("select",{...s,ref:b,value:d,defaultValue:d===void 0?v??(r!==void 0?"":void 0):void 0,"data-rcl-select":!0,"data-rcl-selector":"forms.select","data-variant":l,"data-testid":n??c,onChange:u,children:[r!==void 0&&a.jsx("option",{value:"",disabled:s.required||void 0,children:r}),o.map(e=>a.jsx("option",{value:e.value,disabled:e.disabled,children:e.label},e.value))]})]})});export{y as S};
