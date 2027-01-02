// Extract a real TSX invocation for an isolated preview. Parse the consumer
// and optional fixture. The preview bundler resolves the implementation.
import ts from 'typescript'
import {relative, resolve, dirname} from 'node:path'
import {pathToFileURL} from 'node:url'

function parseConsumer(consumer) {
  const file = resolve(consumer)
  const program = ts.createProgram([file], {
    jsx: ts.JsxEmit.Preserve, noLib: true, noResolve: true, allowJs: true,
  })
  const source = program.getSourceFile(file)
  if (!source || program.getSyntacticDiagnostics(source).length) {
    throw Error('Cannot parse preview consumer ' + file)
  }
  const checker = program.getTypeChecker()
  const matches = []
  function visit(node) {
    if (ts.isJsxElement(node) || ts.isJsxSelfClosingElement(node)) {
      const open = ts.isJsxElement(node) ? node.openingElement : node
      const component = open.tagName.getText(source)
      if (ts.isIdentifier(open.tagName) && !/^[a-z]/.test(component)) {
        const line = source.getLineAndCharacterOfPosition(open.getStart(source)).line + 1
        matches.push({node, open, component, line})
      }
    }
    ts.forEachChild(node, visit)
  }
  visit(source)
  return {file, source, checker, matches}
}

function importedComponent(checker, open) {
  const binding = checker.getSymbolAtLocation(open.tagName)?.declarations?.[0]
  if (!binding || !(ts.isImportClause(binding) || ts.isImportSpecifier(binding))) return
  const declaration = ts.findAncestor(binding, ts.isImportDeclaration)
  const original = ts.isImportClause(binding) ? 'default' : (binding.propertyName ?? binding.name).text
  return {binding, original, origin: declaration.moduleSpecifier.text,
    typeOnly: declaration.importClause.isTypeOnly || binding.isTypeOnly}
}

// Follow references to their declarations, so a callback's local parameters
// and intermediate variables never become fixture requirements.
function callerBindings(checker, node, component) {
  const inputs = new Set()
  const imports = new Map()
  function visit(child) {
    if (ts.isIdentifier(child) && child.text !== component) {
      const symbol = ts.isShorthandPropertyAssignment(child.parent)
        ? checker.getShorthandAssignmentValueSymbol(child.parent)
        : checker.getSymbolAtLocation(child)
      const declaration = symbol?.valueDeclaration ?? symbol?.declarations?.[0]
      if (declaration && (declaration.pos < node.pos || declaration.end > node.end) &&
          !(ts.isPropertyAccessExpression(child.parent) && child.parent.name === child) &&
          !ts.isJsxAttribute(child.parent)) {
        if (ts.isImportSpecifier(declaration) || ts.isImportClause(declaration) || ts.isNamespaceImport(declaration)) {
          imports.set(child.text, declaration)
        } else {
          inputs.add(child.text)
        }
      }
    }
    ts.forEachChild(child, visit)
  }
  visit(node)
  return {inputs: [...inputs], imports}
}

function relativeImport(entry, file) {
  const path = relative(dirname(resolve(entry)), file).replaceAll('\\', '/')
  return path.startsWith('.') ? path : './' + path
}

function previewImport(binding, file, entry) {
  const declaration = ts.findAncestor(binding, ts.isImportDeclaration)
  const origin = declaration.moduleSpecifier.text
  const specifier = origin.startsWith('.') ? relativeImport(entry, resolve(dirname(file), origin)) : origin
  const name = ts.isImportClause(binding) ? binding.name.text
    : ts.isNamespaceImport(binding) ? binding.getText() : '{ ' + binding.getText() + ' }'
  const type = declaration.importClause.isTypeOnly ? 'type ' : ''
  const attributes = declaration.attributes ? ' ' + declaration.attributes.getText() : ''
  return 'import ' + type + name + ' from ' + JSON.stringify(specifier) + attributes
}

