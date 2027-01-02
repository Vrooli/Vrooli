export function canonicalBase(value) {
  if (typeof value !== 'string' || !value || /[\s\\]/.test(value)) return '';
  try {
    const url = new URL(value);
    if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.search || url.hash) return '';
    if (/(^|\.)example\.(com|net|org)\.?$/i.test(url.hostname)) return '';
    return url.origin + url.pathname.replace(/\/+$/, '');
  } catch { return ''; }
}
