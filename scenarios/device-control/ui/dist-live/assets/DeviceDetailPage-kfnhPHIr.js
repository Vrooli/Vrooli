import{r as i,j as e,S as ye}from"./index-XsTu406m.js";import{a as ze,b as Ne,c as Ce,S as Ee}from"./App-DQC0W6dY.js";import{w as Te,x as pe,n as Pe,y as Ae,C as F,a as q,b as O,d as U,z as Le,t as ke,r as Me,B as Ie,D as $e,p as Fe}from"./Card-0W_HAqRa.js";import{w as ve,a as g}from"./strings.generated-CTj8h55G.js";import{B as oe}from"./Button-CTrt3x5m.js";import{T as qe}from"./Table-BnrsAUpG.js";import{I as je}from"./Input-BfIlvvaj.js";const Oe=0,Ue=100,Xe=1,Be=10,Ve=`
[data-rcl-slider] {
  --rcl-slider-thumb: 1.25rem;
  --rcl-slider-track: .3125rem;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--space-3xs);
  inline-size: 100%;
  min-inline-size: 0;
  color: var(--color-foreground);
}
[data-rcl-slider][data-disabled="true"] { opacity: max(var(--opacity-disabled), .72); }

[data-rcl-slider-label] { font: var(--text-body); font-weight: 650; overflow-wrap: break-word; }
[data-rcl-slider-description] { font: var(--text-caption); color: var(--color-muted-foreground); overflow-wrap: break-word; }

/* The control row: the track claims the free space, the readout keeps its own. */
[data-rcl-slider-row] {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  align-items: center;
  gap: var(--space-sm);
}
[data-rcl-slider][data-show-value="inline"] [data-rcl-slider-row] { grid-template-columns: minmax(0, 1fr) minmax(0, auto); }

[data-rcl-slider-area] {
  position: relative;
  display: grid;
  align-items: center;
  min-block-size: var(--tap-target-min);
  min-inline-size: 0;
  cursor: pointer;
  /* The area owns every horizontal gesture that starts on it. See the note on
     the input below for why the native control no longer handles pointers. */
  touch-action: none;
  -webkit-tap-highlight-color: transparent;
}
[data-rcl-slider][data-disabled="true"] [data-rcl-slider-area] { cursor: not-allowed; touch-action: auto; }

[data-rcl-slider-track] {
  position: relative;
  block-size: var(--rcl-slider-track);
  border-radius: var(--radius-pill);
  background: var(--color-surface-muted);
  border: var(--border-hairline) solid var(--color-border);
}
[data-rcl-slider-fill] {
  position: absolute;
  inset-block: 0;
  inset-inline-start: 0;
  /* The thumb's centre travels between half a thumb from each end, so the fill
     tracks that centre rather than a naive percentage of the full width. */
  inline-size: calc(var(--rcl-slider-thumb) / 2 + var(--rcl-slider-pct, 0) * (100% - var(--rcl-slider-thumb)));
  border-radius: var(--radius-pill);
  background: var(--color-primary);
}
[data-rcl-slider][data-invalid="true"] [data-rcl-slider-fill] { background: var(--color-danger); }

[data-rcl-slider-thumb] {
  position: absolute;
  inset-block-start: 50%;
  inset-inline-start: calc(var(--rcl-slider-thumb) / 2 + var(--rcl-slider-pct, 0) * (100% - var(--rcl-slider-thumb)));
  inline-size: var(--rcl-slider-thumb);
  block-size: var(--rcl-slider-thumb);
  box-sizing: border-box;
  border-radius: var(--radius-pill);
  background: var(--color-surface);
  border: var(--border-strong) solid var(--color-primary);
  box-shadow: var(--elev-raised);
  transform: translate(-50%, -50%);
  transition: box-shadow var(--dur-quick) var(--ease-standard);
}
[data-rcl-slider][data-invalid="true"] [data-rcl-slider-thumb] { border-color: var(--color-danger); }
[data-rcl-slider][data-active="true"] [data-rcl-slider-thumb] {
  box-shadow: 0 0 0 var(--space-2xs) color-mix(in srgb, var(--color-primary) 18%, transparent), var(--elev-raised);
}

[data-rcl-slider-tick] {
  position: absolute;
  inset-block-start: 50%;
  inline-size: var(--border-strong);
  block-size: var(--border-strong);
  border-radius: var(--radius-pill);
  background: var(--color-muted-foreground);
  opacity: .55;
  transform: translate(-50%, -50%);
}
/* Taller and opaque: the origin is a reference point, not a step. */
[data-rcl-slider-origin] {
  position: absolute;
  inset-block-start: 50%;
  inline-size: var(--border-strong);
  block-size: .7rem;
  border-radius: var(--radius-pill);
  background: var(--color-muted-foreground);
  transform: translate(-50%, -50%);
}

[data-rcl-slider-marks] {
  position: relative;
  block-size: 1rem;
  font: var(--text-caption);
  color: var(--color-muted-foreground);
}
/* A mark is aligned in proportion to its position: centred mid-track, flush with the
   track at either end, so a wide label never spills past the control. */
[data-rcl-slider-mark] { position: absolute; transform: translateX(calc(var(--rcl-mark-p, .5) * -100%)); max-inline-size: 45%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

[data-rcl-slider-readout] {
  max-inline-size: 12rem;
  overflow-wrap: break-word;
  font: var(--text-caption);
  font-variant-numeric: tabular-nums;
  color: var(--color-foreground);
  text-align: end;
}

[data-rcl-slider-tooltip] {
  position: absolute;
  inset-block-end: calc(50% + var(--rcl-slider-thumb));
  inset-inline-start: calc(var(--rcl-slider-thumb) / 2 + var(--rcl-slider-pct, 0) * (100% - var(--rcl-slider-thumb)));
  transform: translateX(calc(var(--rcl-slider-pct, 0) * -100%));
  max-inline-size: 12rem;
  overflow: hidden;
  text-overflow: ellipsis;
  padding: var(--space-3xs) var(--space-2xs);
  border-radius: var(--radius-control);
  background: var(--color-shell);
  color: var(--color-surface);
  font: var(--text-caption);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  pointer-events: none;
  opacity: 0;
  transition: opacity var(--dur-quick) var(--ease-standard);
}
[data-rcl-slider][data-active="true"] [data-rcl-slider-tooltip] { opacity: 1; }

/* The native control keeps what is expensive and risky to re-implement —
   keyboard stepping, form participation, and assistive-technology semantics —
   but no longer handles pointers. Its own drag only engages when the press
   lands on the native thumb, a moving ~20px target, so grabbing the thumb
   worked only some of the time. The area above handles the gesture instead:
   a press anywhere moves the thumb to the pointer and it tracks from there. */
[data-rcl-slider-input] {
  pointer-events: none;
  position: absolute;
  inset-block: 0;
  inset-inline: 0;
  inline-size: 100%;
  block-size: 100%;
  margin: 0;
  padding: 0;
  opacity: 0;
  background: transparent;
  -webkit-appearance: none;
  appearance: none;
}
[data-rcl-slider-input]::-webkit-slider-runnable-track { block-size: 100%; background: transparent; }
[data-rcl-slider-input]::-webkit-slider-thumb {
  -webkit-appearance: none;
  inline-size: var(--rcl-slider-thumb);
  block-size: var(--rcl-slider-thumb);
  border-radius: var(--radius-pill);
  background: transparent;
}
[data-rcl-slider-input]::-moz-range-track { block-size: 100%; background: transparent; }
[data-rcl-slider-input]::-moz-range-thumb {
  inline-size: var(--rcl-slider-thumb);
  block-size: var(--rcl-slider-thumb);
  border: 0;
  border-radius: var(--radius-pill);
  background: transparent;
}

@media (prefers-reduced-motion: reduce) {
  [data-rcl-slider-thumb], [data-rcl-slider-tooltip] { transition: none; }
}
`;function He(){return e.jsx(ye,{libraryId:"react-component-library:Slider",version:"1.2.9",css:Ve})}function Ye(t){const a=String(t),r=a.indexOf(".");return r<0?0:a.length-r-1}function We(t,a,r){if(!Number.isFinite(r)||r<=0)return[];const d=[],u=Math.floor((a-t)/r);if(u>200)return[];for(let n=0;n<=u;n+=1)d.push(t+n*r);return d}const Se=ve(function({value:a,defaultValue:r,onChange:d,onChangeCommit:u,min:n=Oe,max:l=Ue,step:m=Xe,formatValue:x,showValue:S="inline",ticks:v,marks:f,defaultMarker:k,label:E,description:z,disabled:b,invalid:X,id:P,testId:A,onKeyDown:J,onBlur:R,"aria-labelledby":Q,...B}){const Y=i.useId(),N=P??`rcl-slider-${Y.replace(/:/g,"")}`,L=a!==void 0,[C,_]=i.useState(r??n),M=L?a:C,[ne,V]=i.useState(!1),Z=i.useRef(null),I=i.useRef(null),ee=i.useRef(null),W=i.useRef(!1),T=i.useRef(M);T.current=M;const s=E!=null?`${N}-label`:void 0,h=z!=null?`${N}-description`:void 0,y=l-n,p=y>0?Math.min(1,Math.max(0,(M-n)/y)):0,$=x?x(M):String(M),re=m==="any"?void 0:m,ae=Array.isArray(v)?v:typeof v=="number"?We(n,l,v):[],te=o=>y>0?Math.min(1,Math.max(0,(o-n)/y)):0,le=o=>({"--rcl-mark-p":String(te(o)),insetInlineStart:`calc(var(--rcl-slider-thumb) / 2 + ${te(o)} * (100% - var(--rcl-slider-thumb)))`}),se=o=>{W.current=!0,T.current=o,L||_(o),d==null||d(o)},ce=()=>{W.current&&(W.current=!1,u==null||u(T.current))},me=o=>{se(o.target.valueAsNumber)},ue=o=>{const G=I.current,he=ee.current;if(!G)return T.current;const be=G.getBoundingClientRect(),ge=he?he.getBoundingClientRect().width:0,we=be.width-ge;if(we<=0)return T.current;let de=(o-be.left-ge/2)/we;getComputedStyle(G).direction==="rtl"&&(de=1-de),de=Math.min(1,Math.max(0,de));const xe=n+de*y;if(m==="any")return xe;const De=Ye(m),Re=Math.round((xe-n)/m)*m+n;return Math.min(l,Math.max(n,Number.parseFloat(Re.toFixed(De))))},c=ze({disabled:b,onStart:()=>V(!0),onMove:o=>se(ue(o.clientX)),onEnd:()=>{V(!1),ce()},onCancel:()=>V(!1)}),{isDragging:j,...w}=c,H=o=>{var G;b||o.button!==0||(o.preventDefault(),(G=Z.current)==null||G.focus(),se(ue(o.clientX)),c.onPointerDown(o))},K=o=>{if(J==null||J(o),o.defaultPrevented||b||!o.shiftKey||re===void 0)return;const G=o.key==="ArrowRight"||o.key==="ArrowUp"?1:o.key==="ArrowLeft"||o.key==="ArrowDown"?-1:0;if(G===0)return;o.preventDefault();const he=T.current+G*re*Be;se(Math.min(l,Math.max(n,he)))},D=o=>{R==null||R(o),V(!1),ce()};return e.jsxs(e.Fragment,{children:[e.jsx(He,{"data-testid":"controls.slider"}),e.jsxs("div",{"data-rcl-slider":!0,"data-testid":A,"data-disabled":b?"true":"false","data-invalid":X?"true":"false","data-active":ne?"true":"false","data-show-value":S,style:{"--rcl-slider-pct":String(p)},children:[E!=null&&e.jsx("label",{id:s,"data-rcl-slider-label":!0,htmlFor:N,children:E}),z!=null&&e.jsx("span",{id:h,"data-rcl-slider-description":!0,children:z}),e.jsxs("div",{"data-rcl-slider-row":!0,children:[e.jsxs("div",{"data-rcl-slider-area":!0,...w,"data-dragging":j||void 0,onPointerDown:H,children:[e.jsxs("div",{"data-rcl-slider-track":!0,ref:I,children:[e.jsx("div",{"data-rcl-slider-fill":!0}),k!==void 0&&e.jsx("span",{"data-rcl-slider-origin":!0,"aria-hidden":"true",style:le(k)}),ae.map(o=>e.jsx("span",{"data-rcl-slider-tick":!0,"aria-hidden":"true",style:le(o)},o)),e.jsx("span",{"data-rcl-slider-thumb":!0,"aria-hidden":"true",ref:ee})]}),S==="tooltip"&&e.jsx("span",{"data-rcl-slider-tooltip":!0,"aria-hidden":"true",children:$}),e.jsx("input",{"data-testid":"controls.slider-input",...B,ref:Z,id:N,type:"range","data-rcl-slider-input":!0,min:n,max:l,step:m,value:M,disabled:b,"aria-labelledby":s??Q,"aria-describedby":h,"aria-valuetext":$,"aria-invalid":X?!0:void 0,onChange:me,onKeyDown:K,onKeyUp:ce,onFocus:()=>V(!0),onBlur:D})]}),S==="inline"&&e.jsx("span",{"data-rcl-slider-readout":!0,children:$})]}),f&&f.length>0&&e.jsx("div",{"data-rcl-slider-marks":!0,"aria-hidden":"true",children:f.map(o=>e.jsx("span",{"data-rcl-slider-mark":!0,style:le(o.value),children:o.label},o.value))})]})]})}),Ke=4;function Ge(t){const a=getComputedStyle(t,"::before"),r=Number.parseFloat(a.width),d=Number.parseFloat(a.insetInlineStart);return!Number.isFinite(r)||!Number.isFinite(d)?0:Math.max(0,t.clientWidth-r-d*2)}const Je=350,Qe=`
[data-rcl-selection-row] {
  position: relative;
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  align-items: start;
  gap: var(--space-sm);
  min-block-size: var(--tap-target-min);
  padding: var(--space-xs) var(--space-sm);
  border: var(--border-hairline) solid transparent;
  border-radius: var(--radius-control);
  color: var(--color-foreground);
  cursor: pointer;
  transition: background-color var(--dur-quick) var(--ease-standard), border-color var(--dur-quick) var(--ease-standard), box-shadow var(--dur-quick) var(--ease-standard);
}
[data-rcl-selection-row]:hover:not([data-disabled="true"]) {
  border-color: var(--color-border);
  background: color-mix(in srgb, var(--color-primary) 5%, transparent);
}
[data-rcl-selection-row]:focus-within {
  border-color: var(--color-focus);
  box-shadow: 0 0 0 var(--space-3xs) color-mix(in srgb, var(--color-focus) 18%, transparent);
}
[data-rcl-selection-row][data-disabled="true"] { cursor: not-allowed; opacity: max(var(--opacity-disabled), .72); }

/* The native control carries every semantic; the indicator is its paint. */
[data-rcl-selection-input] {
  position: absolute;
  inline-size: 1px;
  block-size: 1px;
  margin: -1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
  clip-path: inset(50%);
  white-space: nowrap;
}

/* Trailing indicator: the copy claims the free column and the indicator moves
   after it in the grid without changing DOM order. */
[data-rcl-selection-row][data-label-placement="end"] { grid-template-columns: minmax(0, 1fr) auto; }
[data-rcl-selection-row][data-label-placement="end"] [data-rcl-selection-indicator] { order: 2; }
[data-rcl-selection-row][data-kind="switch"][data-label-placement="end"] { grid-template-columns: minmax(0, 1fr) var(--rcl-switch-w); }

/* Bare: no copy to align against, so the row is only a tap target. */
[data-rcl-selection-row][data-bare="true"] {
  display: inline-grid;
  grid-template-columns: auto;
  place-items: center;
  min-inline-size: var(--tap-target-min);
  padding: 0;
}
[data-rcl-selection-row][data-bare="true"] [data-rcl-selection-indicator] { margin-block-start: 0; }
[data-rcl-selection-row][data-bare="true"]:hover:not([data-disabled="true"]) { border-color: transparent; background: transparent; }

[data-rcl-selection-indicator] {
  position: relative;
  display: grid;
  flex: none;
  place-items: center;
  inline-size: 1.25rem;
  block-size: 1.25rem;
  margin-block-start: calc((var(--tap-target-min) - 1.25rem) / 2);
  border: var(--border-strong) solid var(--color-border);
  border-radius: var(--radius-control);
  background: var(--color-surface);
  color: var(--color-primary-foreground);
  transition: background-color var(--dur-quick) var(--ease-standard), border-color var(--dur-quick) var(--ease-standard), transform var(--dur-quick) var(--ease-standard), box-shadow var(--dur-quick) var(--ease-standard);
}
[data-rcl-selection-indicator]::after {
  content: "";
  display: block;
  inline-size: .32rem;
  block-size: .62rem;
  border: solid currentColor;
  border-width: 0 var(--border-strong) var(--border-strong) 0;
  opacity: 0;
  transform: translateY(-.06rem) rotate(45deg) scale(.7);
  transition: opacity var(--dur-quick) var(--ease-standard), transform var(--dur-quick) var(--ease-standard);
}
[data-rcl-selection-row][data-kind="radio"] [data-rcl-selection-indicator] { border-radius: var(--radius-pill); }
[data-rcl-selection-row][data-kind="radio"] [data-rcl-selection-indicator]::after {
  inline-size: .42rem;
  block-size: .42rem;
  border: 0;
  border-radius: var(--radius-pill);
  background: currentColor;
  transform: scale(.4);
}

/* ---- switch geometry -------------------------------------------------------
   One declaration of the track, thumb, and inset; travel is derived from them
   so the thumb always lands flush against either end. SWITCH_TRAVEL_RATIO in
   the module above mirrors this arithmetic for the drag gesture. */
/* The tick belongs to checkbox and radio. A switch says on or off by the
   position of its thumb, and a mark floating on the track reads as a defect. */
[data-rcl-selection-row][data-kind="switch"] [data-rcl-selection-indicator]::after { content: none; }

[data-rcl-selection-row][data-kind="switch"] {
  --rcl-switch-w: 2.5rem;
  --rcl-switch-h: 1.5rem;
  /* The thumb fills the track. A circle whose diameter equals the track height
     shares its radius with the track's end cap, so at either end the two curves
     coincide exactly rather than leaving a crescent of track showing. A border
     would reintroduce that gap on top of any inset, so the switch draws its
     unchecked edge with an inset shadow instead. */
  --rcl-switch-inset: .125rem;
  --rcl-switch-thumb: calc(var(--rcl-switch-h) - 2 * var(--rcl-switch-inset));
  --rcl-switch-travel: calc(
    var(--rcl-switch-w) - var(--rcl-switch-thumb) - 2 * var(--rcl-switch-inset)
  );
  --rcl-switch-stretch: calc(var(--rcl-switch-thumb) + .25rem);
  grid-template-columns: calc(var(--rcl-switch-w) + var(--space-3xs)) minmax(0, 1fr);
}
[data-rcl-selection-row][data-kind="switch"][data-bare="true"] { grid-template-columns: auto; }
[data-rcl-selection-row][data-kind="switch"] [data-rcl-selection-indicator] {
  /* Declared explicitly: a host's global reset would otherwise decide whether
     these are content or border dimensions, and the thumb's arithmetic depends
     on knowing which. */
  box-sizing: border-box;
  inline-size: var(--rcl-switch-w);
  block-size: var(--rcl-switch-h);
  margin-block-start: calc((var(--tap-target-min) - var(--rcl-switch-h)) / 2);
  /* No border: it would sit between the thumb and the track's edge, which is
     exactly the gap this geometry removes. The edge is drawn inside instead. */
  border: 0;
  border-radius: var(--radius-pill);
  background: color-mix(in srgb, var(--color-foreground) 22%, transparent);
  box-shadow: none;
  /* Deliberately "none" rather than "pan-y". "pan-y" only asks the browser to prefer vertical
     panning, and on a target this small it takes every drag that drifts even
     slightly off-axis — cancelling the gesture mid-flight. Owning the target
     outright costs the ability to scroll the page from the switch itself;
     the rest of the row still scrolls. */
  touch-action: none;
}
[data-rcl-selection-row][data-kind="switch"] [data-rcl-selection-indicator]::before {
  content: "";
  position: absolute;
  /* Centred on the axis, not positioned by a computed offset: the offset has
     to agree with the track's inner height, and it is the borders that make
     those two disagree. */
  inset-block-start: 50%;
  inset-inline-start: var(--rcl-switch-inset);
  box-sizing: border-box;
  inline-size: var(--rcl-switch-thumb);
  block-size: var(--rcl-switch-thumb);
  border-radius: var(--radius-pill);
  background: #fff;
  box-shadow: var(--elev-raised);
  transform: translateY(-50%) translateX(var(--rcl-switch-x, 0px));
  transition:
    background-color var(--dur-quick) var(--ease-standard),
    inline-size var(--dur-quick) var(--ease-standard),
    transform var(--dur-moderate) var(--ease-spring);
}
[data-rcl-selection-row][data-state="checked"] [data-rcl-selection-indicator],
[data-rcl-selection-row][data-state="mixed"] [data-rcl-selection-indicator] {
  border-color: var(--color-primary);
  background: var(--color-primary);
  box-shadow: 0 0 0 var(--space-3xs) color-mix(in srgb, var(--color-primary) 14%, transparent);
}
[data-rcl-selection-row][data-state="checked"] [data-rcl-selection-indicator]::after,
[data-rcl-selection-row][data-state="mixed"] [data-rcl-selection-indicator]::after { opacity: 1; transform: translateY(-.06rem) rotate(45deg) scale(1); }
[data-rcl-selection-row][data-state="mixed"] [data-rcl-selection-indicator]::after {
  inline-size: .62rem;
  block-size: var(--border-strong);
  border: 0;
  border-radius: var(--radius-pill);
  background: currentColor;
  transform: scale(1);
}
[data-rcl-selection-row][data-kind="radio"][data-state="checked"] [data-rcl-selection-indicator]::after { transform: scale(1); }
/* One switch: the same white thumb on and off, in any palette, and the track alone says which. The
   ring the other kinds wear would read as a second control around a small one. */
[data-rcl-selection-row][data-kind="switch"][data-state="checked"] [data-rcl-selection-indicator] { box-shadow: none; }
[data-rcl-selection-row][data-kind="switch"][data-state="checked"] [data-rcl-selection-indicator]::before {
  background: #fff;
  transform: translateY(-50%) translateX(var(--rcl-switch-x, var(--rcl-switch-travel)));
}

/* Press: the thumb stretches toward its travel, the way a physical control
   gives before it moves. It grows from its fixed leading edge, so the checked
   thumb pulls back by the growth to stay inside the track. */
[data-rcl-selection-row][data-kind="switch"][data-pressed="true"]:not([data-dragging="true"]) [data-rcl-selection-indicator]::before {
  inline-size: var(--rcl-switch-stretch);
}
[data-rcl-selection-row][data-kind="switch"][data-pressed="true"][data-state="checked"]:not([data-dragging="true"]) [data-rcl-selection-indicator]::before {
  transform: translateY(-50%)
    translateX(calc(var(--rcl-switch-travel) - (var(--rcl-switch-stretch) - var(--rcl-switch-thumb))));
}
/* A drag is direct manipulation: the thumb is already under the finger, so it
   tracks 1:1 with no easing to lag behind it. */
[data-rcl-selection-row][data-kind="switch"][data-dragging="true"] [data-rcl-selection-indicator]::before {
  transition: background-color var(--dur-quick) var(--ease-standard);
}
[data-rcl-selection-row][data-kind="switch"][data-dragging="true"] { user-select: none; -webkit-user-select: none; }

/* The copy track keeps room for a short word (14ch) and shrinks no further, so a squeezed row never
   splits "East"; a longer unbroken token breaks inside the track instead of widening it. */
[data-rcl-selection-copy] { display: grid; grid-template-columns: minmax(14ch, 1fr); gap: var(--space-3xs); min-inline-size: 0; align-content: center; min-block-size: var(--tap-target-min); }
[data-rcl-selection-label] { font: var(--text-body); font-weight: 650; overflow-wrap: break-word; }
[data-rcl-selection-description], [data-rcl-selection-error] { font: var(--text-caption); color: var(--color-muted-foreground); overflow-wrap: break-word; }
[data-rcl-selection-error] { color: color-mix(in srgb, var(--color-danger) 70%, var(--color-foreground)); }
[data-rcl-selection-row][data-invalid="true"] [data-rcl-selection-indicator] { border-color: var(--color-danger); }

@media (prefers-reduced-motion: reduce) {
  [data-rcl-selection-row],
  [data-rcl-selection-indicator],
  [data-rcl-selection-indicator]::after,
  [data-rcl-selection-indicator]::before { transition: none; }
}
`;function Ze(){return e.jsx(ye,{libraryId:"react-component-library:SelectionControl",version:"1.0.15",css:Qe})}const er=ve(function({kind:a,label:r,labelPlacement:d="start",description:u,error:n,checked:l,defaultChecked:m=!1,disabled:x,id:S,indeterminate:v=!1,onCheckedChange:f,onChange:k,required:E,"aria-labelledby":z,...b}){const X=i.useId(),P=S??`rcl-selection-${X.replace(/:/g,"")}`,[A,J]=i.useState(m),R=l!==void 0,Q=R?l:A,B=i.useRef(null),Y=i.useRef(null),N=i.useRef(null),L=i.useRef(!1),C=i.useRef(null),_=i.useRef(null),[M,ne]=i.useState(!1),[V,Z]=i.useState(null),I=r!=null||u!=null||n!=null,ee=`${P}-label`,W=u?`${P}-description`:void 0,T=n?`${P}-error`:void 0,s=a==="switch"&&!x,h=V??Q,y=V!==null;i.useEffect(()=>{B.current&&(B.current.indeterminate=v)},[v]);const p=c=>{const j=c.target.checked;R||J(j),f==null||f(j),k==null||k(c)},$=()=>{L.current=!0,C.current!==null&&window.clearTimeout(C.current),C.current=window.setTimeout(()=>{L.current=!1,C.current=null},Je)};i.useEffect(()=>()=>{var c;C.current!==null&&window.clearTimeout(C.current),(c=_.current)==null||c.call(_)},[]);const re=()=>{var c;N.current=null,ne(!1),Z(null),(c=Y.current)==null||c.style.removeProperty("--rcl-switch-x")},ae=(c,j)=>{const w=c.startChecked?c.travel:0;return Math.max(0,Math.min(c.travel,w+(j-c.startX)))},te=()=>{var c;(c=_.current)==null||c.call(_),_.current=null},le=(c,j)=>{var D;const w=N.current;if(!w||w.pointerId!==c)return;if(!w.moved){if(Math.abs(j-w.startX)<Ke)return;w.moved=!0}const H=ae(w,j);(D=Y.current)==null||D.style.setProperty("--rcl-switch-x",`${H}px`);const K=H>w.travel/2;Z(o=>o===K?o:K)},se=(c,j)=>{var D;const w=N.current;if(!w||w.pointerId!==c)return;te();const H=w.moved?ae(w,j)>w.travel/2:null,K=w.startChecked;re(),H!==null&&($(),H!==K&&((D=B.current)==null||D.click()))},ce=c=>{const j=N.current;!j||j.pointerId!==c||(te(),j.moved&&$(),re())},me=c=>{if(!s||c.button!==0)return;const j=Y.current;if(!j)return;L.current=!1,N.current={pointerId:c.pointerId,startX:c.clientX,startChecked:Q,travel:Ge(j),moved:!1},ne(!0);const w=D=>{le(D.pointerId,D.clientX)},H=D=>{se(D.pointerId,D.clientX)},K=D=>{ce(D.pointerId)};te(),window.addEventListener("pointermove",w),window.addEventListener("pointerup",H),window.addEventListener("pointercancel",K),_.current=()=>{window.removeEventListener("pointermove",w),window.removeEventListener("pointerup",H),window.removeEventListener("pointercancel",K)}},ue=c=>{L.current&&c.target!==B.current&&(L.current=!1,C.current!==null&&(window.clearTimeout(C.current),C.current=null),c.preventDefault())};return e.jsxs(e.Fragment,{children:[e.jsx(Ze,{"data-testid":"primitives.selection-control"}),e.jsxs("label",{"data-rcl-selection-row":!0,"data-kind":a,"data-state":v?"mixed":h?"checked":"unchecked","data-disabled":x?"true":"false","data-invalid":n?"true":"false","data-label-placement":d,"data-bare":I?"false":"true","data-pressed":M?"true":"false","data-dragging":y?"true":"false",htmlFor:P,onClick:ue,children:[e.jsx("input",{"data-testid":"primitives.selection-control",...b,ref:B,id:P,type:a==="radio"?"radio":"checkbox",role:a==="switch"?"switch":a,"aria-labelledby":I?ee:z,"aria-checked":a==="switch"?Q:void 0,"aria-describedby":[W,T].filter(Boolean).join(" ")||void 0,"aria-invalid":n?!0:void 0,checked:Q,disabled:x,required:E,onChange:p,"data-rcl-selection-input":!0}),e.jsx("span",{ref:Y,"aria-hidden":"true","data-rcl-selection-indicator":!0,onPointerDown:s?me:void 0}),I&&e.jsxs("span",{"data-rcl-selection-copy":!0,children:[r!=null&&e.jsx("span",{id:ee,"data-rcl-selection-label":!0,children:r}),u&&e.jsx("span",{id:W,"data-rcl-selection-description":!0,children:u}),n&&e.jsx("span",{id:T,"data-rcl-selection-error":!0,role:"alert",children:n})]})]})]})}),_e=ve(function(a){return e.jsx(er,{"data-testid":"controls.checkbox",...a,kind:"checkbox"})});function rr(t){const a=(t.transports??[]).flatMap(r=>Object.values(r.capabilities??{}));return[...t.capabilities,...a].filter((r,d,u)=>u.findIndex(n=>n.name===r.name&&n.status===r.status)===d)}function fe(t,a){var r,d;return(r=t.transports)!=null&&r.length?(d=t.transports.find(u=>{var n,l;return u.health==="available"&&((l=(n=u.capabilities)==null?void 0:n[a])==null?void 0:l.status)==="available"}))==null?void 0:d.name:t.status==="available"&&(!t.health||t.health==="available")&&t.capabilities.some(u=>u.name===a&&u.status==="available")?t.transport||"default":void 0}function ie(t,a){return fe(t,a)!==void 0}function tr({act:t}){const a=["DPAD_UP","DPAD_LEFT","DPAD_CENTER","DPAD_RIGHT","DPAD_DOWN","BACK","HOME"];return e.jsxs(F,{"data-testid":g.pages.deviceRemotePanel,children:[e.jsx(q,{children:e.jsx(O,{children:"Directional remote"})}),e.jsxs(U,{className:"flex flex-col gap-3",children:[e.jsx("div",{className:"grid grid-cols-3 gap-2",children:a.map(r=>e.jsx(oe,{onClick:()=>t({key:r},"input"),children:r},r))}),e.jsx(je,{"aria-label":"Remote text",className:"rounded-md border p-2",placeholder:"Type text",onKeyDown:r=>{r.key==="Enter"&&t({text:r.currentTarget.value},"input")}})]})]})}function ar(t,a){return a?`${t} (${a})`:t}function nr({state:t,act:a}){var m,x,S,v,f,k,E,z;const r=(m=t.properties)==null?void 0:m.volume,d=r==null?void 0:r.value,u=(S=(x=t.properties)==null?void 0:x.muted)==null?void 0:S.value,n=(r==null?void 0:r.state_domain)==="receiver_volume",l=(v=t.conflicts)==null?void 0:v.volume;return e.jsxs(F,{"data-testid":g.pages.deviceMediaPanel,children:[e.jsx(q,{children:e.jsx(O,{children:"Media transport"})}),e.jsxs(U,{className:"flex flex-wrap gap-2",children:[e.jsxs("div",{"data-testid":g.pages.deviceNowPlaying,className:"basis-full",children:["Now playing: ",String(((k=(f=t.properties)==null?void 0:f.application)==null?void 0:k.value)??"unknown")," · ",String(((z=(E=t.properties)==null?void 0:E.player_state)==null?void 0:z.value)??"unknown")]}),n&&e.jsx("p",{className:"basis-full text-sm",children:"Receiver volume is reported; physical output volume is unavailable."}),l&&e.jsxs("p",{className:"basis-full text-sm",children:["Volume transports disagree: ",l]}),["play","pause","stop","previous","next"].map(b=>e.jsx(oe,{onClick:()=>a({media:b},"media"),children:b},b)),e.jsx(Se,{className:"flex-1",label:n?"Receiver volume":"Volume",min:0,max:1,step:.01,"aria-label":n?"Receiver volume":"Volume",value:typeof d=="number"?d:0,onChange:b=>void a({property:"volume",value:b},"media")}),e.jsx(_e,{className:"flex items-center gap-2",label:e.jsx(e.Fragment,{children:n?"Receiver mute":"Mute"}),"aria-label":n?"Receiver mute":"Mute",checked:u===!0,onChange:b=>void a({property:"muted",value:b.currentTarget.checked},"media")})]})]})}function sr({device:t,state:a,act:r}){const d=a.properties??{},u=t.properties??Object.keys(d).map(n=>{var l;return{name:n,value_type:typeof((l=d[n])==null?void 0:l.value),writable:!1}});return e.jsxs(F,{"data-testid":g.pages.devicePropertyPanel,children:[e.jsx(q,{children:e.jsx(O,{children:"Properties"})}),e.jsx(U,{className:"flex flex-col gap-2",children:u.map(n=>{var v;const l=d[n.name],m=l==null?void 0:l.value,x=ar(n.name,n.state_domain||(l==null?void 0:l.state_domain)),S=f=>void r({property:n.name,value:f},"property");return(v=n.enumeration)!=null&&v.length?e.jsxs("label",{children:[x,e.jsx(Ee,{options:[...n.enumeration.map(f=>({value:String(f),label:String(f)}))],"aria-label":n.name,disabled:!n.writable,defaultValue:String(m??""),onValueChange:f=>S(f)})]},n.name):n.value_type==="boolean"?e.jsx(_e,{label:e.jsx(e.Fragment,{children:x}),"aria-label":n.name,checked:m===!0,disabled:!n.writable,onChange:f=>S(f.currentTarget.checked)},n.name):n.value_type==="number"&&n.minimum!==void 0&&n.maximum!==void 0?e.jsxs("div",{children:[e.jsx("span",{children:x}),e.jsx(Se,{"aria-label":n.name,min:n.minimum,max:n.maximum,value:typeof m=="number"?m:n.minimum,disabled:!n.writable,onChange:S})]},n.name):e.jsxs("label",{children:[x,e.jsx(je,{"aria-label":n.name,type:"text",defaultValue:String(m??""),disabled:!n.writable,onBlur:f=>S(f.currentTarget.value)})]},n.name)})})]})}function ir({capture:t}){const[a,r]=i.useState(),[d,u]=i.useState(!1),[n,l]=i.useState(""),m=async()=>{u(!0),l("");try{r(await t())}catch(x){l(x instanceof Error?x.message:"Capture failed")}finally{u(!1)}};return e.jsxs(F,{"data-testid":g.pages.deviceLiveView,children:[e.jsx(q,{children:e.jsx(O,{children:"Device screen"})}),e.jsxs(U,{className:"space-y-3",children:[e.jsx("p",{children:"Screen captures preserve the full frame."}),e.jsx(oe,{disabled:d,onClick:()=>void m(),children:d?"Capturing…":"Capture screen"}),n&&e.jsx("p",{role:"alert",children:n}),a&&e.jsxs("figure",{children:[e.jsx("img",{className:"w-full rounded-md",src:$e(a.id),alt:"Device screen capture"}),e.jsx("figcaption",{children:a.redaction_verified?`Redacted per configured rules: ${(a.applied_rules??[]).join(", ")}`:`Unredacted · ${(a.applied_rules??["redaction_not_requested","content_classification_not_performed"]).join(", ")} · ${new Date(a.created_at).toLocaleTimeString()}`})]})]})]})}function or({state:t}){return e.jsxs(F,{"data-testid":g.pages.deviceSensorPanel,children:[e.jsx(q,{children:e.jsx(O,{children:"Sensors"})}),e.jsx(U,{children:Object.entries(t.properties??{}).map(([a,r])=>e.jsxs("p",{children:[a,": ",String(r.value)]},a))})]})}function lr({state:t}){return e.jsxs(F,{"data-testid":g.pages.deviceLogPanel,children:[e.jsx(q,{children:e.jsx(O,{children:"Capability diagnostics"})}),e.jsx(U,{children:e.jsx("pre",{children:JSON.stringify(t.unavailable??{},null,2)})})]})}function cr({state:t}){var n;const a=t.wireless_debugging,r=(a==null?void 0:a.native_supported)===!1?"Not supported by this Android version":(a==null?void 0:a.native_enabled)===!0?"Enabled":(a==null?void 0:a.native_enabled)===!1?"Disabled":"Unknown",d=(a==null?void 0:a.legacy_tcp_enabled)===!0?`Enabled${a.legacy_tcp_port?` (port ${a.legacy_tcp_port})`:""}`:(a==null?void 0:a.legacy_tcp_enabled)===!1?"Disabled":"Unknown",u=[["Foreground",t.foreground_package||"unknown"],["Screen",t.screen_state||"unknown"],["Lock",t.lock_state||"unknown"],["Android dream service",t.dream_state||"unknown"],...t.dream_component?[["Dream component",t.dream_component]]:[],...a||(n=t.unavailable)!=null&&n.wireless_debugging?[["Paired wireless debugging",r],["Legacy ADB over TCP",d]]:[]];return e.jsxs(F,{role:"region","aria-label":"Current device state",children:[e.jsx(q,{children:e.jsx(O,{children:"Current device state"})}),e.jsx(U,{children:e.jsx("dl",{className:"grid grid-cols-2 gap-2",children:u.map(([l,m])=>e.jsxs("div",{children:[e.jsx("dt",{className:"text-sm text-app-muted-foreground",children:l}),e.jsx("dd",{children:m})]},l))})})]})}function dr(t){const{device:a}=t;return e.jsxs("div",{className:"grid gap-4 lg:grid-cols-2",children:[ie(a,"screenshot")&&e.jsx(ir,{...t}),ie(a,"input")&&e.jsx(tr,{...t}),ie(a,"media")&&e.jsx(nr,{...t}),ie(a,"property")&&e.jsx(sr,{...t}),ie(a,"sensor")&&e.jsx(or,{...t}),ie(a,"device-logs")&&e.jsx(lr,{...t})]})}function wr(){const{deviceId:t=""}=Ne();return e.jsx(ur,{deviceId:t},t)}function ur({deviceId:t}){var ee,W,T;const[a]=Ce(),[r,d]=i.useState(),[u,n]=i.useState({}),[l,m]=i.useState(""),[x,S]=i.useState(!0),[v,f]=i.useState(),k=a.get("fixture"),E=i.useRef(!0),z=()=>E.current,b=i.useRef(),X=i.useRef(),P=i.useRef(!1),A=i.useRef(Promise.resolve()),[J,R]=i.useState(""),[Q,B]=i.useState(0),[Y,N]=i.useState(!1),L=async()=>b.current&&Date.parse(b.current.expires_at)>Date.now()?b.current:(X.current||(X.current=Fe(t,"browser-operator").then(({session:s})=>(b.current=s,f(s),s)).finally(()=>{X.current=void 0})),X.current),C=()=>{const s=A.current.then(async()=>{const h=b.current;h&&(await ke(h.id),b.current=void 0,f(void 0),R(""))}).catch(h=>R(h instanceof Error?h.message:"Release failed"));return A.current=s,s};i.useEffect(()=>(E.current=!0,()=>{E.current=!1,(async()=>{await A.current;const h=b.current??await X.current;h&&await ke(h.id)})().catch(()=>{})}),[t]);const _=i.useCallback(async()=>{if(k==="loading"){S(!0);return}if(k==="request-error"){S(!1),m("Device request failed");return}if(!P.current){P.current=!0;try{const h={...(await Te(t)).device};k==="empty"&&(h.capabilities=[]),k==="unreachable"&&(h.status="unreachable",h.health="unreachable",h.health_reason="Host node is offline."),d(h),n(await pe(t));const y=await Pe().catch(()=>({sessions:[]}));f(y.sessions.find(p=>p.device_id===t&&p.state==="held")),m("")}catch(s){m(s instanceof Error?s.message:"Device request failed")}finally{P.current=!1,S(!1)}}},[t,k]);i.useEffect(()=>{_()},[_]),i.useEffect(()=>Ae(t,s=>n(h=>({...h,properties:{...h.properties,[s.attribute]:{value:s.new_value,status:"available",transport:"event"}}}))),[t]);const M=!!r;i.useEffect(()=>{if(!M||k==="loading")return;let s=!0,h;const y=async()=>{try{const p=await pe(t);s&&n(p)}catch(p){s&&R(p instanceof Error?p.message:"State refresh failed")}finally{s&&(h=setTimeout(()=>void y(),2e3))}};return h=setTimeout(()=>void y(),2e3),()=>{s=!1,clearTimeout(h)}},[M,t,k]);const ne=(s,h)=>{B(p=>p+1);const y=A.current.then(async()=>{if(!r||!z())return;const p=fe(r,h);if(!p)throw new Error("No healthy transport supports this control");const $=await L();z()&&(await Ie(t,{...s,actor:"browser-operator",lease_token:$.lease_token??"",transport:p==="default"?void 0:p}),n(await pe(t)),R(""))}).catch(p=>R(p instanceof Error?p.message:"Control failed")).finally(()=>B(p=>p-1));return A.current=y,y},V=()=>{const s=A.current.then(async()=>{var $,re,ae;if(!z())throw new Error("Device view closed");const h=await L(),y=r&&fe(r,"screenshot");if(!y)throw new Error("No healthy transport supports capture");if(!z())throw new Error("Device view closed");const p=await Me(t,"browser-operator",h.lease_token??"",{id:"operator-frame",transport:y==="default"?void 0:y,max_duration_ms:15e3,require_unlocked:!0,redact_sensitive_content:!1,steps:[{id:"screen",kind:"observe"}]});if(p.disposition!=="passed"||!(($=p.evidence)!=null&&$[0]))throw new Error(((ae=(re=p.chapters)==null?void 0:re.find(te=>te.disposition!=="passed"))==null?void 0:ae.message)??"No verified frame returned");return p.evidence[0]});return A.current=s.then(()=>{},()=>{}),s},Z=i.useMemo(()=>r?rr(r):[],[r]);if(x)return e.jsx("section",{"data-testid":g.pages.deviceDetail,className:"p-6",role:"status",children:"Loading device…"});if(l||!r)return e.jsx("section",{"data-testid":g.pages.deviceDetail,className:"p-6",children:e.jsx("p",{role:"alert",children:l||"Device not found"})});const I=r.health==="unreachable"||r.status==="unreachable";return e.jsxs("section",{"data-testid":g.pages.deviceDetail,className:"flex flex-col gap-4","aria-labelledby":"device-detail-heading",children:[e.jsxs("div",{children:[e.jsx("h2",{id:"device-detail-heading",className:"text-2xl font-semibold",children:r.name||r.id}),e.jsx("p",{className:"text-app-muted-foreground",children:r.model||r.serial||r.id})]}),I&&e.jsx("p",{"data-testid":g.pages.deviceUnreachableReason,role:"alert",children:r.health_reason||"The device is unreachable."}),e.jsxs(F,{"data-testid":g.pages.deviceSessionHistory,children:[e.jsx(q,{children:e.jsx(O,{children:"Sessions"})}),e.jsx(U,{children:v?`Active lease held by ${v.actor} until ${v.expires_at}`:"No active session"})]}),e.jsx("p",{"data-testid":"lease-bar",role:"status",children:v?`Live session: ${v.actor}`:"No live session"}),(r.transport==="wireless"||((ee=r.transports)==null?void 0:ee.some(s=>s.name==="wireless")))&&e.jsx(oe,{disabled:Y,onClick:async()=>{N(!0);try{const s=await Le(t);d(s.device),n(await pe(t)),R("")}catch(s){R(s instanceof Error?s.message:"Reconnect failed")}finally{N(!1)}},children:Y?"Reconnecting…":"Refresh connection"}),!I&&e.jsx(oe,{"data-testid":g.pages.deviceProbeNow,onClick:()=>void _(),children:"Refresh state"}),J&&e.jsx("p",{role:"alert",children:J}),Q>0&&e.jsx("p",{role:"status",children:"Sending control…"}),(v==null?void 0:v.id)===((W=b.current)==null?void 0:W.id)&&v&&e.jsx(oe,{onClick:C,children:"End control session"}),!I&&e.jsx(cr,{state:u}),!I&&e.jsx(dr,{device:r,state:u,refresh:_,act:ne,capture:V}),e.jsxs(F,{"data-testid":g.pages.deviceCapabilityMatrix,children:[e.jsx(q,{children:e.jsx(O,{children:"Capabilities"})}),e.jsx(U,{children:e.jsx(qe,{mode:"semantic",className:"w-full text-left",children:e.jsx("tbody",{children:Z.map(s=>e.jsxs("tr",{children:[e.jsx("td",{children:s.name}),e.jsx("td",{"data-testid":g.pages.capabilityDisposition,children:s.status}),e.jsxs("td",{"data-testid":g.pages.capabilityReason,children:[s.status==="available"?"Ready":s.prerequisite||s.reason||s.next_action||"Unavailable",s.status==="unsupported"&&e.jsx("span",{"data-testid":g.pages.unsupportedReason,className:"sr-only",children:s.reason||"Unsupported"})]})]},`${s.name}-${s.status}`))})})})]}),e.jsxs(F,{"data-testid":g.pages.deviceStrategySelection,children:[e.jsx(q,{children:e.jsx(O,{children:r.strategy_id||"Selected strategy"})}),e.jsx(U,{"data-testid":g.pages.deviceStrategyRationale,children:"Capabilities determine the control panels; transport health and prerequisites are shown below."})]}),e.jsxs(F,{"data-testid":g.pages.deviceIdentityClaims,children:[e.jsx(q,{children:e.jsx(O,{children:"Identity claims"})}),e.jsxs(U,{children:[r.identity_reason&&e.jsx("p",{"data-testid":g.pages.deviceIdentityReason,children:r.identity_reason}),(T=r.claims)!=null&&T.length?e.jsx("ul",{children:r.claims.map(s=>e.jsxs("li",{children:[s.kind,"=",s.value," · ",s.evidence," · ",s.strategy_id]},`${s.kind}-${s.value}-${s.evidence}`))}):e.jsx("p",{children:"No hardware identity claim has been observed."})]})]}),e.jsxs("div",{"data-testid":g.pages.deviceTransport,className:"flex flex-col gap-2",children:[e.jsxs("p",{className:"rounded-md border p-3 text-sm",children:["Host node: ",r.host_node_id||"host node unavailable"]}),(r.transports??[{strategy_id:r.strategy_id,name:r.transport||"default",endpoint:r.endpoint,health:r.health||r.status,health_reason:r.health_reason,capabilities:Object.fromEntries(Z.map(s=>[s.name,s]))}]).map(s=>e.jsxs("div",{className:"rounded-md border p-3",children:[e.jsxs("p",{children:[s.strategy_id," · ",s.name]}),e.jsxs("p",{className:"text-sm",children:[s.endpoint||"endpoint unavailable"," · ",s.health||"unknown"]})]},`${s.strategy_id}-${s.name}`))]}),k==="stale"||k==="probing"?e.jsx("p",{role:"status",children:"Showing the last known snapshot while a probe is in flight."}):null]})}export{wr as DeviceDetailPage};
