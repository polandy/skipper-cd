// Heading anchors of a markdown document, as GitHub and MkDocs render them.

// A code span never crosses a blank line.
export const CODE_SPAN = /(?<!`)(`+)(?!`)((?:(?!\n[ \t]*\n)[\s\S])*?)(?<!`)\1(?!`)/g;

export function slug(heading, mkdocs) {
  const text = heading
    .replace(/!?\[([^\]]*)\](\([^)]*\)|\[[^\]]*\])/g, '$1')
    .replace(CODE_SPAN, (_, ticks, code) => code.replace(/</g, '\u0001'))
    .split(/<\/?[a-zA-Z][^<>]*>/)
    .join('')
    .trim()
    .toLowerCase();
  if (mkdocs) {
    return text.normalize('NFKD').replace(/[^a-z0-9_\s-]/g, '').trim().replace(/[\s-]+/g, '-');
  }
  return text.replace(/[^\p{L}\p{M}\p{N}_\s-]/gu, '').replace(/\s/g, '-');
}
