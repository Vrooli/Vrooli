#!/usr/bin/env node
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(here, '../../../output/portfolio-2026-12-08/books');
const file = path.resolve(process.argv[2] ?? path.join(root, 'patterns-one-rule-at-a-time.html'));
const html = fs.readFileSync(file, 'utf8');
const ids = new Set([...html.matchAll(/\bid=["']([^"']+)["']/g)].map(m => m[1]));
const links = [...html.matchAll(/href=["']#([^"']+)["']/g)].map(m => m[1]);
const errors = [];
const checks = [];
const check = (name, ok, detail) => { checks.push({name, status: ok ? 'PASS' : 'FAIL', detail}); if (!ok) errors.push(name); };
check('chapter file exists', fs.existsSync(file), path.relative(root, file));
const chapterIds = [...html.matchAll(/<article\b[^>]*\bid=["'](chapter-[^"']+)["']/g)].map(m => m[1]);
check('at least four teaching chapters', chapterIds.length >= 4, `${chapterIds.length} teaching chapter articles`);
check('chapter navigation resolves', chapterIds.every(id => links.includes(id)), `${chapterIds.length} chapter articles linked in contents`);
check('all local fragment links resolve', links.every(id => ids.has(id)), `${links.filter(id => !ids.has(id)).length} unresolved of ${links.length}`);
check('Rule 30 sample teaching core retained', html.includes('Rule 30 instruction card') && html.includes('001, 011, 111, 110, 100') && html.includes('11001') && html.includes('What output does neighborhood') && html.includes('Rule 30’s fame'), 'truth table, worked row, exercises, and evidence caveat retained; standalone source file remains untouched');
check('exercise keys present', (html.match(/class="exercise"/g) ?? []).length >= 4 && (html.match(/class="answer"/g) ?? []).length >= 4, `${(html.match(/class="exercise"/g) ?? []).length} exercises; ${(html.match(/class="answer"/g) ?? []).length} answer keys`);
check('accessible original diagrams present', (html.match(/<svg\b/g) ?? []).length >= 6 && (html.match(/aria-labelledby=/g) ?? []).length >= 6, `${(html.match(/<svg\b/g) ?? []).length} SVG diagrams; source-backed descriptions required`);
check('one self-contained offline document', !/<script[^>]+src=|<link[^>]+href=["']https?:|<img[^>]+src=["']https?:/i.test(html), 'no remote scripts, stylesheets, or image assets');
check('release boundary explicit', /human reader.{0,80}(not|remain|has not)|cold reader.{0,80}(not|remain|has not)/is.test(html) && /private reader proof/i.test(html), 'private proof status and unrun human-reading gate stated');
const report = {artifact: path.relative(root, file), checks, errors, conclusion: errors.length ? 'FAIL: fix structural defects before browser review.' : 'PASS: structural preflight only; does not establish print pagination, source truth, accessibility conformance, or human reader success.'};
const out = process.env.BOOK_PREFLIGHT_REPORT ?? path.join(path.dirname(file), 'preflight-report.json');
fs.writeFileSync(out, JSON.stringify(report, null, 2) + '\n');
console.log(JSON.stringify(report, null, 2));
process.exitCode = errors.length ? 1 : 0;