// The default inventory follows local components. Include package imports
// explicitly to inspect shared primitives and workspace packages.
export function listRegions(consumer, {all = false} = {}) {
  const {checker, matches} = parseConsumer(consumer)
  const groups = new Map()
  for (const {node, open, component, line} of matches) {
    const imported = importedComponent(checker, open)
    if (!imported || imported.typeOnly || (!all && !imported.origin.startsWith('.'))) continue
    const group = groups.get(component)
    if (group) {
      group.lines.push(line)
      // Multiple calls are ambiguous. Never suggest one call's bindings for another.
      delete group.inputs
      delete group.imports
    } else {
      const {inputs, imports} = callerBindings(checker, node, component)
      groups.set(component, {component, lines: [line], from: imported.origin,
        exported: imported.original, inputs, ...(imports.size && {imports: [...imports.keys()]})})
    }
  }
  return [...groups.values()]
}

export function componentRegion({consumer, component, entry, line, from, exported, required = [], enabled = [], bindings = {}}) {
  const parsed = parseConsumer(consumer)
  const {file, checker, source} = parsed
  const calls = parsed.matches.filter(match => match.component === component)
  const matches = line === undefined ? calls : calls.filter(match => match.line === line)
  if (matches.length !== 1) {
    const choices = calls.length ? '. Opening lines: ' + calls.map(call => call.line).join(', ') + '. Use --line=N for a unique opening line.' : ''
    throw Error('Expected one <' + component + '> in ' + file + ', found ' + matches.length + choices)
  }
  const {node, open} = matches[0]
  const imported = importedComponent(checker, open)
  if (!imported) throw Error(component + ' must reference an imported component')
  const {binding, origin, original, typeOnly} = imported
  if (typeOnly) throw Error(component + ' is a type-only import')
  if (exported && exported !== original) throw Error('Expected export ' + exported + ', found ' + original)
  if (from && from !== origin) throw Error('Expected ' + from + ', found ' + origin)
  const protectedKeys = new Set([...required, ...enabled, ...Object.keys(bindings)])
  const props = new Map()
  function checkBinding(key, value) {
    if (!Object.hasOwn(bindings, key)) return
    const expr = value && ts.isJsxExpression(value) && value.expression
    if (!expr || !ts.isIdentifier(expr) || expr.text !== bindings[key]) {
      throw Error('Expected ' + key + '={' + bindings[key] + '} on ' + component)
    }
  }
  for (const attr of open.attributes.properties) {
    if (ts.isJsxSpreadAttribute(attr)) {
      for (const key of protectedKeys) {
        if (props.has(key)) throw Error('Spread can override ' + key)
      }
      continue
    }
    const key = attr.name.getText(source)
    const value = attr.initializer
    if (protectedKeys.has(key)) {
      if (props.has(key)) throw Error('Duplicate prop ' + key)
      checkBinding(key, value)
      const expr = value && ts.isJsxExpression(value) ? value.expression : value
      if (enabled.includes(key) && value && expr?.kind !== ts.SyntaxKind.TrueKeyword) {
        throw Error('Expected literal true for ' + key)
      }
      if (expr?.kind === ts.SyntaxKind.NullKeyword || (expr && ts.isIdentifier(expr) && expr.text === 'undefined')) {
        throw Error('Missing value for ' + key)
      }
    }
    props.set(key, value?.getText(source) ?? 'true')
  }
  if (Object.hasOwn(bindings, 'children') && ts.isJsxElement(node)) {
    const children = node.children.filter(child =>
      !(ts.isJsxText(child) && !child.text.trim()) && !(ts.isJsxExpression(child) && !child.expression))
    if (children.length > 1 || (children.length && props.has('children'))) {
      throw Error('Expected one unambiguous children binding on ' + component)
    }
    if (children.length) {
      checkBinding('children', children[0])
      props.set('children', children[0].getText(source))
    }
  }
  for (const key of protectedKeys) {
    if (!props.has(key)) throw Error('Missing explicit ' + component + ' prop ' + key)
  }
  const {inputs, imports} = callerBindings(checker, node, component)
  return {
    inputs,
    importSource: [binding, ...imports.values()].map(item => previewImport(item, file, entry)).join('\n'),
    jsx: node.getText(source),
    props: Object.fromEntries(props),
  }
}

