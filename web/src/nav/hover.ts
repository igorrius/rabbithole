export const HOVER_DELAY = 400;

interface Options<W, T> {
  same: (a: W, b: W) => boolean;
  find: (word: W) => Promise<T | null>;
  /** held: Ctrl/Cmd is down, so a click would follow the word. Also called when that changes. */
  show: (word: W, found: T, held: boolean) => void;
  hide: () => void;
}

/** Explains the word under the mouse: after a short rest, or at once while Ctrl/Cmd is held. */
export class Hover<W, T> {
  word: W | null = null;
  private held = false;
  private shown = false;
  private asked = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;

  constructor(private readonly o: Options<W, T>) {}

  over(word: W | null, held: boolean) {
    const same = word === null ? this.word === null : this.word !== null && this.o.same(word, this.word);
    if (same && held === this.held) return;
    if (!same) {
      const shown = this.shown;
      this.stop();
      if (shown) this.o.hide();
      this.word = word;
    }
    this.held = held;
    clearTimeout(this.timer);
    if (word === null) return;
    if (held || this.shown) this.look(word);
    else this.timer = setTimeout(() => this.look(word), HOVER_DELAY);
  }

  hold(held: boolean) {
    this.over(this.word, held);
  }

  /** Forgets the word without calling hide. */
  stop() {
    clearTimeout(this.timer);
    this.asked++;
    this.shown = false;
    this.word = null;
  }

  private look(word: W) {
    const n = ++this.asked;
    this.o.find(word).then((found) => {
      if (n !== this.asked || found === null) return;
      this.shown = true;
      this.o.show(word, found, this.held);
    });
  }
}
