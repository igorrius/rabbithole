// The page is loaded anew after an update of the routes. This remembers which
// module was turned on, so that the window can show what it has brought.
const KEY = "rabbithole.module";

export function keepModule(id: string) {
  try {
    window.sessionStorage.setItem(KEY, id);
  } catch {
    /* the window just does not open again */
  }
}

export function takeModule(): { at?: string } | null {
  try {
    const at = window.sessionStorage.getItem(KEY);
    window.sessionStorage.removeItem(KEY);
    return at ? { at } : null;
  } catch {
    return null;
  }
}
