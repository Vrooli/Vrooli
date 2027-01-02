/** Static source invariants for the scenario UI fleet. Runtime rendering is out of scope. */
import { createHash } from "node:crypto";
import { readFile, readdir } from "node:fs/promises";
import { extname, join, relative } from "node:path";
import ts from "typescript";

const SOURCE = new Set([".ts", ".tsx", ".js", ".jsx"]);
const INTERACTIVE = new Set(["button", "input", "select", "textarea", "a"]);
const EVENT = /^on(?:Click|DoubleClick|Mouse|Pointer|Key|Touch|Submit|Change|Input|Focus|Blur|Drag|Drop)/i;

async function filesUnder(root) {
  let entries;
  try { entries = await readdir(root, { withFileTypes: true }); } catch (error) { if (error.code === "ENOENT") return []; throw error; }
  const files = [];
  for (const entry of entries) {
    if (["node_modules", "dist", ".git", "__tests__", "test", "tests", "test-utils"].includes(entry.name)) continue;
    const path = join(root, entry.name);
    if (entry.isDirectory()) files.push(...await filesUnder(path));
    else if (SOURCE.has(extname(entry.name)) && !/\.(?:test|spec|stories)\./i.test(entry.name)) files.push(path);
  }
  return files.sort();
}

const stringValue = (node) => node && (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) ? node.text : null;
const jsxName = (name) => ts.isIdentifier(name) ? name.text : ts.isPropertyAccessExpression(name) ? `${jsxName(name.expression)}.${name.name.text}` : null;
const staticPath = (value) => value?.replace(/\*$/, "").replace(/\/:\w+\??/g, "/:param").replace(/\/{2,}/g, "/").replace(/\/$/, "") || "/";

function isRouteDefinition(node) {
  for (let parent = node.parent; parent; parent = parent.parent) {
    if (ts.isCallExpression(parent) && ts.isIdentifier(parent.expression) && ["createBrowserRouter", "createHashRouter", "useRoutes"].includes(parent.expression.text)) return true;
    if (ts.isVariableDeclaration(parent) && ts.isIdentifier(parent.name) && /^(?:route|routes|routeConfig|routeObjects)$/i.test(parent.name.text)) return true;
    if (ts.isSourceFile(parent)) return false;
  }
  return false;
}

/**
 * A `path` property is a route definition when its object looks like a React
 * Router route (it carries an element/lazy/children/index and friends), or when
 * it sits directly in a router call / conventionally-named route array. This is
 * structural rather than name-bound so route tables assigned to a helper array
 * (`pages`, a `makeRoutes()` result, …) are still recognised.
 */
function isRouteObject(node, sf) {
  const object = node.parent;
  if (ts.isObjectLiteralExpression(object)) {
    const keys = new Set(object.properties.filter((prop) => ts.isPropertyAssignment(prop)).map((prop) => prop.name.getText(sf)));
    if (["element", "lazy", "Component", "component", "children", "index", "errorElement", "loader", "action", "handle"].some((key) => keys.has(key))) return true;
  }
  return isRouteDefinition(node);
}

