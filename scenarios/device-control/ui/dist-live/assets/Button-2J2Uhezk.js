import{r as f,u as y,j as o}from"./index-DwGYojcr.js";import{w as z,I as w,i as k}from"./strings.generated-dt7wYqzV.js";const S={foreground:"var(--color-foreground)"},C={controlPadding:"var(--control-padding)"},d=(...r)=>r.filter(Boolean).join(" "),j={interaction:"var(--dur-quick) var(--ease-standard)",enter:"var(--dur-moderate) var(--ease-enter)",exit:"var(--dur-quick) var(--ease-exit)",spring:"var(--dur-moderate) var(--spring-subtle)"},I=(r,a="interaction")=>(Array.isArray(r)?r:[r]).map(n=>`${n} ${j[a]}`).join(", ");d("bg-[var(--color-primary)]","text-[var(--color-primary-foreground)]","border-transparent"),d("bg-[var(--color-surface)]","text-[var(--color-foreground)]","border-[var(--color-border)]"),d("bg-transparent","text-[var(--color-foreground)]","border-transparent"),d("bg-[var(--color-danger)]","text-[var(--color-primary-foreground)]","border-transparent");d("min-h-[var(--control-size-sm)]","px-[var(--space-sm)]","text-[var(--text-label)]"),d("min-h-[var(--control-size-md)]",`px-[${C.controlPadding}]`,`text-[${S.foreground}]`),d("min-h-[var(--control-size-lg)]","px-[var(--space-md)]","text-[var(--text-label)]");const h=r=>`color-mix(in srgb, var(${r}) 8%, black)`,B={primary:{background:"var(--color-primary)",borderColor:"var(--color-primary)",color:"var(--color-primary-foreground)"},secondary:{background:"var(--color-surface)",borderColor:"var(--color-border)",color:"var(--color-foreground)"},ghost:{background:"transparent",borderColor:"transparent",color:"var(--color-foreground)"},danger:{background:"var(--color-danger)",borderColor:"var(--color-danger)",color:"var(--color-primary-foreground)"},default:{background:"var(--color-primary)",borderColor:"var(--color-primary)",color:"var(--color-primary-foreground)"},outline:{background:"var(--color-surface)",borderColor:"var(--color-border)",color:"var(--color-foreground)"},destructive:{background:"var(--color-danger)",borderColor:"var(--color-danger)",color:"var(--color-primary-foreground)"},info:{background:"var(--color-info)",borderColor:"var(--color-info)",color:h("--color-info")},success:{background:"var(--color-success)",borderColor:"var(--color-success)",color:h("--color-success")},warning:{background:"var(--color-warning)",borderColor:"var(--color-warning)",color:h("--color-warning")},error:{background:"var(--color-danger)",borderColor:"var(--color-danger)",color:"var(--color-primary-foreground)"},pipeline:{background:"var(--color-primary)",borderColor:"var(--color-primary)",color:"var(--color-primary-foreground)"}},$={xs:{minBlockSize:"var(--control-size-xs)",paddingInline:"var(--space-2xs)",fontSize:"var(--text-label-size)",lineHeight:"var(--text-label-line)"},sm:{minBlockSize:"var(--control-size-sm)",paddingInline:"var(--space-xs)",fontSize:"var(--text-body-sm-size)",lineHeight:"var(--text-body-sm-line)"},md:{minBlockSize:"var(--control-size-md)",paddingInline:"var(--space-sm)",fontSize:"var(--text-body-size)",lineHeight:"var(--text-body-line)"},lg:{minBlockSize:"var(--control-size-lg)",paddingInline:"var(--space-md)",fontSize:"var(--text-body-size)",lineHeight:"var(--text-body-line)"},xl:{minBlockSize:"var(--control-size-xl)",paddingInline:"var(--space-lg)",fontSize:"var(--text-body-size)",lineHeight:"var(--text-body-line)"},icon:{minBlockSize:"var(--control-size-icon)",minInlineSize:"var(--control-size-icon)",paddingInline:"var(--space-2xs)",fontSize:"var(--text-body-size)"},default:{minBlockSize:"var(--control-size-md)",paddingInline:"var(--space-sm)",fontSize:"var(--text-body-size)",lineHeight:"var(--text-body-line)"}};function x(r,a){return Object.entries(a).map(([t,n])=>{const c=Object.entries(n).map(([l,e])=>`${l.replace(/[A-Z]/g,i=>`-${i.toLowerCase()}`)}: ${e};`).join(" ");return`[data-rcl-control]:where([${r}="${t}"]) { ${c} }`}).join(`
`)}const T=`
${x("data-control-variant",B)}
${x("data-control-size",$)}
[data-rcl-control]:where([data-control-density="comfortable"]) { gap: var(--space-2xs); }
[data-rcl-control]:where([data-control-density="compact"]) { gap: var(--space-3xs); }
[data-rcl-control]:where([data-control-shape="pill"]) { border-radius: var(--radius-pill); }
[data-rcl-control]:where([data-control-shape="square"]) { border-radius: var(--radius-control); }
[data-rcl-control] { font-weight: 650; letter-spacing: var(--text-label-tracking, 0.005em); cursor: pointer; user-select: none; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-inline-size: 0; max-inline-size: 100%; -webkit-tap-highlight-color: transparent; transition: ${I(["transform","filter","box-shadow","background-color","border-color","color"])}; }
[data-rcl-control]:hover:not(:disabled) { filter: brightness(1.06) saturate(1.04); transform: translateY(calc(var(--space-3xs) * -0.25)); box-shadow: var(--elev-raised); }
[data-rcl-control]:active:not(:disabled) { filter: brightness(0.98); transform: translateY(0) scale(0.985); transition-duration: var(--dur-instant); }
/* The tap target is the control's business, not each call site's. A pointer
   that cannot be precise raises every rung below the comfortable target to it;
   a mouse keeps the rung's own density. Only the real box grows, so the row
   reflows around it instead of neighbouring hit areas overlapping. Rungs at or
   above the target carry no marker and are left alone, so xl stays 48px. */
@media (pointer: coarse) {
  [data-rcl-control]:where([data-control-below-tap-target][data-rcl-tap-target="comfortable"]) {
    min-block-size: var(--tap-target-min);
    min-inline-size: var(--tap-target-min);
  }
}
[data-rcl-control][data-rcl-pending="true"] { cursor: progress; } [data-rcl-control]:disabled { cursor: not-allowed; opacity: max(var(--opacity-disabled), .68); }
`,O=44,N={xs:32,sm:36,md:40,lg:44,xl:48,icon:40,default:40},R=f.forwardRef(function({children:a,className:t,denseTapTarget:n=!1,density:c="comfortable",disabled:l,shape:e="square",size:i="md",style:s,type:u="button",variant:p="primary",...b},v){y("react-component-library:ControlBase","1.2.3",T);const g=b["data-testid"],m=N[i]<O;return o.jsx("button",{...b,ref:v,type:u,disabled:l,"data-testid":g??"react-component-library:ControlBase","data-rcl-control":"true","data-control-density":c,"data-control-shape":e,"data-control-size":i,"data-control-variant":p,"data-control-below-tap-target":m?"true":void 0,"data-rcl-tap-target":n?"dense":"comfortable",className:t,style:s,children:a})}),A=`
[data-rcl-control][data-rcl-pressable] { max-inline-size: 100%; }
[data-rcl-pressable-content] { position: relative; display: inline-flex; align-items: center; min-inline-size: 0; max-inline-size: 100%; }
[data-rcl-pressable-label] { display: block; min-inline-size: 0; max-inline-size: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-pressable-pending] { display: inline-flex; align-items: center; gap: var(--space-2xs); min-inline-size: 0; max-inline-size: 100%; overflow: hidden; white-space: nowrap; }
[data-rcl-pressable-pending] { position: absolute; inset: 0; justify-content: center; visibility: hidden; white-space: nowrap; }
[data-rcl-pressable][data-rcl-pending="true"] [data-rcl-pressable-label] { visibility: hidden; }
[data-rcl-pressable][data-rcl-pending="true"] [data-rcl-pressable-pending] { visibility: visible; }
[data-rcl-control][data-control-size="icon"] [data-rcl-pressable-pending] > span:not([data-rcl-pressable-spinner]) { position: absolute; }
[data-rcl-pressable-spinner] { inline-size: var(--space-sm); block-size: var(--space-sm); flex: 0 0 auto; border: var(--border-strong) solid color-mix(in srgb, currentColor 28%, transparent); border-block-start-color: currentColor; border-radius: var(--radius-pill); animation: rcl-pressable-spin var(--dur-moderate) linear infinite; }
@keyframes rcl-pressable-spin { to { transform: rotate(360deg); } }
`,E=f.forwardRef(function({pending:a=!1,pendingLabel:t="Working…",tone:n="primary",children:c,disabled:l,"aria-busy":e,"aria-disabled":i,size:s,density:u,shape:p,style:b,...v},g){const m=n;return y("react-component-library:Pressable","1.0.8",A),o.jsx(R,{"data-testid":"controls.pressable",...v,disabled:l||a,"aria-busy":e??(a||void 0),"aria-disabled":i??(l||a||void 0),variant:m,size:s,density:u,shape:p,"data-rcl-pressable":"true","data-rcl-pending":a?"true":"false",ref:g,style:b,children:o.jsxs("span",{"data-rcl-pressable-content":!0,children:[o.jsx("span",{"data-rcl-pressable-label":!0,"aria-hidden":a&&s!=="icon",children:c}),o.jsxs("span",{"data-rcl-pressable-pending":!0,"aria-hidden":!a||s==="icon","aria-live":"polite",children:[o.jsx("span",{"aria-hidden":"true","data-rcl-pressable-spinner":!0}),o.jsx("span",{className:"rcl-visually-hidden",children:t})]})]})})}),P=(r,a)=>{if(typeof document>"u"||!a.trim()||document.querySelector(`style[data-rcl-sheet="${r.replace(/[^a-zA-Z0-9_-]/g,"\\$&")}"]`))return;const t=document.createElement("style");t.dataset.rclSheet=r,t.setAttribute("data-rcl-sheet",r),t.textContent=a,document.head.insertBefore(t,document.head.firstChild)};P("primitives/Icon/versions/1.1.8/Icon.css",`[data-icon-size="sm"] { inline-size: var(--icon-size-sm); block-size: var(--icon-size-sm); }
[data-icon-size="md"] { inline-size: var(--icon-size-md); block-size: var(--icon-size-md); }
[data-icon-size="lg"] { inline-size: var(--icon-size-lg); block-size: var(--icon-size-lg); }
[data-icon-tone="default"] { color: var(--color-foreground); }
[data-icon-tone="muted"] { color: var(--color-muted-foreground); }
[data-icon-tone="accent"] { color: var(--color-primary); }
[data-icon-tone="danger"] { color: var(--color-danger); }
`);const _=z(function({name:a,label:t,size:n="md",tone:c="default",style:l,...e}){const i=w[a],s=k(n);return o.jsx("svg",{"data-testid":"primitives.icon",...e,"aria-hidden":!t,"aria-label":t,role:t?"img":void 0,viewBox:i.viewBox,fill:"none",stroke:"currentColor",strokeWidth:e.strokeWidth??2,strokeLinecap:"round",strokeLinejoin:"round","data-icon-size":n,"data-icon-tone":c,style:e.width||e.height?{inlineSize:e.width??s,blockSize:e.height??s,...l}:l,"data-icon":a,children:o.jsx("path",{d:i.path})})}),H=`
[data-rcl-button][data-rcl-button-layout] {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-width: var(--border-thin);
  border-style: solid;
  font-weight: 600;
}
[data-rcl-button][data-rcl-button-layout]:where(:is([data-control-size="md"], [data-control-size="default"])) {
  padding-inline: var(--space-xs);
}
[data-rcl-button][data-rcl-button-layout]:where([data-control-variant="secondary"]) {
  background: var(--color-surface-muted);
  border-color: var(--color-border);
}
[data-rcl-button][data-rcl-button-layout]:hover:not(:disabled):not(:active) {
  box-shadow: none;
  transform: none;
}
[data-rcl-button]:where([data-rcl-button-layout]):focus-visible {
  outline: var(--border-strong) solid var(--color-primary);
  outline-offset: var(--space-3xs);
  box-shadow: none;
}
[data-rcl-button]:where([data-rcl-button-layout][data-rcl-button-pending-label]:not([data-control-size="icon"])) [data-rcl-pressable-content] {
  display: inline-grid;
  align-items: center;
}
[data-rcl-button]:where([data-rcl-button-layout][data-rcl-button-pending-label]:not([data-control-size="icon"])) :is([data-rcl-pressable-label], [data-rcl-pressable-pending]) {
  grid-area: 1 / 1;
}
[data-rcl-button]:where([data-rcl-button-layout][data-rcl-button-pending-label]:not([data-control-size="icon"])) [data-rcl-pressable-pending] {
  position: static;
  gap: var(--space-2xs);
}
[data-rcl-button]:where([data-rcl-button-layout][data-rcl-button-pending-label]:not([data-control-size="icon"])) [data-rcl-pressable-pending] > .rcl-visually-hidden {
  position: static !important;
  inline-size: auto !important;
  block-size: auto !important;
  margin: 0 !important;
  clip-path: none !important;
  text-overflow: ellipsis;
}
[data-rcl-button]:where([data-rcl-button-layout]:not([data-rcl-button-pending-label])) [data-rcl-pressable-pending] > .rcl-visually-hidden,
[data-rcl-button]:where([data-rcl-button-layout][data-control-size="icon"]) [data-rcl-pressable-pending] > .rcl-visually-hidden {
  position: absolute;
  inline-size: 1px;
  block-size: 1px;
  overflow: hidden;
  clip-path: inset(50%);
}
[data-rcl-button][data-rcl-button-layout][data-rcl-pending="true"]:disabled {
  cursor: progress;
  opacity: 1;
}
[data-rcl-button]:where([data-rcl-button-layout])[data-rcl-pending="true"] [data-rcl-pressable-content] {
  min-block-size: var(--space-sm);
}
@media (prefers-reduced-motion: reduce) {
  [data-rcl-button]:where([data-rcl-button-layout]) [data-rcl-pressable-spinner] { animation: none; }
}
[data-rcl-button]:where([data-rcl-button-layout]) [data-rcl-button-content] { display: flex; align-items: center; justify-content: center; gap: var(--space-xs); min-inline-size: 0; max-inline-size: 100%; }
[data-rcl-button]:where([data-rcl-button-layout])[data-control-density="compact"] [data-rcl-button-content] { gap: var(--space-2xs); }
[data-rcl-button]:where([data-rcl-button-layout]) [data-rcl-button-content] > [data-control-slot="label"]:empty { display: none; }
[data-rcl-button-content] > [data-control-slot="icon"] { display: inline-flex; flex: 0 0 auto; color: currentColor; }
[data-rcl-button-content] > [data-control-slot="label"] { display: block; min-inline-size: 0; max-inline-size: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-button-content] > [data-control-slot="label"] > svg { vertical-align: middle; }
`,W=f.forwardRef(function({children:a,icon:t,iconName:n,pending:c,pendingLabel:l,shape:e="pill",size:i="md",variant:s="primary",...u},p){y("react-component-library:Button","2.2.17",H);const b=u["data-testid"];return o.jsx(E,{...u,ref:p,"data-rcl-button":"true","data-rcl-button-layout":"","data-rcl-button-pending-label":l!=null?"":void 0,"data-testid":b??"controls.button",tone:s,size:i,shape:e,pending:c,pendingLabel:l,children:o.jsxs("span",{"data-rcl-button-content":!0,children:[n?o.jsx(_,{name:n,size:q(i),"data-testid":"button-icon","data-control-slot":"icon"}):t?o.jsx("span",{"data-testid":"button-icon","data-control-slot":"icon","aria-hidden":"true",children:t}):null,o.jsx("span",{"data-testid":"button-label","data-control-slot":"label",children:a})]})})});function q(r){return r==="xs"||r==="sm"?"sm":r==="lg"||r==="xl"?"lg":"md"}export{W as B};
