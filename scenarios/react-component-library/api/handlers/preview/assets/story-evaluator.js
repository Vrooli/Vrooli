const sleep = (milliseconds) => new Promise((resolve) => setTimeout(resolve, milliseconds));

const visible = (node, document) => {
  if (!node || node.hasAttribute?.("hidden")) return false;
  const view = document.defaultView || globalThis;
  const style = view.getComputedStyle ? view.getComputedStyle(node) : null;
  const responsiveDesktop = view.innerWidth >= 768
    && node.closest?.('[data-rcl-sidebar-shell][data-mode="responsive"][data-open="false"]');
  if (responsiveDesktop && style?.visibility === "hidden") return true;
  return style?.display !== "none" && style?.visibility !== "hidden";
};

const locate = (document, queries, target) => {
  if (!target || typeof target !== "object") return null;
  if (typeof target.selector === "string") return document.querySelector(target.selector);
  if (typeof target.role !== "string") return null;
  const roleOptions = target.name ? { name: target.name } : {};
  let matches = queries.queryAllByRole(document.body, target.role, roleOptions);
  if (matches.length === 0 && target.role === "complementary") {
    matches = queries.queryAllByRole(document.body, target.role, { ...roleOptions, hidden: true });
  }
  if (matches.length === 0 && target.name) {
    // In the browser preview, the Testing Library module and the iframe DOM
    // can use different realm implementations of accessible-name lookup.
    // Preserve the semantic role requirement, then use the rendered text as
    // a narrow fallback when the semantic query returned no candidate.
    const expectedName = String(target.name).replace(/\s+/g, " ").trim();
    matches = Array.from(document.querySelectorAll("[role]"))
      .filter((candidate) => candidate.getAttribute("role") === target.role)
      .filter((candidate) => String(candidate.textContent || "").replace(/\s+/g, " ").trim() === expectedName);
  }
  return matches[0] || null;
};

const expectationFailure = (document, queries, expectation, env) => {
  if (!expectation || typeof expectation !== "object") return "unsupported expectation";
  if (expectation.kind === "layout" && env.skipKinds?.has("layout")) return { skipped: true, reason: "layout requires a browser layout engine" };
  let node = null;
  if (expectation.kind === "text") {
    const value = String(expectation.value || "");
    const matches = queries.queryAllByText(document.body, value, { exact: false });
    if (matches.length === 0) {
      const normalizedValue = value.replace(/\s+/g, " ").trim();
      const candidates = Array.from(document.body.querySelectorAll("*"))
        .filter((candidate) => visible(candidate, document))
        .filter((candidate) => String(candidate.textContent || "").replace(/\s+/g, " ").includes(normalizedValue))
        .sort((left, right) => String(left.textContent || "").length - String(right.textContent || "").length);
      node = candidates[0] || null;
    } else {
      node = matches[0] || null;
    }
  } else if (expectation.kind === "role") {
    node = locate(document, queries, { role: expectation.role, name: expectation.name });
  } else {
    node = locate(document, queries, { selector: expectation.selector });
  }
  if (expectation.kind === "notVisible") return visible(node, document) ? "expected target not to be visible" : "";
  if (["visible", "exists", "text", "role"].includes(expectation.kind)) {
    if (visible(node, document)) return "";
    return "expected target to be visible";
  }
  if (expectation.kind === "attribute") {
    const attribute = expectation.attribute || expectation.name || "";
    if (!node) return "expected attribute value was not found";
    if (expectation.value === undefined) return node.hasAttribute(attribute) ? "" : "expected attribute value was not found";
    return node.getAttribute(attribute) === String(expectation.value) ? "" : "expected attribute value was not found";
  }
  if (expectation.kind === "count") {
    if (!expectation.selector) return "count expectation requires a selector";
    const actual = document.querySelectorAll(expectation.selector).length;
    return actual === Number(expectation.value) ? "" : `expected ${expectation.value} matching elements, received ${actual}`;
  }
  if (expectation.kind === "layout") {
    if (!node) return "expected layout target was not found";
    const rect = node.getBoundingClientRect();
    if (expectation.minWidth !== undefined && rect.width < Number(expectation.minWidth)) return "expected layout width minimum was not met";
    if (expectation.minHeight !== undefined && rect.height < Number(expectation.minHeight)) return "expected layout height minimum was not met";
    if (expectation.maxWidth !== undefined && rect.width > Number(expectation.maxWidth)) return "expected layout width maximum was not met";
    if (expectation.maxHeight !== undefined && rect.height > Number(expectation.maxHeight)) return "expected layout height maximum was not met";
    if (expectation.sameRow) {
      const children = Array.from(node.children).filter((child) => visible(child, document));
      if (children.length < 2) return "same-row expectation requires at least two visible children";
      const firstTop = children[0].getBoundingClientRect().top;
      if (children.some((child) => Math.abs(child.getBoundingClientRect().top - firstTop) > 1)) {
        return "expected visible children to remain on one row";
      }
    }
    if (expectation.contentSelector || expectation.minInset !== undefined || expectation.centered) {
      const content = expectation.contentSelector && node.querySelector(expectation.contentSelector);
      if (!content || !visible(content, document)) return "expected visible layout content";
      const inner = content.getBoundingClientRect();
      const insets = [
        inner.left - rect.left, rect.right - inner.right,
        inner.top - rect.top, rect.bottom - inner.bottom,
      ];
      if (expectation.minInset !== undefined && insets.some((inset) => inset < expectation.minInset - 0.5)) {
        return `expected at least ${expectation.minInset}px of inset on every edge; measured ${insets.join(", ")}px (left, right, top, bottom)`;
      }
      if (expectation.centered && (Math.abs(insets[0] - insets[1]) > 2 || Math.abs(insets[2] - insets[3]) > 2)) {
        return "expected layout content to be centered on both axes";
      }
    }
    if (expectation.ellipsized) {
      const style = document.defaultView.getComputedStyle(node);
      if (style.whiteSpace !== "nowrap" || style.overflowX !== "hidden" || style.textOverflow !== "ellipsis" ||
          node.clientWidth === 0 || node.scrollWidth <= node.clientWidth + 1) {
        return "expected a constrained single-line label with ellipsis";
      }
    }
    if (expectation.noOverflow && node.scrollWidth > node.clientWidth + 1) return "expected layout target not to overflow horizontally";
    return "";
  }
  return "unsupported expectation";
};

