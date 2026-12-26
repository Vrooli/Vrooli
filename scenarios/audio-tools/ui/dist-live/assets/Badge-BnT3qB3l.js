import{a6 as v,j as s}from"./main-BADpHxXS.js";const x=(e,r)=>{if(typeof document>"u"||!r.trim()||document.querySelector(`style[data-rcl-sheet="${e.replace(/[^a-zA-Z0-9_-]/g,"\\$&")}"]`))return;const a=document.createElement("style");a.dataset.rclSheet=e,a.setAttribute("data-rcl-sheet",e),a.textContent=r,document.head.insertBefore(a,document.head.firstChild)};x("primitives/Badge/versions/1.0.5/Badge.css",`[data-rcl-badge] {
  display: inline-flex;
  align-items: center;
  gap: var(--space-2xs, 0.25rem);
  border: 1px solid transparent;
  border-radius: var(--radius-pill, 9999px);
  padding: 0.125rem 0.625rem;
  font-size: var(--font-size-xs, 0.75rem);
  font-weight: 500;
  line-height: 1.25;
}
[data-rcl-badge][data-size="sm"] { padding: 0.125rem 0.5rem; font-size: 0.625rem; }
[data-rcl-badge][data-size="lg"] { padding: 0.25rem 0.75rem; font-size: var(--font-size-sm, 0.875rem); }
[data-rcl-badge][data-tone="neutral"] { --badge-fg: var(--color-muted-foreground); --badge-bg: var(--color-muted, transparent); --badge-border: var(--color-border, transparent); }
[data-rcl-badge][data-tone="primary"] { --badge-fg: var(--color-primary-foreground, white); --badge-bg: var(--color-primary); --badge-border: var(--color-primary); }
[data-rcl-badge][data-tone="info"] { --badge-fg: var(--color-info-foreground); --badge-bg: color-mix(in srgb, var(--color-info) 14%, var(--color-surface)); --badge-border: color-mix(in srgb, var(--color-info) 35%, transparent); }
[data-rcl-badge][data-tone="success"] { --badge-fg: var(--color-success-foreground); --badge-bg: color-mix(in srgb, var(--color-success) 14%, var(--color-surface)); --badge-border: color-mix(in srgb, var(--color-success) 35%, transparent); }
[data-rcl-badge][data-tone="warning"] { --badge-fg: var(--color-warning-foreground); --badge-bg: var(--color-warning-subtle); --badge-border: color-mix(in srgb, var(--color-warning) 35%, transparent); }
[data-rcl-badge][data-tone="danger"] { --badge-fg: var(--color-danger-foreground); --badge-bg: var(--color-danger-subtle); --badge-border: color-mix(in srgb, var(--color-danger) 35%, transparent); }
[data-rcl-badge][data-custom-color="true"] { --badge-fg: color-mix(in srgb, var(--badge-custom-color) 50%, var(--color-foreground)); --badge-bg: color-mix(in srgb, var(--badge-custom-color) 14%, var(--color-surface)); --badge-border: color-mix(in srgb, var(--badge-custom-color) 35%, transparent); }
[data-rcl-badge] { color: var(--badge-fg); background: var(--badge-bg); border-color: var(--badge-border); }
[data-rcl-badge][data-appearance="outline"] { background: transparent; }
[data-rcl-badge][data-appearance="ghost"] { background: color-mix(in srgb, currentColor 5%, transparent); }
[data-rcl-badge] .rcl-badge__action,
[data-rcl-badge] .rcl-badge__remove { color: inherit; font: inherit; cursor: pointer; }
[data-rcl-badge] .rcl-badge__action { border: 0; background: none; padding: 0; }
[data-rcl-badge] .rcl-badge__remove { border: 0; background: none; padding: 0 0.125rem; }
[data-rcl-badge] button:focus-visible { outline: 2px solid currentColor; outline-offset: 2px; }
`);const h={neutral:["neutral","soft"],default:["neutral","soft"],secondary:["neutral","soft"],primary:["primary","solid"],info:["info","soft"],success:["success","soft"],warning:["warning","soft"],danger:["danger","soft"],destructive:["danger","soft"],error:["danger","soft"],outline:["neutral","outline"],staged:["success","soft"],unstaged:["warning","soft"],untracked:["neutral","soft"],conflict:["danger","soft"],active:["info","solid"],paused:["warning","solid"],ghost:["neutral","ghost"]},_=v(function({variant:r,tone:a,size:l="default",color:o,onClick:t,onRemove:n,removeLabel:i="Remove",children:c,style:b,"aria-label":g,...u}){const[f,m]=r?h[r]:[a??"neutral","soft"],d=!!(t||n);return s.jsxs("span",{"data-testid":"primitives.badge","data-rcl-badge":!0,"data-tone":f,"data-appearance":m,"data-size":l,"data-custom-color":o?"true":void 0,"data-interactive":d||void 0,role:d?"group":"status","aria-label":g??(d?void 0:`Status: ${r??a??"default"}`),style:{...b,...o?{"--badge-custom-color":o}:{}},...u,children:[t?s.jsx("button",{type:"button",className:"rcl-badge__action","aria-label":g,onClick:t,children:c}):c,n&&s.jsx("button",{type:"button",className:"rcl-badge__remove","aria-label":i,onClick:p=>{p.stopPropagation(),n()},children:"×"})]})});export{_ as B};
