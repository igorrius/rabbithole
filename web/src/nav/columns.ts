// The server counts columns in 1-based UTF-8 bytes (like Go), the editor in 0-based UTF-16 units.

const utf8Length = (codePoint: number) => (codePoint < 0x80 ? 1 : codePoint < 0x800 ? 2 : codePoint < 0x10000 ? 3 : 4);

export function byteCol(line: string, utf16: number): number {
  let bytes = 0;
  let i = 0;
  for (const ch of line) {
    if (i >= utf16) break;
    bytes += utf8Length(ch.codePointAt(0)!);
    i += ch.length;
  }
  return bytes + 1;
}

export function utf16Col(line: string, byte: number): number {
  let bytes = 0;
  let i = 0;
  for (const ch of line) {
    if (bytes >= byte - 1) break;
    bytes += utf8Length(ch.codePointAt(0)!);
    i += ch.length;
  }
  return i;
}