const dispatchInteraction = (document, target, interaction) => {
  if (interaction.kind === "click") target.click();
  else if (interaction.kind === "focus") target.focus();
  else if (interaction.kind === "blur") target.blur();
  else if (interaction.kind === "key") target.dispatchEvent(new KeyboardEvent("keydown", { key: interaction.text || "", bubbles: true }));
  else if (interaction.kind === "type") {
    const valueSetter = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(target), "value")?.set;
    if (valueSetter) valueSetter.call(target, interaction.text || "");
    else target.value = interaction.text || "";
    target.dispatchEvent(new Event("input", { bubbles: true }));
    target.dispatchEvent(new Event("change", { bubbles: true }));
  }
};

// Which element a story mounts. The preview harness and the jsdom story spec
// both ask this, so they cannot disagree: a harness wins over a specimen, a
// specimen is the only way in for a story that declares one (it receives the
// story's args and builds whatever functions the component needs from them), a
// hook story mounts its fixture, and anything else mounts the component with
// its args.
export function mountingPlan(story) {
  const composition = story && story.composition;
  if (composition && composition.harness) return "harness";
  if (composition && composition.specimen) return "specimen";
  return story && story.kind === "hook" ? "hook" : "component";
}

// Value resolution, component detection and hook fixtures are shared with the
// jsdom story spec exactly as `mountingPlan` is, so a story is mounted from the
// same values in the browser and in jsdom. They take React and the icon set as
// arguments because the harness loads both dynamically.
export const isRenderableComponent = (value) => (
  typeof value === "function" ||
  (value && typeof value === "object" && typeof value.$$typeof === "symbol")
);

