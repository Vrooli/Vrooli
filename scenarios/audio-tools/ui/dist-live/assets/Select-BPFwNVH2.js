import{r as m,j as e,ae as f}from"./main-CKeBh2Ow.js";const x=`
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
  transition: border-color var(--dur-quick) var(--ease-standard), background-color var(--dur-quick) var(--ease-standard), box-shadow var(--dur-quick) var(--ease-standard);
}
[data-rcl-select][data-variant="toolbar"] { background: transparent; border-color: transparent; }
[data-rcl-select][data-variant="toolbar"]:hover:not(:disabled) { background: var(--color-surface-muted); }
[data-rcl-select]:hover:not(:disabled):not([data-variant="toolbar"]) { border-color: var(--color-border-strong); }
[data-rcl-select]:focus-visible { outline: none; border-color: var(--color-focus); box-shadow: var(--focus-ring); }
[data-rcl-select][aria-invalid="true"] { border-color: var(--color-danger); }
[data-rcl-select][aria-invalid="true"]:hover:not(:disabled) { border-color: var(--color-danger); }
[data-rcl-select]:disabled { cursor: not-allowed; opacity: var(--opacity-disabled); }
[data-rcl-select]:is([data-variant="compact"], [data-variant="toolbar"]) {
  inline-size: auto;
  max-inline-size: 100%;
  min-inline-size: 0;
  padding-block: var(--space-3xs);
  font: var(--text-body-sm);
}
[data-rcl-select][data-variant="compact"] { min-inline-size: min(10rem, 100%); }
[data-rcl-select][data-variant="toolbar"] { padding-inline: var(--space-2xs); }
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
`,g=m.forwardRef(function({options:s,placeholder:r,variant:l="field",testId:c="forms.select","data-testid":n,onChange:t,onValueChange:d,value:o,defaultValue:v,...i},b){const u=a=>{t==null||t(a),d==null||d(a.currentTarget.value)};return e.jsxs(e.Fragment,{children:[e.jsx(f,{libraryId:"react-component-library:Select",version:"2.0.4",css:x}),e.jsxs("select",{...i,ref:b,value:o,defaultValue:o===void 0?v??(r!==void 0?"":void 0):void 0,"data-rcl-select":!0,"data-rcl-selector":"forms.select","data-variant":l,"data-testid":n??c,onChange:u,children:[r!==void 0&&e.jsx("option",{value:"",disabled:i.required||void 0,children:r}),s.map(a=>e.jsx("option",{value:a.value,disabled:a.disabled,children:a.label},a.value))]})]})});export{g as S};
