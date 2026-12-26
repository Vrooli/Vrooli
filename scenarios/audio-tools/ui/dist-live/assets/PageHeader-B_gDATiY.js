import{a6 as h,j as e,a7 as m}from"./main-BADpHxXS.js";const x=`
[data-rcl-page-header] { display: grid; box-sizing: border-box; grid-template-columns: minmax(0, 1fr) auto; align-items: start; gap: var(--space-sm); min-inline-size: min(12rem, 100%); container: rcl-page-header / inline-size; padding-block: var(--space-2xs) var(--space-sm); border-block-end: var(--border-hairline) solid var(--color-border); }
[data-rcl-page-header][data-density="compact"] { padding-block: 0 var(--space-2xs); border-block-end: 0; }
[data-rcl-page-header-lead] { display: flex; grid-column: 1; min-inline-size: 0; gap: var(--space-xs); align-items: flex-start; }
[data-rcl-page-header-leading] { display: grid; flex: none; place-items: center; }
[data-rcl-page-header-copy] { display: grid; grid-template-columns: minmax(0, 1fr); min-inline-size: 0; gap: var(--space-3xs); }
[data-rcl-page-header-eyebrow] { color: var(--color-muted-foreground); font: var(--text-caption); letter-spacing: 0.06em; text-transform: uppercase; }
[data-rcl-page-header-eyebrow] a { color: var(--color-primary); text-decoration: none; }
[data-rcl-page-header-title] { margin: 0; color: var(--color-foreground); font: var(--text-title); letter-spacing: -0.015em; overflow-wrap: break-word; text-wrap: balance; }
[data-rcl-page-header][data-level="2"] [data-rcl-page-header-title] { font: var(--text-heading); letter-spacing: -0.01em; }
[data-rcl-page-header-description] { max-inline-size: 64ch; margin: 0; color: var(--color-muted-foreground); font: var(--text-body-sm); }
[data-rcl-page-header-actions] { display: flex; grid-column: 2; grid-row: 1; min-inline-size: 0; max-inline-size: 100%; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: var(--space-2xs); }
[data-rcl-page-header-actions] > button, [data-rcl-page-header-actions] > a { min-inline-size: 0; max-inline-size: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
@container rcl-page-header (max-width: 47.999rem) { [data-rcl-page-header-lead], [data-rcl-page-header-actions] { grid-column: 1 / -1; } [data-rcl-page-header-actions] { grid-row: auto; inline-size: 100%; justify-content: flex-start; } }
@media (forced-colors: active) { [data-rcl-page-header] { border-block-end-color: CanvasText; } }
`,u=h(function({title:l,eyebrow:a,description:r,leading:d,actions:t,level:i=1,density:n="comfortable",testId:c="navigation.page-header",titleTestId:o,headingId:s,className:p}){const g=i===1?"h1":"h2";return e.jsxs(e.Fragment,{children:[e.jsx(m,{libraryId:"react-component-library:PageHeader",version:"2.0.5",css:x}),e.jsxs("header",{"data-rcl-page-header":"","data-level":i,"data-density":n,"data-testid":c,className:p,children:[e.jsxs("div",{"data-rcl-page-header-lead":"",children:[d?e.jsx("div",{"data-rcl-page-header-leading":"",children:d}):null,e.jsxs("div",{"data-rcl-page-header-copy":"",children:[a?e.jsx("div",{"data-rcl-page-header-eyebrow":"",children:a}):null,e.jsx(g,{"data-rcl-page-header-title":"","data-testid":o,id:s,children:l}),r?e.jsx("p",{"data-rcl-page-header-description":"",children:r}):null]})]}),t?e.jsx("div",{"data-rcl-page-header-actions":"",children:t}):null]})]})});export{u as P};
