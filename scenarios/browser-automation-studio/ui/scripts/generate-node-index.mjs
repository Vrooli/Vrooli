#!/usr/bin/env node

import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';
import { fileURLToPath, pathToFileURL } from 'node:url';
import ts from 'typescript';

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const scenarioRoot = path.resolve(scriptDir, '../..');
const sourceRel = 'ui/src/constants/nodeCategories.ts';
const indexPath = path.join(scenarioRoot, 'docs/NODE_INDEX.md');
const sourcePath = path.join(scenarioRoot, sourceRel);
const beginPrefix = '<!-- BEGIN GENERATED NODE INDEX';
const endMarker = '<!-- END GENERATED NODE INDEX -->';

const documentationPaths = {
  dragDrop: 'drag-drop',
  evaluate: 'script',
  subflow: 'workflow-call',
  setCookie: 'cookie-storage',
  getCookie: 'cookie-storage',
  clearCookie: 'cookie-storage',
  setStorage: 'cookie-storage',
  getStorage: 'cookie-storage',
  clearStorage: 'cookie-storage',
};

function stringProperty(object, name) {
  const property = object.properties.find((item) =>
    ts.isPropertyAssignment(item) && item.name &&
    (ts.isIdentifier(item.name) || ts.isStringLiteral(item.name)) && item.name.text === name,
  );
  if (!property || !ts.isStringLiteral(property.initializer)) {
    throw new Error(`expected string property ${name}`);
  }
  return property.initializer.text;
}

function sourceDeclaration(sourceFile, name) {
  for (const statement of sourceFile.statements) {
    if (!ts.isVariableStatement(statement)) continue;
    for (const declaration of statement.declarationList.declarations) {
      if (ts.isIdentifier(declaration.name) && declaration.name.text === name) return declaration.initializer;
    }
  }
  throw new Error(`missing ${name} declaration`);
}

function parseRegistry(sourceText, fileName = sourceRel) {
  const sourceFile = ts.createSourceFile(fileName, sourceText, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS);
  const definitionsNode = sourceDeclaration(sourceFile, 'WORKFLOW_NODE_DEFINITIONS');
  const categoriesNode = sourceDeclaration(sourceFile, 'NODE_CATEGORIES');
  if (!ts.isObjectLiteralExpression(definitionsNode) || !ts.isArrayLiteralExpression(categoriesNode)) {
    throw new Error('node definitions and categories must remain object/array literals');
  }

  const definitions = new Map();
  for (const property of definitionsNode.properties) {
    if (!ts.isPropertyAssignment(property) || !ts.isIdentifier(property.name) || !ts.isObjectLiteralExpression(property.initializer)) {
      throw new Error('node registry entries must be named object literals');
    }
    const key = property.name.text;
    const type = stringProperty(property.initializer, 'type');
    if (key !== type || definitions.has(type)) throw new Error(`node registry key/type mismatch or duplicate: ${key}`);
    definitions.set(type, {
      type,
      label: stringProperty(property.initializer, 'label'),
      description: stringProperty(property.initializer, 'description'),
    });
  }

  const categories = [];
  const assigned = new Set();
  for (const categoryNode of categoriesNode.elements) {
    if (!ts.isObjectLiteralExpression(categoryNode)) throw new Error('node categories must be object literals');
    const label = stringProperty(categoryNode, 'label');
    const nodesProperty = categoryNode.properties.find((item) =>
      ts.isPropertyAssignment(item) && ts.isIdentifier(item.name) && item.name.text === 'nodes',
    );
    if (!nodesProperty || !ts.isArrayLiteralExpression(nodesProperty.initializer)) throw new Error(`category ${label} has no node list`);
    const nodes = nodesProperty.initializer.elements.map((item) => {
      if (!ts.isStringLiteral(item)) throw new Error(`category ${label} contains a non-string node key`);
      const type = item.text;
      if (!definitions.has(type) || assigned.has(type)) throw new Error(`unknown or multiply categorized node: ${type}`);
      assigned.add(type);
      return type;
    });
    categories.push({ label, nodes });
  }
  if (assigned.size !== definitions.size) {
    const missing = [...definitions.keys()].filter((type) => !assigned.has(type));
    throw new Error(`uncategorized nodes: ${missing.join(', ')}`);
  }
  return { categories, definitions };
}