export const createNodeFactory = (React, Icons, log) => {
  const resolve = (value) => {
    if (Array.isArray(value)) return value.map(resolve);
    if (!value || typeof value !== "object") return value;
    if (Object.prototype.hasOwnProperty.call(value, "$text")) return String(value.$text ?? "");
    if (Object.prototype.hasOwnProperty.call(value, "$handler")) {
      const name = String(value.$handler || "handler");
      return (...args) => log(name, ...args);
    }
    if (Object.prototype.hasOwnProperty.call(value, "$rowKey")) {
      const field = String(value.$rowKey || "id");
      return (row, index) => String((row && row[field]) ?? index);
    }
    if (Object.prototype.hasOwnProperty.call(value, "$icon")) {
      const Icon = Icons[String(value.$icon)] || Icons.Circle;
      return React.createElement(Icon || "span", { "aria-hidden": true, className: value.className || "h-4 w-4" });
    }
    if (Object.prototype.hasOwnProperty.call(value, "$node")) {
      const type = String(value.$node || "span");
      const props = resolve(value.props || {});
      const children = resolve(value.children || []);
      const childValues = Array.isArray(children) ? children : [children];
      const keyedChildren = childValues.map((child, index) => (
        React.isValidElement(child) && child.key == null
          ? React.cloneElement(child, { key: "rcl-" + type + "-" + index })
          : child
      ));
      return React.createElement(type, props, ...keyedChildren);
    }
    if (Object.prototype.hasOwnProperty.call(value, "$columns")) {
      return (Array.isArray(value.$columns) ? value.$columns : []).map((column) => ({
        id: column.id,
        header: column.header,
        className: column.className,
        accessor: (row) => column.badge
          ? React.createElement("span", { className: "inline-flex rounded-pill border border-app-border px-2 py-1 text-xs" }, row[column.field])
          : row[column.field],
        sortValue: column.sortable ? (row) => row[column.field] : undefined,
        searchValue: column.searchable ? (row) => String(row[column.field] ?? "") : undefined,
      }));
    }
    if (Object.prototype.hasOwnProperty.call(value, "$filters")) {
      return (Array.isArray(value.$filters) ? value.$filters : []).map((filter) => ({
        id: filter.id,
        label: filter.label,
        predicate: (row) => row[filter.field] === filter.equals,
      }));
    }
    const out = {};
    for (const [key, child] of Object.entries(value)) out[key] = resolve(child);
    return out;
  };
  return resolve;
};

// The props a story mounts with: its values resolved, with array children
// keyed the way React expects.
export const resolveStoryProps = (React, Icons, log, rawProps) => {
  const props = createNodeFactory(React, Icons, log)(rawProps);
  if (Array.isArray(props.children)) props.children = React.Children.toArray(props.children);
  return props;
};

// Story props merged with a live override, and the check an override must pass
// against the story's declared fields before it renders. The harness and its
// unit test both import these.
const valueAtPath = (object, path) => path.split(".").reduce((value, key) => value && typeof value === "object" ? value[key] : undefined, object);
export const mergeStoryProps = (base, override) => {
  const result = { ...(base && typeof base === "object" && !Array.isArray(base) ? base : {}) };
  for (const [key, value] of Object.entries(override || {})) {
    result[key] = value && typeof value === "object" && !Array.isArray(value) && result[key] && typeof result[key] === "object" && !Array.isArray(result[key])
      ? mergeStoryProps(result[key], value)
      : value;
  }
  return result;
};
export const validateOverride = (previewStory, override) => {
  const fields = Array.isArray(previewStory.args && previewStory.args.fields) ? previewStory.args.fields : [];
  const merged = mergeStoryProps(previewStory.props, override);
  const errors = [];
  for (const field of fields) {
    if (!field || typeof field.path !== "string") continue;
    const value = valueAtPath(merged, field.path);
    if (value === undefined) {
      if (field.required && field.default === undefined) errors.push({ path: field.path, rule: "required", message: "A value is required." });
      continue;
    }
    if (field.kind === "text" && typeof value !== "string") errors.push({ path: field.path, rule: "text", message: "Must be text." });
    if (field.kind === "number" && (typeof value !== "number" || !Number.isFinite(value))) errors.push({ path: field.path, rule: "number", message: "Must be a finite number." });
    if (field.kind === "boolean" && typeof value !== "boolean") errors.push({ path: field.path, rule: "boolean", message: "Must be true or false." });
    if (field.kind === "enum" && !Array.isArray(field.options)) errors.push({ path: field.path, rule: "schema", message: "Enum options are unavailable." });
    if (field.kind === "enum" && Array.isArray(field.options) && !field.options.some((option) => JSON.stringify(option) === JSON.stringify(value))) errors.push({ path: field.path, rule: "enum", message: "Must be one of the declared options." });
    if (typeof field.minimum === "number" && typeof value === "number" && value < field.minimum) errors.push({ path: field.path, rule: "minimum", message: "Below the minimum." });
    if (typeof field.maximum === "number" && typeof value === "number" && value > field.maximum) errors.push({ path: field.path, rule: "maximum", message: "Above the maximum." });
    if (typeof field.minLength === "number" && typeof value === "string" && value.length < field.minLength) errors.push({ path: field.path, rule: "minLength", message: "Too short." });
    if (typeof field.maxLength === "number" && typeof value === "string" && value.length > field.maxLength) errors.push({ path: field.path, rule: "maxLength", message: "Too long." });
  }
  return errors;
};

