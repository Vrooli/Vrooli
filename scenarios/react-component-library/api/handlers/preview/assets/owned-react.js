// `react` as the subject asset's own source sees it (see owned-jsx-runtime.js):
// the same module, except createElement records what it creates the way the
// owned JSX runtime does, for components written without JSX.
import * as React from "react";
import ReactDefault from "react";

export * from "react";

const registry = (globalThis.__rclOwnedProps ||= new WeakSet());

export const createElement = (type, props, ...children) => {
  const element = React.createElement(type, typeof type === "string" ? { ...props, "data-rcl-owned": "" } : props, ...children);
  if (typeof type !== "string" && element && element.props) registry.add(element.props);
  return element;
};

export default { ...ReactDefault, createElement };
