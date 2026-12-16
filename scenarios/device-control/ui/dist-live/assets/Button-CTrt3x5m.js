import{r as y,u as x,j as n}from"./index-XsTu406m.js";import{w as I,I as B,i as $}from"./strings.generated-CTj8h55G.js";const T={foreground:"var(--color-foreground)"},O={controlPadding:"var(--control-padding)"},u=(...r)=>r.filter(Boolean).join(" "),E={interaction:"var(--dur-quick) var(--ease-standard)",enter:"var(--dur-moderate) var(--ease-enter)",exit:"var(--dur-quick) var(--ease-exit)",spring:"var(--dur-moderate) var(--spring-subtle)"},N=(r,a="interaction")=>(Array.isArray(r)?r:[r]).map(l=>`${l} ${E[a]}`).join(", ");u("bg-[var(--color-primary)]","text-[var(--color-primary-foreground)]","border-transparent"),u("bg-[var(--color-surface)]","text-[var(--color-foreground)]","border-[var(--color-border)]"),u("bg-transparent","text-[var(--color-foreground)]","border-transparent"),u("bg-[var(--color-danger)]","text-[var(--color-primary-foreground)]","border-transparent");u("min-h-[var(--control-size-sm)]","px-[var(--space-sm)]","text-[var(--text-label)]"),u("min-h-[var(--control-size-md)]",`px-[${O.controlPadding}]`,`text-[${T.foreground}]`),u("min-h-[var(--control-size-lg)]","px-[var(--space-md)]","text-[var(--text-label)]");const G={raised:"shadow-[var(--elev-raised)]"},h=r=>`color-mix(in srgb, var(${r}) 8%, black)`,R={primary:{background:"var(--color-primary)",borderColor:"var(--color-primary)",color:"var(--color-primary-foreground)"},secondary:{background:"var(--color-surface)",borderColor:"var(--color-border)",color:"var(--color-foreground)"},ghost:{background:"transparent",borderColor:"transparent",color:"var(--color-foreground)"},danger:{background:"var(--color-danger)",borderColor:"var(--color-danger)",color:"var(--color-primary-foreground)"},default:{background:"var(--color-primary)",borderColor:"var(--color-primary)",color:"var(--color-primary-foreground)"},outline:{background:"var(--color-surface)",borderColor:"var(--color-border)",color:"var(--color-foreground)"},destructive:{background:"var(--color-danger)",borderColor:"var(--color-danger)",color:"var(--color-primary-foreground)"},info:{background:"var(--color-info)",borderColor:"var(--color-info)",color:h("--color-info")},success:{background:"var(--color-success)",borderColor:"var(--color-success)",color:h("--color-success")},warning:{background:"var(--color-warning)",borderColor:"var(--color-warning)",color:h("--color-warning")},error:{background:"var(--color-danger)",borderColor:"var(--color-danger)",color:"var(--color-primary-foreground)"},pipeline:{background:"var(--color-primary)",borderColor:"var(--color-primary)",color:"var(--color-primary-foreground)"}},A={xs:{minBlockSize:"var(--control-size-xs)",paddingInline:"var(--space-2xs)",fontSize:"var(--text-label-size)",lineHeight:"var(--text-label-line)"},sm:{minBlockSize:"var(--control-size-sm)",paddingInline:"var(--space-xs)",fontSize:"var(--text-body-sm-size)",lineHeight:"var(--text-body-sm-line)"},md:{minBlockSize:"var(--control-size-md)",paddingInline:"var(--space-sm)",fontSize:"var(--text-body-size)",lineHeight:"var(--text-body-line)"},lg:{minBlockSize:"var(--control-size-lg)",paddingInline:"var(--space-md)",fontSize:"var(--text-body-size)",lineHeight:"var(--text-body-line)"},xl:{minBlockSize:"var(--control-size-xl)",paddingInline:"var(--space-lg)",fontSize:"var(--text-body-size)",lineHeight:"var(--text-body-line)"},icon:{minBlockSize:"var(--control-size-icon)",minInlineSize:"var(--control-size-icon)",paddingInline:"var(--space-2xs)",fontSize:"var(--text-body-size)"},default:{minBlockSize:"var(--control-size-md)",paddingInline:"var(--space-sm)",fontSize:"var(--text-body-size)",lineHeight:"var(--text-body-line)"}};function w(r,a){return Object.entries(a).map(([e,l])=>{const s=Object.entries(l).map(([i,t])=>`${i.replace(/[A-Z]/g,o=>`-${o.toLowerCase()}`)}: ${t};`).join(" ");return`[data-rcl-control]:where([${r}="${e}"]) { ${s} }`}).join(`
`)}const P=`
${w("data-control-variant",R)}
${w("data-control-size",A)}
[data-rcl-control]:where([data-control-density="comfortable"]) { gap: var(--space-2xs); }
[data-rcl-control]:where([data-control-density="compact"]) { gap: var(--space-3xs); }
[data-rcl-control]:where([data-control-shape="pill"]) { border-radius: var(--radius-pill); }
[data-rcl-control]:where([data-control-shape="square"]) { border-radius: var(--radius-control); }
[data-rcl-control] { font-weight: 650; letter-spacing: var(--text-label-tracking, 0.005em); cursor: pointer; user-select: none; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-inline-size: 0; max-inline-size: 100%; -webkit-tap-highlight-color: transparent; transition: ${N(["transform","filter","box-shadow","background-color","border-color","color"])}; }
@media (hover: hover) and (pointer: fine) { [data-rcl-control]:hover:not(:disabled) { filter: brightness(1.06) saturate(1.04); transform: translateY(calc(var(--space-3xs) * -0.25)); box-shadow: var(--elev-raised); } }
[data-rcl-control]:active:not(:disabled) { filter: brightness(0.98); transform: scale(0.97); transition-duration: var(--dur-instant); }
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
`,_=44,H={xs:32,sm:36,md:40,lg:44,xl:48,icon:40,default:40},q=y.forwardRef(function({children:a,className:e,denseTapTarget:l=!1,density:s="comfortable",disabled:i,shape:t="square",size:o="md",style:d,type:p="button",variant:b="primary",...c},g){x("react-component-library:ControlBase","1.2.4",P);const m=c["data-testid"],f=H[o]<_;return n.jsx("button",{...c,ref:g,type:p,disabled:i,"data-testid":m??"react-component-library:ControlBase","data-rcl-control":"true","data-control-density":s,"data-control-shape":t,"data-control-size":o,"data-control-variant":b,"data-control-below-tap-target":f?"true":void 0,"data-rcl-tap-target":l?"dense":"comfortable",className:e,style:d,children:a})}),L=`
[data-rcl-control][data-rcl-pressable] { max-inline-size: 100%; }
[data-rcl-pressable-content] { position: relative; display: inline-flex; align-items: center; min-inline-size: 0; max-inline-size: 100%; }
[data-rcl-pressable-label] { display: block; min-inline-size: 0; max-inline-size: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-pressable-pending] { display: inline-flex; align-items: center; gap: var(--space-2xs); min-inline-size: 0; max-inline-size: 100%; overflow: hidden; white-space: nowrap; }
[data-rcl-pressable-pending] { position: absolute; inset: 0; justify-content: center; visibility: hidden; white-space: nowrap; }
[data-rcl-pressable][data-rcl-pending="true"] [data-rcl-pressable-label] { visibility: hidden; }
[data-rcl-pressable][data-rcl-pending="true"] [data-rcl-pressable-pending] { visibility: visible; }
[data-rcl-pressable][data-rcl-pending-presentation="visual"]:not([data-control-size="icon"]) [data-rcl-pressable-content] { display: inline-grid; align-items: center; justify-items: center; }
[data-rcl-pressable][data-rcl-pending-presentation="visual"]:not([data-control-size="icon"]) :is([data-rcl-pressable-label], [data-rcl-pressable-pending]) { grid-area: 1 / 1; }
[data-rcl-pressable][data-rcl-pending-presentation="visual"]:not([data-control-size="icon"]) [data-rcl-pressable-pending] { position: static; }
[data-rcl-control][data-control-size="icon"] [data-rcl-pressable-pending] > span:not([data-rcl-pressable-spinner]) { position: absolute; }
[data-rcl-pressable-spinner] { inline-size: var(--space-sm); block-size: var(--space-sm); flex: 0 0 auto; border: var(--border-strong) solid color-mix(in srgb, currentColor 28%, transparent); border-block-start-color: currentColor; border-radius: var(--radius-pill); animation: rcl-pressable-spin var(--dur-moderate) linear infinite; }
[data-rcl-control][data-rcl-pressable][data-rcl-pending="true"][aria-disabled="true"]:not(:disabled):active {
  filter: none;
  transform: none;
}
@media (hover: hover) and (pointer: fine) { [data-rcl-control][data-rcl-pressable][data-rcl-pending="true"][aria-disabled="true"]:not(:disabled):hover { filter: none; transform: none; } }
@keyframes rcl-pressable-spin { to { transform: rotate(360deg); } }
@media (prefers-reduced-motion: reduce) { [data-rcl-pressable-spinner] { animation: none; } }
`,M=y.forwardRef(function({pending:a=!1,retainFocusWhilePending:e=!1,pendingLabel:l="Working…",pendingLabelPresentation:s="announced",tone:i="primary",children:t,disabled:o,onClickCapture:d,"aria-busy":p,"aria-disabled":b,size:c,density:g,shape:m,style:f,...k},S){const C=i,v=a&&e&&!o,j=s==="visual"&&c!=="icon";return x("react-component-library:Pressable","1.0.9",L),n.jsx(q,{"data-testid":"controls.pressable",...k,disabled:o||a&&!v,"aria-busy":v||(p??(a||void 0)),"aria-disabled":v||(b??(o||a||void 0)),onClickCapture:v?z=>{z.preventDefault(),z.stopPropagation()}:d,variant:C,size:c,density:g,shape:m,"data-rcl-pressable":"true","data-rcl-pending":a?"true":"false","data-rcl-pending-presentation":s,ref:S,style:f,children:n.jsxs("span",{"data-rcl-pressable-content":!0,children:[n.jsx("span",{"data-rcl-pressable-label":!0,"aria-hidden":a&&c!=="icon",children:t}),n.jsxs("span",{"data-rcl-pressable-pending":!0,"aria-hidden":!a||c==="icon","aria-live":"polite",children:[n.jsx("span",{"aria-hidden":"true","data-rcl-pressable-spinner":!0}),n.jsx("span",{className:j?void 0:"rcl-visually-hidden",children:l})]})]})})}),W=(r,a)=>{if(typeof document>"u"||!a.trim()||document.querySelector(`style[data-rcl-sheet="${r.replace(/[^a-zA-Z0-9_-]/g,"\\$&")}"]`))return;const e=document.createElement("style");e.dataset.rclSheet=r,e.setAttribute("data-rcl-sheet",r),e.textContent=a,document.head.insertBefore(e,document.head.firstChild)};W("primitives/Icon/versions/1.1.8/Icon.css",`[data-icon-size="sm"] { inline-size: var(--icon-size-sm); block-size: var(--icon-size-sm); }
[data-icon-size="md"] { inline-size: var(--icon-size-md); block-size: var(--icon-size-md); }
[data-icon-size="lg"] { inline-size: var(--icon-size-lg); block-size: var(--icon-size-lg); }
[data-icon-tone="default"] { color: var(--color-foreground); }
[data-icon-tone="muted"] { color: var(--color-muted-foreground); }
[data-icon-tone="accent"] { color: var(--color-primary); }
[data-icon-tone="danger"] { color: var(--color-danger); }
`);const K=I(function({name:a,label:e,size:l="md",tone:s="default",style:i,...t}){const o=B[a],d=$(l);return n.jsx("svg",{"data-testid":"primitives.icon",...t,"aria-hidden":!e,"aria-label":e,role:e?"img":void 0,viewBox:o.viewBox,fill:"none",stroke:"currentColor",strokeWidth:t.strokeWidth??2,strokeLinecap:"round",strokeLinejoin:"round","data-icon-size":l,"data-icon-tone":s,style:t.width||t.height?{inlineSize:t.width??d,blockSize:t.height??d,...i}:i,"data-icon":a,children:n.jsx("path",{d:o.path})})}),Y=`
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
`,U=y.forwardRef(function({children:a,icon:e,iconName:l,pending:s,pendingLabel:i,shape:t="pill",size:o="md",variant:d="primary",...p},b){x("react-component-library:Button","2.2.17",Y);const c=p["data-testid"];return n.jsx(M,{...p,ref:b,"data-rcl-button":"true","data-rcl-button-layout":"","data-rcl-button-pending-label":i!=null?"":void 0,"data-testid":c??"controls.button",tone:d,size:o,shape:t,pending:s,pendingLabel:i,children:n.jsxs("span",{"data-rcl-button-content":!0,children:[l?n.jsx(K,{name:l,size:Z(o),"data-testid":"button-icon","data-control-slot":"icon"}):e?n.jsx("span",{"data-testid":"button-icon","data-control-slot":"icon","aria-hidden":"true",children:e}):null,n.jsx("span",{"data-testid":"button-label","data-control-slot":"label",children:a})]})})});function Z(r){return r==="xs"||r==="sm"?"sm":r==="lg"||r==="xl"?"lg":"md"}export{U as B,T as S,G as a,N as m,u as r};