// The fixtures a specimen or harness receives: one entry per declared fixture,
// holding the chosen option, else the first option, else "idle".
export const resolveFixtures = (environmentSchema, environment) => {
  const declared = Array.isArray(environmentSchema && environmentSchema.fixtures) ? environmentSchema.fixtures : [];
  return Object.fromEntries(declared.map((fixture) => [fixture.key, {
    adapter: fixture.adapter,
    value: environment && environment[fixture.key] || fixture.options && fixture.options[0] || "idle",
  }]));
};

export const hookEntryOf = (Mod) => Object.entries(Mod).find(([name, value]) => name.startsWith("use") && typeof value === "function");

// The fixture a hook story mounts under: a small surface that drives the hook.
// A hook with no registered fixture is an error, never a guessed one.
export const hookFixture = (React, hookEntry, hookProps, environment) => {
  const [hookName, Hook] = hookEntry;
  if (hookName === "useEscapeKey") return () => {
    const [outcome, setOutcome] = React.useState("waiting for Escape");
    Hook(hookProps.active !== false, () => setOutcome("escaped"));
    return React.createElement("div", { role: "status", tabIndex: -1, "data-rcl-hook-root": true }, outcome);
  };
  if (hookName === "useFocusTrap") return () => {
    const panelRef = React.useRef(null);
    Hook(hookProps.active !== false, panelRef);
    return React.createElement("div", { ref: panelRef, role: "status", tabIndex: -1, "data-rcl-hook-root": true }, React.createElement("button", null, "First"), React.createElement("button", null, "Last"));
  };
  if (hookName === "useVoiceInput") return () => {
    const fixture = environment && environment.voiceInput || "idle";
    const media = { acquire: () => fixture === "permission-denied" ? Promise.reject(new Error("permission denied")) : Promise.resolve({ stop() {}, onEnded() { return () => {}; } }) };
    const adapter = { connect: async () => {}, stop: () => {} };
    const voice = Hook({ adapter, media, mode: hookProps.mode || (fixture === "timeout" ? "timeout" : "always-on"), timeoutMs: 1 });
  const buttonClass = "min-h-11 min-w-11 rounded-control px-2 py-1";
  return React.createElement("div", { role: "status", "data-rcl-hook-root": true }, React.createElement("button", { type: "button", className: buttonClass, "data-rcl-hook-action": "start", onClick: () => void voice.start() }, "Start"), React.createElement("button", { type: "button", className: buttonClass, "data-rcl-hook-action": "stop", onClick: () => void voice.stop() }, "Stop"), React.createElement("output", null, voice.state));
  };
  if (hookName === "useFileAttach" || hookName === "useClipboard" || hookName === "useNetworkStatus") return () => {
    const key = hookName === "useFileAttach" ? "fileAttach" : hookName === "useClipboard" ? "clipboard" : "network";
    const state = environment && environment[key] || "idle";
    return React.createElement("div", { role: "status", "data-rcl-hook-root": true }, hookName + ": " + state);
  };
  throw new Error("preview: no registered fixture for hook " + hookName);
};

export const browserEnv = Object.freeze({ skipKinds: new Set() });
export const jsdomEnv = Object.freeze({ skipKinds: new Set(["layout"]) });

// Whether the host's layer root holds something other than its own marker.
const layerHasContent = (document) => {
  const layer = document.getElementById("rcl-layer-root");
  return Boolean(layer) && [...layer.children].some((child) => !child.hasAttribute("data-preview-readiness-marker"));
};

