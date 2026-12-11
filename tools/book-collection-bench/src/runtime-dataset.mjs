import path from 'node:path';
import { isValidatedLoadDataset, isValidatedReleaseManifest } from './manifest.mjs';

const PRESENTATION_LAYOUTS = Object.freeze({
  'plain-library': (candidate, nb7Root) => `../../NB7/${path.relative(nb7Root, candidate.cover.path).split(path.sep).join('/')}`,
  'horizontal-carousel': (candidate) => `assets/${candidate.id}.png`,
  'horizontal-carousel-r2': (candidate) => `assets/${candidate.id}.png`,
  'vertical-bookstand': (candidate, nb7Root) => path.relative(nb7Root, candidate.cover.path).split(path.sep).join('/'),
  'vertical-bookstand-r2': (candidate, nb7Root) => path.relative(nb7Root, candidate.cover.path).split(path.sep).join('/'),
  'room-bookshelf': (candidate) => `assets/${path.basename(candidate.cover.path)}`,
  'room-webgl-r2': (candidate) => `assets/${path.basename(candidate.cover.path)}`,
  hybrid: (candidate) => `assets/${path.basename(candidate.cover.path)}`,
  'hybrid-r2': (candidate) => `assets/${path.basename(candidate.cover.path)}`,
});

/** Convert a branded mechanical dataset to each static prototype's local asset layout. */
export function buildPresentationBooks(validatedRelease, loadDataset, presentation) {
  if (!isValidatedReleaseManifest(validatedRelease)) throw new Error('runtime data requires the branded validated NB7 release');
  if (!isValidatedLoadDataset(loadDataset) || loadDataset.releaseIndexSha256 !== validatedRelease.releaseIndex.sha256) {
    throw new Error('runtime data requires a mechanical dataset derived from the same validated index');
  }
  const assetPath = PRESENTATION_LAYOUTS[presentation];
  if (!assetPath) throw new Error(`unknown presentation layout: ${presentation}`);
  const sourceFamilies = new Map(validatedRelease.books.flatMap((book) => book.candidateFamilies.map((candidate) => [candidate.id, { book, candidate }])));
  const nb7Root = path.dirname(validatedRelease.releaseIndex.path);
  return loadDataset.items.map((item) => {
    const source = sourceFamilies.get(item.repeatedCandidateId);
    if (!source || source.book.id !== item.sourceBookId || source.candidate.releaseId !== item.sourceReleaseId || source.candidate.cover.sha256 !== item.cover.sha256) {
      throw new Error(`mechanical row ${item.id} does not bind to its exact source candidate`);
    }
    const candidate = source.candidate;
    const syntheticFamilyLabel = `Synthetic repeat · ${item.printedTitle} · ${item.familyLabel}`;
    const coverPath = assetPath(candidate, nb7Root);
    const family = {
      id: candidate.id,
      title: item.title,
      releaseId: item.sourceReleaseId,
      familyId: item.familyId,
      familyLabel: syntheticFamilyLabel,
      familyRevision: item.familyRevision,
      status: 'synthetic-repeated-candidate',
      synthetic: true,
      coverPath,
      coverSha256: item.cover.sha256,
      cover: { path: path.relative(nb7Root, candidate.cover.path).split(path.sep).join('/'), sha256: item.cover.sha256 },
    };
    return {
      id: item.id,
      detailId: item.detailId,
      title: item.title,
      printedTitle: item.printedTitle,
      sourceBookId: item.sourceBookId,
      synthetic: true,
      candidates: [{ ...family, cover: coverPath, family: syntheticFamilyLabel }],
      candidateFamilies: [{ ...family, label: syntheticFamilyLabel }],
    };
  });
}
