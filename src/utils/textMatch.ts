/** Splits text around every occurrence of needle, ignoring case and the kind of whitespace; the odd parts are the matches. */
export function splitMatches(text: string, needle: string): string[] {
  const pattern = needle.replace(/[\\^$.*+?()[\]{}|/]/g, '\\$&').replace(/\s+/g, '\\s+')
  return needle ? text.split(new RegExp(`(${pattern})`, 'giu')) : [text]
}
