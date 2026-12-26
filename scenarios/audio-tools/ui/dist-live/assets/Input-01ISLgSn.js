var C=s=>{throw TypeError(s)};var O=(s,t,e)=>t.has(s)||C("Cannot "+e);var o=(s,t,e)=>(O(s,t,"read from private field"),e?e.call(s):t.get(s)),g=(s,t,e)=>t.has(s)?C("Cannot add the same private member more than once"):t instanceof WeakSet?t.add(s):t.set(s,e),x=(s,t,e,r)=>(O(s,t,"write to private field"),r?r.call(s,e):t.set(s,e),e),w=(s,t,e)=>(O(s,t,"access private method"),e);import{au as T,av as z,aw as R,ax as K,ay as I,a as U,r as b,az as A,aA as N,ak as j,j as L,aB as V}from"./main-BADpHxXS.js";import{r as q,S as D,m as _,a as $}from"./Button-DkClYbKU.js";var f,v,i,l,d,S,E,k,B=(k=class extends T{constructor(t,e){super();g(this,d);g(this,f);g(this,v);g(this,i);g(this,l);x(this,f,t),this.setOptions(e),this.bindMethods(),w(this,d,S).call(this)}bindMethods(){this.mutate=this.mutate.bind(this),this.reset=this.reset.bind(this)}setOptions(t){var r;const e=this.options;this.options=o(this,f).defaultMutationOptions(t),z(this.options,e)||o(this,f).getMutationCache().notify({type:"observerOptionsUpdated",mutation:o(this,i),observer:this}),e!=null&&e.mutationKey&&this.options.mutationKey&&R(e.mutationKey)!==R(this.options.mutationKey)?this.reset():((r=o(this,i))==null?void 0:r.state.status)==="pending"&&o(this,i).setOptions(this.options)}onUnsubscribe(){var t;this.hasListeners()||(t=o(this,i))==null||t.removeObserver(this)}onMutationUpdate(t){w(this,d,S).call(this),w(this,d,E).call(this,t)}getCurrentResult(){return o(this,v)}reset(){var t;(t=o(this,i))==null||t.removeObserver(this),x(this,i,void 0),w(this,d,S).call(this),w(this,d,E).call(this)}mutate(t,e){var r;return x(this,l,e),(r=o(this,i))==null||r.removeObserver(this),x(this,i,o(this,f).getMutationCache().build(o(this,f),this.options)),o(this,i).addObserver(this),o(this,i).execute(t)}},f=new WeakMap,v=new WeakMap,i=new WeakMap,l=new WeakMap,d=new WeakSet,S=function(){var e;const t=((e=o(this,i))==null?void 0:e.state)??K();x(this,v,{...t,isPending:t.status==="pending",isSuccess:t.status==="success",isError:t.status==="error",isIdle:t.status==="idle",mutate:this.mutate,reset:this.reset})},E=function(t){I.batch(()=>{var e,r,a,n,u,c,h,m;if(o(this,l)&&this.hasListeners()){const p=o(this,v).variables,y=o(this,v).context;(t==null?void 0:t.type)==="success"?((r=(e=o(this,l)).onSuccess)==null||r.call(e,t.data,p,y),(n=(a=o(this,l)).onSettled)==null||n.call(a,t.data,null,p,y)):(t==null?void 0:t.type)==="error"&&((c=(u=o(this,l)).onError)==null||c.call(u,t.error,p,y),(m=(h=o(this,l)).onSettled)==null||m.call(h,void 0,t.error,p,y))}this.listeners.forEach(p=>{p(o(this,v))})})},k);function X(s,t){const e=U(),[r]=b.useState(()=>new B(e,s));b.useEffect(()=>{r.setOptions(s)},[r,s]);const a=b.useSyncExternalStore(b.useCallback(u=>r.subscribe(I.batchCalls(u)),[r]),()=>r.getCurrentResult(),()=>r.getCurrentResult()),n=b.useCallback((u,c)=>{r.mutate(u,c).catch(A)},[r]);if(a.error&&N(r.options.throwOnError,[a.error]))throw a.error;return{...a,mutate:n,mutateAsync:a.mutate}}function F(s){return typeof s=="function"}function H({value:s,defaultValue:t,onChange:e}){const[r,a]=b.useState(t),n=s!==void 0,u=n?s:r,c=b.useCallback(h=>{const m=F(h)?h(u):h;n||a(m),e==null||e(m)},[n,u,e]);return[u,c]}const P=`
[data-rcl-input] {
  box-sizing: border-box;
  width: 100%;
  min-height: var(--tap-target-min);
  border: var(--border-hairline) solid var(--color-border);
  border-radius: var(--radius-control);
  background: var(--color-field);
  box-shadow: var(--elev-raised);
  color: ${D.foreground};
  padding-inline: var(--space-sm);
  font: inherit;
  transition: ${_(["border-color","box-shadow","background"])};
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
`,Q=q($.raised),Y=b.forwardRef(function({className:t,type:e,value:r,defaultValue:a,onChange:n,"data-testid":u,...c},h){j("react-component-library:Input","1.3.8",P);const[m,p]=H({value:r,defaultValue:a??""}),y=M=>{p(M.currentTarget.value),n==null||n(M)};return L.jsx("input",{ref:h,type:e,value:m,"data-testid":u??"forms.input","data-rcl-input":"true",className:V(Q,t),onChange:y,...c})});export{Y as I,X as u};