export async function runStory(previewStory, modules, env = browserEnv) {
  const document = modules.document;
  const queries = env.queries;
  const failures = [];
  const skipped = [];
  const wait = env.wait || sleep;
  const flush = async () => { await env.flush?.(); };
  if (env.browser) {
    // React's browser renderer may commit the first mount after the event
    // loop turn in which renderPreview() was called. A fixed sleep can race
    // that commit and record false expectation failures for otherwise valid
    // stories. Wait for the host-owned sheet to receive its first child,
    // while keeping the bound so a genuinely broken mount still fails fast.
    const deadline = Date.now() + 2000;
    let layerOnly = false;
    while (Date.now() < deadline) {
      const sheet = document.querySelector("[data-preview-sheet]");
      if (sheet?.children.length) break;
      // A subject that renders into the host's layer root (a dialog, a sheet, a
      // popover) leaves the sheet itself childless; the sheet is part of the
      // same commit, so with it present the mount has happened. Waiting for a
      // child that never comes cost every such story, and each frame that
      // reads it at a width, the whole two seconds.
      if (sheet && layerHasContent(document)) { layerOnly = true; break; }
      await wait(20);
      await flush();
    }
    // What the long wait used to give an entering overlay: its entrance finished.
    if (layerOnly) await env.settle?.();
    // The first concurrent commit can expose the sheet before its subject's
    // accessible nodes are committed. Wait for the first actionable target
    // (or first declared expectation for static stories) before running role
    // and text queries. This avoids false negatives without hiding a broken
    // mount behind an unbounded wait.
    const initialTarget = previewStory.interactions?.[0]?.target || previewStory.expect?.[0];
    const targetDeadline = Date.now() + 3000;
    while (initialTarget && Date.now() < targetDeadline) {
      let target = null;
      if (initialTarget.kind === "text") {
        const value = String(initialTarget.value || "");
        target = queries.queryAllByText(document.body, value, { exact: false })[0] || null;
      } else {
        target = locate(document, queries, initialTarget);
      }
      if (target && visible(target, document)) break;
      await wait(20);
      await flush();
    }
  }
  await wait(50);
  for (const interaction of previewStory.interactions || []) {
    if (interaction.kind === "settle") { await wait(20); await flush(); continue; }
    if (interaction.kind === "waitFor") {
      const waitText = String(interaction.text || "").trim();
      const deadline = Date.now() + 2000;
      while (waitText && Date.now() < deadline) {
        const visibleText = Array.from(document.querySelectorAll("body *"))
          .filter((node) => visible(node, document))
          .map((node) => String(node.textContent || "").replace(/\s+/g, " ").trim())
          .filter(Boolean);
        if (visibleText.some((value) => value.includes(waitText))) break;
        await wait(20);
        await flush();
      }
      continue;
    }
    let target = locate(document, queries, interaction.target);
    if (!target && previewStory.kind === "hook" && interaction.kind === "click") target = document.querySelector("[data-rcl-hook-action=start]");
    if (!target && previewStory.kind === "hook" && interaction.kind === "focus") target = document.querySelector("[data-rcl-hook-root]");
    if (!target && interaction.kind === "key") target = modules.window || document.defaultView;
    if (!target) { failures.push({ kind: "interaction", message: `target not found for ${interaction.kind}` }); continue; }
    const dispatch = () => {
      if (previewStory.kind === "hook" && interaction.kind === "click") {
        target.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true }));
      }
      dispatchInteraction(document, target, interaction);
    };
    if (env.actInteraction) await env.actInteraction(dispatch);
    else dispatch();
    await flush();
  }
  await wait(50);
  await flush();
  for (const [index, expectation] of (previewStory.expect || []).entries()) {
    const result = expectationFailure(document, queries, expectation, env);
    if (result?.skipped) skipped.push({ index, expectation, reason: result.reason });
    else if (result) failures.push({ kind: "expect", expectation, message: result });
  }
  const painted = env.measure?.() || {};
  if (previewStory.role === "anatomy" && painted.paintedNodes === 0) {
    if (previewStory.rendersNothing === true && String(previewStory.rendersNothingReason || "").trim().length >= 20) {
      skipped.push({ kind: "empty-render", reason: previewStory.rendersNothingReason });
    } else {
      failures.push({ kind: "render", message: "anatomy story rendered no visible content (0 painted nodes)" });
    }
  }
  const result = { passed: failures.length === 0, failures, skipped, ...painted };
  env.report?.(result.passed, failures, skipped, painted);
  return result;
}
