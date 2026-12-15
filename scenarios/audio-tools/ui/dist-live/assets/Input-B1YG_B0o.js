var C=s=>{throw TypeError(s)};var O=(s,t,e)=>t.has(s)||C("Cannot "+e);var i=(s,t,e)=>(O(s,t,"read from private field"),e?e.call(s):t.get(s)),w=(s,t,e)=>t.has(s)?C("Cannot add the same private member more than once"):t instanceof WeakSet?t.add(s):t.set(s,e),x=(s,t,e,r)=>(O(s,t,"write to private field"),r?r.call(s,e):t.set(s,e),e),S=(s,t,e)=>(O(s,t,"access private method"),e);import{ak as k,al as K,am as R,an as U,ao as T,d as z,r as b,ap as N,aq as j,ac as A,j as L,ar as V,as as q,at as D,ad as _,au as $}from"./main-JMaYW3bm.js";var m,f,a,l,c,g,E,I,F=(I=class extends k{constructor(t,e){super();w(this,c);w(this,m);w(this,f);w(this,a);w(this,l);x(this,m,t),this.setOptions(e),this.bindMethods(),S(this,c,g).call(this)}bindMethods(){this.mutate=this.mutate.bind(this),this.reset=this.reset.bind(this)}setOptions(t){var r;const e=this.options;this.options=i(this,m).defaultMutationOptions(t),K(this.options,e)||i(this,m).getMutationCache().notify({type:"observerOptionsUpdated",mutation:i(this,a),observer:this}),e!=null&&e.mutationKey&&this.options.mutationKey&&R(e.mutationKey)!==R(this.options.mutationKey)?this.reset():((r=i(this,a))==null?void 0:r.state.status)==="pending"&&i(this,a).setOptions(this.options)}onUnsubscribe(){var t;this.hasListeners()||(t=i(this,a))==null||t.removeObserver(this)}onMutationUpdate(t){S(this,c,g).call(this),S(this,c,E).call(this,t)}getCurrentResult(){return i(this,f)}reset(){var t;(t=i(this,a))==null||t.removeObserver(this),x(this,a,void 0),S(this,c,g).call(this),S(this,c,E).call(this)}mutate(t,e){var r;return x(this,l,e),(r=i(this,a))==null||r.removeObserver(this),x(this,a,i(this,m).getMutationCache().build(i(this,m),this.options)),i(this,a).addObserver(this),i(this,a).execute(t)}},m=new WeakMap,f=new WeakMap,a=new WeakMap,l=new WeakMap,c=new WeakSet,g=function(){var e;const t=((e=i(this,a))==null?void 0:e.state)??U();x(this,f,{...t,isPending:t.status==="pending",isSuccess:t.status==="success",isError:t.status==="error",isIdle:t.status==="idle",mutate:this.mutate,reset:this.reset})},E=function(t){T.batch(()=>{var e,r,o,n,u,d,h,v;if(i(this,l)&&this.hasListeners()){const p=i(this,f).variables,y=i(this,f).context;(t==null?void 0:t.type)==="success"?((r=(e=i(this,l)).onSuccess)==null||r.call(e,t.data,p,y),(n=(o=i(this,l)).onSettled)==null||n.call(o,t.data,null,p,y)):(t==null?void 0:t.type)==="error"&&((d=(u=i(this,l)).onError)==null||d.call(u,t.error,p,y),(v=(h=i(this,l)).onSettled)==null||v.call(h,void 0,t.error,p,y))}this.listeners.forEach(p=>{p(i(this,f))})})},I);function W(s,t){const e=z(),[r]=b.useState(()=>new F(e,s));b.useEffect(()=>{r.setOptions(s)},[r,s]);const o=b.useSyncExternalStore(b.useCallback(u=>r.subscribe(T.batchCalls(u)),[r]),()=>r.getCurrentResult(),()=>r.getCurrentResult()),n=b.useCallback((u,d)=>{r.mutate(u,d).catch(N)},[r]);if(o.error&&j(r.options.throwOnError,[o.error]))throw o.error;return{...o,mutate:n,mutateAsync:o.mutate}}function P(s){return typeof s=="function"}function Q({value:s,defaultValue:t,onChange:e}){const[r,o]=b.useState(t),n=s!==void 0,u=n?s:r,d=b.useCallback(h=>{const v=P(h)?h(u):h;n||o(v),e==null||e(v)},[n,u,e]);return[u,d]}const B=`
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
[data-rcl-input]:hover:not(:disabled) { border-color: var(--color-primary); }
[data-rcl-input]:focus-visible { border-color: var(--color-focus); outline: var(--border-strong) solid color-mix(in srgb, var(--color-focus) 30%, transparent); outline-offset: var(--space-3xs); }
[data-rcl-input]:disabled { cursor: not-allowed; opacity: var(--opacity-disabled); }
@media (prefers-reduced-motion: reduce) { [data-rcl-input] { transition: none; } }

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
`,G=q($.raised),X=b.forwardRef(function({className:t,type:e,value:r,defaultValue:o,onChange:n,"data-testid":u,...d},h){A("react-component-library:Input","1.3.7",B);const[v,p]=Q({value:r,defaultValue:o??""}),y=M=>{p(M.currentTarget.value),n==null||n(M)};return L.jsx("input",{ref:h,type:e,value:v,"data-testid":u??"forms.input","data-rcl-input":"true",className:V(G,t),onChange:y,...d})});export{X as I,W as u};