function analyzeSource(file, source) {
  const sf = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true, file.endsWith(".tsx") || file.endsWith(".jsx") ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
  const rclBindings = new Set();
  for (const statement of sf.statements) {
    const specifier = ts.isImportDeclaration(statement) ? stringValue(statement.moduleSpecifier) : null;
    if (!specifier || (specifier !== "@vrooli/react-component-library" && !specifier.startsWith("@vrooli/react-component-library/"))) continue;
    const named = statement.importClause?.namedBindings;
    if (named && ts.isNamedImports(named)) for (const spec of named.elements) rclBindings.add(spec.name.text);
    if (named && ts.isNamespaceImport(named)) rclBindings.add(named.name.text);
    if (statement.importClause?.name) rclBindings.add(statement.importClause.name.text);
  }
  const routes = [], nav = [], controls = [], links = [];
  const visit = (node) => {
    if (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) {
      const name = jsxName(node.tagName);
      const attrs = node.attributes.properties.filter(ts.isJsxAttribute);
      const pathAttr = attrs.find((attr) => attr.name.getText(sf) === "path");
      if (name === "Route" && pathAttr) {
        const path = stringValue(pathAttr.initializer);
        if (path !== null) routes.push(path);
      }
      // In-app navigation targets: <Link to>, <NavLink to>, <Navigate to>.
      const toAttr = attrs.find((attr) => attr.name.getText(sf) === "to");
      if (toAttr) {
        const to = stringValue(toAttr.initializer);
        if (to !== null) links.push(to);
      }
      const isRcl = name && (rclBindings.has(name) || rclBindings.has(name.split(".")[0]));
      const hasEvent = attrs.some((attr) => EVENT.test(attr.name.getText(sf)));
      const isNativeInteractive = name && INTERACTIVE.has(name.toLowerCase()) && (name.toLowerCase() !== "a" || attrs.some((attr) => attr.name.getText(sf) === "href"));
      if ((isNativeInteractive || hasEvent) && !isRcl) controls.push({ name, line: sf.getLineAndCharacterOfPosition(node.getStart(sf)).line + 1 });
    }
    if (ts.isCallExpression(node) && ts.isIdentifier(node.expression) && node.expression.text === "navigate") {
      const to = stringValue(node.arguments[0]);
      if (to !== null) links.push(to);
    }
    if (ts.isPropertyAssignment(node) && ["path", "to", "href"].includes(node.name.getText(sf))) {
      const value = stringValue(node.initializer);
      if (value !== null) {
        const rel = file.replaceAll("\\", "/");
        if (/(?:nav|navigation)/i.test(rel)) nav.push(value);
        else if (node.name.getText(sf) === "path" && isRouteObject(node, sf)) routes.push(value);
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(sf);
  return { routes, nav, controls, links };
}

const linkPath = (value) => value.split("#")[0].split("?")[0].replace(/\/{2,}/g, "/").replace(/(.)\/$/, "$1") || "/";
const segment = (value) => linkPath(value).split("/").filter(Boolean);

/** Whether an internal `link` path resolves to one of a scenario's `route` paths. */
function linkResolves(link, routes) {
  if (!link.startsWith("/")) return true; // relative, external, mailto:, etc. are out of scope
  const target = segment(link);
  return routes.some((route) => {
    const candidate = segment(route);
    if (candidate.length !== target.length) return false;
    return candidate.every((part, index) => part.startsWith(":") || part === "*" || part === target[index]);
  });
}

/**
 * Whether a route is reachable from the navigation data. A route matches a nav
 * entry directly, or descends from one (so a nav `/apps` section covers its
 * `/apps/:scenario` detail route without a second nav entry). `/` only covers
 * itself.
 */
function navCovers(route, navPaths) {
  const target = segment(route);
  return navPaths.some((nav) => {
    const base = segment(nav);
    if (base.length === 0) return target.length === 0;
    if (base.length > target.length) return false;
    return base.every((part, index) => part.startsWith(":") || part === target[index]);
  });
}

function matchesException(rule, scenario, path, selector, registry) {
  return registry.exceptions.some((entry) => entry.rule === rule && entry.scenario === scenario && entry.path === path && entry.selector === selector && entry.id && entry.reason);
}

export async function checkFleetSourceInvariants(scenariosRoot, registry) {
  const findings = [], byScenario = [];
  const entries = (await readdir(scenariosRoot, { withFileTypes: true })).filter((entry) => entry.isDirectory() && !entry.name.startsWith("."));
  const duplicates = new Map();
  for (const entry of entries) {
    const src = join(scenariosRoot, entry.name, "ui", "src");
    const files = await filesUnder(src);
    if (!files.length) continue;
    const parsed = [];
    for (const file of files) {
      const content = await readFile(file);
      const path = relative(scenariosRoot, file).split("\\").join("/");
      const hash = createHash("sha256").update(content).digest("hex");
      const identical = duplicates.get(hash) ?? [];
      identical.push(path); duplicates.set(hash, identical);
      parsed.push({ path, ...analyzeSource(file, content.toString("utf8")) });
    }
    const routes = parsed.flatMap((file) => file.routes.map((route) => ({ route: staticPath(route), path: file.path })));
    const navPaths = parsed.flatMap((file) => file.nav.map(staticPath));
    byScenario.push({ scenario: entry.name, parsed, routes, navPaths });
  }
  for (const [hash, paths] of duplicates) if (paths.length > 1) {
    for (const path of paths.slice(1)) if (!matchesException("duplicate-source", path.split("/")[1], path, hash, registry)) findings.push({ rule: "duplicate-source", path, selector: hash, message: `byte-identical UI source also exists at ${paths[0]}; add a named exception id only if intentional` });
  }
  for (const { scenario, parsed, routes, navPaths } of byScenario) {
    for (const { route, path } of routes) if (!navCovers(route, navPaths) && !matchesException("unreachable-route", scenario, path, route, registry)) findings.push({ rule: "unreachable-route", scenario, path, selector: route, message: `route ${route} is absent from navigation data for ${scenario}` });
    // Only judge links when the scenario exposes at least one static route;
    // otherwise the route set is incomplete and every link would look dead.
    const routePaths = routes.map((entry) => entry.route);
    if (routePaths.length) for (const file of parsed) for (const link of file.links) {
      if (linkResolves(link, routePaths)) continue;
      const selector = linkPath(link);
      if (!matchesException("dead-link", scenario, file.path, selector, registry)) findings.push({ rule: "dead-link", scenario, path: file.path, selector, message: `link ${selector} does not resolve to any route in ${scenario}; fix the target or add a named exception id` });
    }
    for (const file of parsed) for (const control of file.controls) {
      const selector = `${control.name}:${control.line}`;
      if (!matchesException("non-rcl-control", scenario, file.path, selector, registry)) findings.push({ rule: "non-rcl-control", scenario, path: file.path, selector, message: `${control.name} at line ${control.line} is interactive but is not imported from RCL; use an RCL control or document exception id` });
    }
  }
  return {
    schema: "rcl-fleet-source-invariants/v1",
    passed: findings.length === 0,
    findings,
    exceptions: registry.exceptions.map(({ id, rule, scenario, path, selector }) => ({ id, rule, scenario, path, selector })),
  };
}
