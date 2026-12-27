/** Splits text around every occurrence of needle, ignoring case; the odd parts are the matches. */
export function splitMatches(text: string, needle: string): string[] {
  return needle ? text.split(new RegExp(`(${needle.replace(/[\\^$.*+?()[\]{}|/]/g, '\\$&')})`, 'giu')) : [text]
}
