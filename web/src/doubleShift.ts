/** The longest pause between presses and releases, in ms. */
const PAUSE = 300;

type ShiftEvent = Pick<KeyboardEvent, "type" | "key" | "timeStamp" | "ctrlKey" | "metaKey" | "altKey" | "repeat">;

/**
 * Tells two quick taps of Shift from Shift in capital letters, in other
 * shortcuts and in switching the keyboard layout. It answers on the second
 * release: until then Shift may still be a part of something else.
 */
export class DoubleShift {
  /** How many of down, up, down, up have come. */
  private steps = 0;
  private last = 0;

  /** Takes every keydown and keyup; true when the second tap is complete. */
  key(e: ShiftEvent): boolean {
    const isDown = e.type === "keydown";
    if (e.key !== "Shift") {
      if (isDown) this.reset();
      return false;
    }
    const inTime = this.steps === 0 || e.timeStamp - this.last <= PAUSE;
    const expected = isDown === (this.steps % 2 === 0);
    this.last = e.timeStamp;
    if (!expected || e.repeat || e.ctrlKey || e.metaKey || e.altKey) this.reset();
    else if (inTime) this.steps++;
    else this.steps = isDown ? 1 : 0; // too late for the second tap, but it may be a first one
    if (this.steps < 4) return false;
    this.reset();
    return true;
  }

  reset = () => {
    this.steps = 0;
  };
}
