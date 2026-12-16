var X=Object.defineProperty;var Z=(e,n,a)=>n in e?X(e,n,{enumerable:!0,configurable:!0,writable:!0,value:a}):e[n]=a;var w=(e,n,a)=>Z(e,typeof n!="symbol"?n+"":n,a);import{r as i,j as r,S as F,b as _,c as rr}from"./index-XsTu406m.js";import{w as er,a as A,s as j}from"./strings.generated-CTj8h55G.js";import{B as ar}from"./Button-CTrt3x5m.js";const tr=i.createContext(null);let h;function nr(){if(h)return h;let e;const n=()=>{if(!(typeof document>"u"))return e??(e=document.querySelector("[data-vrooli-live-announcer]")??void 0),e||(e=document.createElement("div"),e.dataset.vrooliLiveAnnouncer="true",e.setAttribute("aria-live","polite"),e.setAttribute("aria-atomic","true"),e.style.position="fixed",e.style.inlineSize="1px",e.style.blockSize="1px",e.style.overflow="hidden",e.style.clipPath="inset(50%)",document.body.appendChild(e)),e};return h={announce(a,s={}){const o=n();!o||!a.trim()||(o.setAttribute("aria-live",s.priority??"polite"),o.textContent=a.trim())},clear(){e&&(e.textContent="")}},h}function sr(){return i.useContext(tr)??nr()}function or(){const e=sr();return i.useCallback((n,a)=>e.announce(n,a),[e])}function ir(){return i.useSyncExternalStore(e=>typeof window>"u"?()=>{}:(window.addEventListener("online",e),window.addEventListener("offline",e),()=>{window.removeEventListener("online",e),window.removeEventListener("offline",e)}),()=>typeof navigator>"u"||navigator.onLine,()=>!0)}const cr=`
  [data-rcl-async-boundary] {
    --rcl-async-border: var(--color-border);
    --rcl-async-surface: var(--color-surface);
    --rcl-async-raised: var(--color-surface-raised);
    --rcl-async-foreground: var(--color-foreground);
    --rcl-async-muted: var(--color-muted-foreground);
    --rcl-async-primary: var(--color-primary);
    min-inline-size: 0;
    overflow-wrap: break-word;
    overflow: clip;
    border: 1px solid var(--rcl-async-border);
    border-radius: var(--radius-panel);
    background: var(--rcl-async-surface);
    color: var(--rcl-async-foreground);
    box-shadow: var(--elev-raised);
  }
  [data-rcl-async-description] {
    position: absolute;
    inline-size: 1px;
    block-size: 1px;
    padding: 0;
    margin: -1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
    border: 0;
  }
  [data-rcl-async-content] {
    min-inline-size: 0;
    padding: var(--space-lg);
  }
  [data-rcl-async-boundary][data-presentation="inline"] { overflow: visible; border: 0; border-radius: 0; background: transparent; box-shadow: none; }
  [data-rcl-async-boundary][data-presentation="inline"] [data-rcl-async-content] { padding: 0; }
  [data-rcl-async-state] {
    display: flex;
    align-items: flex-start;
    gap: var(--space-xs);
    padding: var(--space-sm) var(--space-md);
    border-block-end: 1px solid color-mix(in srgb, currentColor 16%, var(--rcl-async-border));
    background: color-mix(in srgb, currentColor 6%, var(--rcl-async-raised));
    color: var(--rcl-async-muted);
    font: var(--text-caption);
  }
  [data-rcl-async-state][data-tone="warning"] { color: var(--color-warning-foreground); }
  [data-rcl-async-state][data-tone="danger"] { color: var(--color-danger-foreground); }
  [data-rcl-async-state][data-tone="success"] { color: var(--color-success-foreground); }
  [data-rcl-async-state][data-tone="primary"] { color: var(--color-primary-text); }
  [data-rcl-async-state-mark] {
    display: grid;
    flex: 0 0 auto;
    place-items: center;
    inline-size: 1.25rem;
    block-size: 1.25rem;
    margin-block-start: -.125rem;
    border: 1px solid currentColor;
    border-radius: 50%;
    overflow: hidden;
    font: 700 .75rem/1 system-ui, sans-serif;
  }
  /* One shrinkable column: a grid track otherwise grows to the longest unbroken word (break-word does not lower min-content). */
  [data-rcl-async-state-copy] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-3xs); min-inline-size: 0; }
  [data-rcl-async-state-title] { color: var(--rcl-async-foreground); font-weight: 700; }
  [data-rcl-async-state-detail] { color: var(--rcl-async-muted); }
  [data-rcl-async-state-action] { flex: 0 1 auto; min-inline-size: 0; max-inline-size: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-inline-start: auto; min-block-size: var(--tap-target-min); border: 1px solid currentColor; border-radius: var(--radius-control); background: transparent; color: inherit; padding-inline: var(--space-xs); font: var(--text-label); cursor: pointer; }
  [data-rcl-async-state-action]:hover { background: color-mix(in srgb, currentColor 10%, transparent); }
  /* One shrinkable column whose items stretch: centred items keep their max-content width, which a long word spills past the boundary. */
  [data-rcl-async-loading], [data-rcl-async-failure] {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    min-inline-size: 0;
    min-block-size: 10rem;
    align-items: center;
    justify-items: stretch;
    align-content: center;
    gap: var(--space-sm);
    padding: var(--space-xl);
    text-align: center;
  }
  [data-rcl-async-loading-copy], [data-rcl-async-failure-copy] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-2xs); min-inline-size: 0; max-inline-size: 38rem; }
  [data-rcl-async-loading-title], [data-rcl-async-failure-title] { font: var(--text-subtitle); }
  [data-rcl-async-muted] { color: var(--rcl-async-muted); font: var(--text-body); }

  [data-rcl-async-spinner] {
    justify-self: center;
    inline-size: 1.5rem;
    block-size: 1.5rem;
    border: 2px solid color-mix(in srgb, var(--rcl-async-primary) 24%, transparent);
    border-block-start-color: var(--rcl-async-primary);
    border-radius: 50%;
    animation: rcl-async-spin var(--dur-moderate) linear infinite;
  }
  [data-rcl-async-skeleton] { display: grid; align-content: center; gap: var(--space-sm); inline-size: min(100%, 34rem); }
  [data-rcl-async-skeleton-line] { block-size: .75rem; border-radius: var(--radius-pill); background: linear-gradient(90deg, var(--color-surface-muted), color-mix(in srgb, var(--rcl-async-primary) 12%, var(--color-surface-muted)), var(--color-surface-muted)); background-size: 200% 100%; animation: rcl-async-shimmer 1.4s var(--ease-standard) infinite; }
  [data-rcl-async-skeleton-line="wide"] { inline-size: 100%; }
  [data-rcl-async-skeleton-line="medium"] { inline-size: 72%; }
  [data-rcl-async-skeleton-line="short"] { inline-size: 44%; }
  [data-rcl-async-skeleton] { justify-self: center; }
  [data-rcl-async-retry] {
    justify-self: center;
    max-inline-size: 100%;
    min-block-size: var(--tap-target-min);
    border: 1px solid var(--rcl-async-primary);
    border-radius: var(--radius-control);
    background: var(--rcl-async-primary);
    color: var(--color-primary-foreground);
    padding-inline: var(--space-md);
    font: var(--text-label);
    cursor: pointer;
    transition: transform var(--dur-quick) var(--ease-standard), filter var(--dur-quick) var(--ease-standard);
  }
  [data-rcl-async-retry]:hover { filter: brightness(1.06); transform: translateY(-1px); }
  [data-rcl-async-retry]:active { transform: translateY(0) scale(.98); }
  [data-rcl-async-retry][aria-busy="true"] { cursor: wait; opacity: .78; }
  @keyframes rcl-async-spin { to { transform: rotate(360deg); } }
  @keyframes rcl-async-shimmer { to { background-position: -200% 0; } }

  @media (max-width: 30rem) {
    [data-rcl-async-state] { display: grid; grid-template-columns: auto minmax(0, 1fr); }
    [data-rcl-async-state-action] { grid-column: 2; justify-self: start; margin-inline-start: 0; }
    [data-rcl-async-content] { padding: var(--space-md); }
    [data-rcl-async-loading], [data-rcl-async-failure] { min-block-size: 9rem; padding: var(--space-lg) var(--space-md); }
  }
`,O={pending:{title:"Loading",detail:"Preparing the latest content…",mark:"•",tone:"primary"},refreshing:{title:"Refreshing",detail:"Checking for newer information…",mark:"↻",tone:"primary"},stale:{title:"Showing saved content",detail:"We’ll update this view when fresh information arrives.",mark:"•",tone:"warning"},"partial-error":{title:"Some information needs attention",detail:"The rest of this view is still available.",mark:"!",tone:"warning"},offline:{title:"You’re offline",detail:"Showing the latest content saved on this device.",mark:"⌁",tone:"neutral"}};function lr(e){return["refreshing","stale","partial-error","offline"].includes(e)}function dr(){return r.jsxs("div",{"data-rcl-async-skeleton":!0,"aria-hidden":"true",children:[r.jsx("span",{"data-rcl-async-skeleton-line":"wide"}),r.jsx("span",{"data-rcl-async-skeleton-line":"medium"}),r.jsx("span",{"data-rcl-async-skeleton-line":"short"})]})}const ur=i.forwardRef(function({status:n="idle",children:a,pending:s,loadingLabel:o="Loading content",loadingDetail:l="This may take a moment.",error:c="We couldn’t load this content. Try again when you’re ready.",errorTitle:y="We hit a snag",stateTitle:v,stateDetail:m,presentation:b="framed",retry:p,offline:x,detectOffline:q=!0,preserveContent:K,loadingDelay:z=160,className:P,style:D,id:S,"aria-label":Y,"aria-labelledby":M},W){const $=ir(),C=or(),H=i.useId().replace(/:/g,""),E=`${S??`rcl-async-${H}`}-description`,[T,k]=i.useState(n!=="pending"),[d,L]=i.useState(!1),B=i.useRef(),t=(x??(q&&!$))&&n!=="error"?"offline":n,I=K??lr(t),U=a!=null&&(t==="idle"||t==="success"||I);i.useEffect(()=>{if(t!=="pending"){k(!0);return}k(!1);const g=Math.max(0,Math.min(2e3,z)),V=window.setTimeout(()=>k(!0),g);return()=>window.clearTimeout(V)},[t,z]),i.useEffect(()=>{if(B.current===t)return;B.current=t;const g=t==="pending"?"Loading content":t==="refreshing"?"Refreshing content":t==="stale"?"Showing saved content":t==="partial-error"?"Some content needs attention":t==="offline"?"You are offline. Showing saved content":t==="error"?"Content failed to load":t==="success"?"Content loaded":void 0;g&&C(g,{priority:t==="error"?"assertive":"polite"})},[C,t]);const f=Object.prototype.hasOwnProperty.call(O,t)?O[t]:void 0,u=f?{...f,title:v??f.title,detail:m??f.detail}:void 0,G=t==="error"?"alert":t==="pending"||t==="refreshing"||t==="offline"?"status":void 0,J=t==="pending"||t==="refreshing"||d,Q=(u==null?void 0:u.detail)??(t==="error"?"Content failed to load.":"Content is ready."),R=async()=>{if(!(!p||d)){L(!0);try{await p()}finally{L(!1)}}};return r.jsxs(r.Fragment,{children:[r.jsx(F,{libraryId:"react-component-library:AsyncBoundary",version:"1.0.16",css:cr}),r.jsxs("section",{ref:W,id:S,className:P,style:D,role:G,"aria-label":Y,"aria-labelledby":M,"aria-describedby":E,"aria-busy":J||void 0,"data-rcl-async-boundary":"true","data-rcl-async-status":t,"data-presentation":b,children:[r.jsx("span",{id:E,"data-rcl-async-description":!0,children:Q}),u&&r.jsxs("div",{"data-rcl-async-state":!0,"data-tone":u.tone,children:[r.jsx("span",{"data-rcl-async-state-mark":!0,"aria-hidden":"true",children:u.mark}),r.jsxs("span",{"data-rcl-async-state-copy":!0,children:[r.jsx("span",{"data-rcl-async-state-title":!0,children:u.title}),r.jsx("span",{"data-rcl-async-state-detail":!0,children:u.detail})]}),p&&t!=="error"&&r.jsx("button",{type:"button","data-testid":"feedback.async-boundary.state-action","data-rcl-async-state-action":!0,"aria-busy":d||void 0,disabled:d,onClick:()=>void R(),children:d?"Trying again…":t==="offline"?"Try again":"Retry"})]}),U?r.jsx("div",{"data-rcl-async-content":!0,children:a}):t==="pending"?r.jsx("div",{"data-rcl-async-loading":!0,children:s||r.jsxs(r.Fragment,{children:[T&&r.jsx(dr,{}),r.jsx("span",{"data-rcl-async-muted":!0,children:o}),T&&r.jsx("span",{"data-rcl-async-muted":!0,children:l})]})}):t==="error"?r.jsxs("div",{"data-rcl-async-failure":!0,children:[r.jsx("span",{"data-rcl-async-state-mark":!0,"data-tone":"danger","aria-hidden":"true",children:"!"}),r.jsxs("span",{"data-rcl-async-failure-copy":!0,children:[r.jsx("strong",{"data-rcl-async-failure-title":!0,children:y}),r.jsx("span",{"data-rcl-async-muted":!0,children:c}),p&&r.jsx("span",{children:r.jsx("button",{type:"button","data-testid":"feedback.async-boundary.retry","data-rcl-async-retry":!0,"aria-busy":d||void 0,disabled:d,onClick:()=>void R(),children:d?"Trying again…":"Try again"})})]})]}):r.jsx("div",{"data-rcl-async-content":!0,children:r.jsx("span",{"data-rcl-async-muted":!0,children:t==="offline"?"Reconnect to refresh this view.":"No content is available yet."})})]})]})}),yr=`
/* The boundary this composes shrinks to nothing in a squeezed row; the error declares its least width. */
[data-rcl-error-state] { min-inline-size: min(16rem, 100%); }
[data-rcl-error-detail] { display: grid; gap: var(--space-2xs); margin-block-start: var(--space-2xs); min-inline-size: 0; }
[data-rcl-error-disclosure] { min-inline-size: 0; }
[data-rcl-error-disclosure] > summary {
  cursor: pointer; list-style: none; display: inline-flex; align-items: center; gap: var(--space-3xs);
  color: var(--color-muted-foreground); font: var(--text-caption);
  border-radius: var(--radius-control);
}
[data-rcl-error-disclosure] > summary::-webkit-details-marker { display: none; }
[data-rcl-error-disclosure] > summary::after { content: "▾"; font-size: .8em; transition: transform var(--dur-quick) var(--ease-standard); }
[data-rcl-error-disclosure][open] > summary::after { transform: rotate(180deg); }
[data-rcl-error-disclosure] > summary:hover { color: var(--color-foreground); }
[data-rcl-error-disclosure] > summary:focus-visible { outline: var(--border-strong) solid var(--color-focus); outline-offset: var(--space-3xs); }
[data-rcl-error-trace] {
  margin: var(--space-2xs) 0 0;
  padding: var(--space-2xs);
  max-block-size: 14rem; overflow: auto;
  border: var(--border-hairline) solid var(--color-border);
  border-radius: var(--radius-control);
  background: var(--color-surface-muted);
  color: var(--color-foreground);
  font-family: var(--font-mono);
  font-size: var(--text-caption-size); line-height: 1.5;
  white-space: pre-wrap; overflow-wrap: break-word;
}
[data-rcl-error-correlation] {
  color: var(--color-muted-foreground);
  font-family: var(--font-mono);
  font-size: var(--text-caption-size);
  user-select: all;
}
[data-rcl-error-actions] { display: flex; flex-wrap: wrap; gap: var(--space-2xs); margin-block-start: var(--space-2xs); }
@media (prefers-reduced-motion: reduce) { [data-rcl-error-disclosure] > summary::after { transition: none; } }
`,N=er(function({title:n,message:a="The operation could not be completed.",onRetry:s,detail:o,detailLabel:l,correlationId:c,actions:y,children:v}){const m=_(),b=n??m("feedback.error-state.something-went-wrong","Something went wrong"),p=l??m("feedback.error-state.technical-detail","Technical detail"),x=r.jsxs(r.Fragment,{children:[r.jsx(F,{libraryId:"react-component-library:ErrorState",version:"1.1.5",css:yr}),a,(o||c||y)&&r.jsxs("div",{"data-rcl-error-detail":!0,children:[o&&r.jsxs("details",{"data-rcl-error-disclosure":!0,"data-testid":"feedback.error-state-disclosure",children:[r.jsx("summary",{children:p}),r.jsx("pre",{"data-rcl-error-trace":!0,"data-testid":"feedback.error-state-trace",children:o}),c&&r.jsx("p",{"data-rcl-error-correlation":!0,"data-testid":"feedback.error-state-correlation",children:c})]}),!o&&c&&r.jsx("p",{"data-rcl-error-correlation":!0,"data-testid":"feedback.error-state-correlation",children:c}),y&&r.jsx("div",{"data-rcl-error-actions":!0,children:y})]})]});return r.jsx("div",{"data-rcl-error-state":!0,"data-testid":"feedback.error-state",children:r.jsx(ur,{status:"error",errorTitle:b,error:x,retry:s,children:v})})});function pr(e=[],n=[]){return e.length!==n.length||n.some((a,s)=>!Object.is(a,e[s]))}class mr extends i.Component{constructor(){super(...arguments);w(this,"state",{error:null});w(this,"retry",async()=>{var s,o;const a=this.state.error;await((o=(s=this.props).onRetry)==null?void 0:o.call(s,a)),this.setState({error:null})})}static getDerivedStateFromError(a){return{error:a}}componentDidCatch(a,s){var o,l;(l=(o=this.props).onError)==null||l.call(o,a,s)}componentDidUpdate(a){this.state.error&&pr(a.resetKeys,this.props.resetKeys)&&this.setState({error:null})}render(){const{error:a}=this.state;if(!a)return this.props.children;if(this.props.fallback!==void 0)return this.props.fallback;const s=r.jsxs(r.Fragment,{children:[this.props.contextLabel?r.jsx("span",{"data-testid":"feedback.error-boundary","data-rcl-error-boundary-context":!0,style:{display:"block",marginBlockEnd:"var(--space-2xs)"},children:this.props.contextLabel}):null,r.jsx("span",{style:{display:"block"},children:this.props.message||"The surrounding interface is still available. Try again to restore this area."}),this.props.showDiagnostics?r.jsxs("details",{"data-rcl-error-boundary-diagnostics":!0,children:[r.jsx("summary",{children:"Show technical details"}),r.jsx("code",{children:a.message||"Unknown render error"})]}):null]});return r.jsx("div",{className:this.props.className,ref:this.props.forwardedRef,"data-rcl-error-boundary":!0,"data-state":"request-error","data-context":typeof this.props.contextLabel=="string"?this.props.contextLabel:void 0,children:r.jsx(N,{title:this.props.title??"This area needs a reset",message:s,onRetry:this.retry})})}}const fr=i.forwardRef(function(n,a){return r.jsx(mr,{...n,forwardedRef:a})});function wr({children:e,fallback:n,onError:a}){const{t:s}=rr(),[o,l]=i.useState(0),c=r.jsx("div",{"data-testid":A.errorBoundary.root,children:r.jsx(N,{title:s(j.errorBoundary.title),message:s(j.errorBoundary.message),actions:r.jsx(ar,{"data-testid":A.errorBoundary.retryButton,onClick:()=>l(y=>y+1),children:s(j.errorBoundary.retry)})})});return r.jsx(fr,{resetKeys:[],onError:a,fallback:n!==void 0?n:c,children:e},o)}export{wr as AppErrorBoundary};
