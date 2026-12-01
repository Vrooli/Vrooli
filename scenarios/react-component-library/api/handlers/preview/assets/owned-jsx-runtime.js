// The JSX runtime the preview bundler gives the subject asset's own source
// (see internal/preview/bundler.go). What that source creates is recorded so the
// fixture checks can tell the component from whatever a story wrapped around
// it, with no test id on the component and nothing a story can forge:
//   - a host element it creates is marked data-rcl-owned;
//   - the props object of a component element it creates (including a fragment)
//     is added to window.__rclOwnedProps, so what a delegating component renders
//     (Heading rendering Text) is still found through its React fiber.
// Elements the story or another asset creates are never recorded.
import * as runtime from "react/jsx-runtime";

const registry = (globalThis.__rclOwnedProps ||= new WeakSet());
const own = (type, props) => (typeof type === "string" ? { ...props, "data-rcl-owned": "" } : props);
const record = (type, element) => {
  if (typeof type !== "string" && element && element.props) registry.add(element.props);
  return element;
};

export const Fragment = runtime.Fragment;
export const jsx = (type, props, key) => record(type, runtime.jsx(type, own(type, props), key));
export const jsxs = (type, props, key) => record(type, runtime.jsxs(type, own(type, props), key));
export const jsxDEV = (type, props, ...rest) => record(type, (runtime.jsxDEV || runtime.jsx)(type, own(type, props), ...rest));