// Inspect declarations only. A fixture may depend on browser globals or
// services that should never run in the extracting process.
export function previewModule(region, entry, fixture) {
  const {source, checker, file} = parseConsumer(fixture)
  const symbol = checker.getSymbolAtLocation(source)
  const values = new Set()
  for (const item of symbol ? checker.getExportsOfModule(symbol) : []) {
    if (item.valueDeclaration && !(ts.getCombinedModifierFlags(item.valueDeclaration) & ts.ModifierFlags.Ambient)) values.add(item.name)
  }
  const missing = region.inputs.filter(name => !values.has(name))
  if (missing.length) throw Error('Missing fixture exports in ' + file + ': ' + missing.join(', '))
  const inputs = region.inputs.length
    ? 'import { ' + region.inputs.join(', ') + ' } from ' + JSON.stringify(relativeImport(entry, file)) + '\n'
    : ''
  return region.importSource + '\n' + inputs + '\nexport default function () {\n  return (' + region.jsx + ')\n}\n'
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const args = process.argv.slice(2)
  const json = args.includes('--json')
  const lines = args.filter(arg => arg.startsWith('--line='))
  const fixtures = args.filter(arg => arg.startsWith('--fixture='))
  const [consumer, component, entry, ...required] = args.filter(arg => !arg.startsWith('--'))
  try {
    const unknown = args.find(arg => arg.startsWith('--') && !['--json', '--list', '--all', ...lines, ...fixtures].includes(arg))
    if (unknown) throw Error('Unknown option ' + unknown)
    const fixture = fixtures[0]?.slice('--fixture='.length)
    if (fixtures.length && (!entry || fixtures.length !== 1 || !fixture || json)) {
      throw Error('Use one --fixture=path with a component and preview path, without --json')
    }
    if (lines.length && (!entry || lines.length !== 1 || !/^--line=[1-9]\d*$/.test(lines[0]))) {
      throw Error('Use one --line=N with a component and preview path')
    }
    if (!consumer || (component && !entry) || (entry && (args.includes('--all') || args.includes('--list')))) {
      throw Error('Usage: component-region.mjs consumer.tsx [--all | Component preview.tsx [--line=N] [--fixture=path] requiredProp ...] [--json]')
    }
    if (!component) {
      const regions = listRegions(consumer, {all: args.includes('--all')})
      if (json) console.log(JSON.stringify(regions))
      else for (const region of regions) console.log(JSON.stringify(region))
    } else {
      const line = lines.length ? Number(lines[0].slice(7)) : undefined
      const enabled = [], bindings = Object.create(null), present = []
      for (const prop of required) {
        if (!prop.includes('=')) { present.push(prop); continue }
        const match = /^([\w$-]+)=([a-zA-Z_$][\w$]*)$/.exec(prop)
        if (!match) throw Error('Expected prop=true or prop=identifier, got ' + prop)
        const [, key, name] = match
        if (enabled.includes(key) || Object.hasOwn(bindings, key)) throw Error('Duplicate check for ' + key)
        if (name === 'true') enabled.push(key)
        else bindings[key] = name
      }
      const region = componentRegion({consumer, component, entry, line, enabled, bindings, required: present})
      if (fixture) process.stdout.write(previewModule(region, entry, fixture))
      else console.log(json ? JSON.stringify(region) : region.importSource + '\n\n' + region.jsx)
    }
  } catch (error) {
    console.error(error.message)
    process.exitCode = 1
  }
}
