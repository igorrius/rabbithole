/** "long": about the change as a whole, nobody waits in front of it. "short": what the server answers before those. */
export type Weight = "long" | "short";

/**
 * Lets only some questions be on their way at once. A browser opens six connections to one
 * address, for all tabs together, and every answer holds one until it is finished: with more
 * questions than that, files and searches would wait for the guide. The server answers two at
 * a time anyway. Places for short questions are left free by long ones.
 */
export class Turns {
  private running: Weight[] = [];
  private waiting: { weight: Weight; start: () => void }[] = [];

  constructor(
    private readonly most: number,
    private readonly mostLong: number,
  ) {}

  /** Runs work when it is its turn; one that is aborted before that is never started. */
  async take<T>(weight: Weight, work: () => Promise<T>, signal?: AbortSignal): Promise<T> {
    await new Promise<void>((ok, fail) => {
      signal?.throwIfAborted();
      const w = { weight, start: ok };
      this.waiting.push(w);
      signal?.addEventListener("abort", () => {
        const i = this.waiting.indexOf(w);
        if (i < 0) return;
        this.waiting.splice(i, 1);
        fail(signal.reason as Error);
      });
      this.next();
    });
    try {
      return await work();
    } finally {
      this.running.splice(this.running.indexOf(weight), 1);
      this.next();
    }
  }

  private next() {
    while (this.running.length < this.most) {
      const long = this.running.filter((w) => w === "long").length;
      let i = this.waiting.findIndex((w) => w.weight === "short");
      if (i < 0 && long < this.mostLong) i = this.waiting.length ? 0 : -1;
      if (i < 0) return;
      const [w] = this.waiting.splice(i, 1);
      this.running.push(w.weight);
      w.start();
    }
  }
}