function markdownCell(value) {
  return value.replaceAll('|', '\\|').replaceAll('\n', ' ');
}

function sourceDigest(sourceText) {
  const digest = crypto.createHash('sha256');
  digest.update(path.posix.basename(sourceRel));
  digest.update('\0');
  digest.update(sourceText);
  digest.update('\0');
  return digest.digest('hex');
}

function renderNodeIndex(sourceText, root = scenarioRoot) {
  const { categories, definitions } = parseRegistry(sourceText);
  const rows = ['| Category | Node | Description | Reference |', '| --- | --- | --- | --- |'];
  for (const category of categories) {
    for (const [index, type] of category.nodes.entries()) {
      const node = definitions.get(type);
      const slug = documentationPaths[type] ?? type.replace(/[A-Z]/g, (letter) => `-${letter.toLowerCase()}`);
      const docRel = `docs/nodes/${slug}.md`;
      if (!fs.existsSync(path.join(root, docRel))) throw new Error(`missing node documentation ${docRel} for ${type}`);
      rows.push(`| ${index === 0 ? markdownCell(category.label) : ''} | ${markdownCell(node.label)} | ${markdownCell(node.description)} | [Details](${docRel.replace(/^docs\//, './')}) |`);
    }
  }
  const body = rows.join('\n');
  const blockHash = crypto.createHash('sha256').update(body).digest('hex');
  const marker = `<!-- BEGIN GENERATED NODE INDEX source=${sourceRel} source_sha256=${sourceDigest(sourceText)} block_sha256=${blockHash} -->`;
  return `${marker}\n${body}\n${endMarker}`;
}

function updateIndex(existing, block) {
  const lines = existing.split(/\r?\n/);
  const start = lines.findIndex((line) => line.trimStart().startsWith(beginPrefix));
  if (start >= 0) {
    const end = lines.findIndex((line, index) => index > start && line.trim() === endMarker);
    if (end < 0) throw new Error('generated node index has no end marker');
    return `${[...lines.slice(0, start), block, ...lines.slice(end + 1)].join('\n').replace(/\n*$/, '')}\n`;
  }
  const tableStart = lines.findIndex((line) => line.startsWith('| Category | Node |'));
  if (tableStart < 0) throw new Error('could not find existing node table to replace');
  let tableEnd = tableStart;
  while (tableEnd + 1 < lines.length && lines[tableEnd + 1].startsWith('|')) tableEnd++;
  return `${[...lines.slice(0, tableStart), block, ...lines.slice(tableEnd + 1)].join('\n').replace(/\n*$/, '')}\n`;
}

export { parseRegistry, renderNodeIndex, updateIndex };

if (process.argv[1] && import.meta.url === pathToFileURL(path.resolve(process.argv[1])).href) {
  const mode = process.argv[2];
  if (mode !== '--write' && mode !== '--check') {
    console.error('usage: node scripts/generate-node-index.mjs --write|--check');
    process.exitCode = 2;
  } else {
    try {
      const sourceText = fs.readFileSync(sourcePath, 'utf8');
      const expected = updateIndex(fs.readFileSync(indexPath, 'utf8'), renderNodeIndex(sourceText));
      if (mode === '--write') {
        fs.writeFileSync(indexPath, expected);
        console.log(`updated ${path.relative(scenarioRoot, indexPath)}`);
      } else if (fs.readFileSync(indexPath, 'utf8') !== expected) {
        console.error('Node index is stale; run with --write after reviewing the owner registry.');
        process.exitCode = 1;
      } else {
        console.log('Node index matches the UI registry.');
      }
    } catch (error) {
      console.error(error instanceof Error ? error.message : String(error));
      process.exitCode = 1;
    }
  }
}
