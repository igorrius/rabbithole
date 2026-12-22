import { describe, expect, it } from "vitest";
import { COMMANDS, commandFor, holds, keyLabel } from "./keys";

const press = (key: string, mods: Partial<Record<"ctrlKey" | "metaKey" | "shiftKey" | "altKey", boolean>> = {}, code = "") => ({
  key, code, ctrlKey: false, metaKey: false, shiftKey: false, altKey: false, ...mods,
});

describe("commandFor", () => {
  it("knows the main key and the alternatives", () => {
    expect(commandFor(press("d"))?.id).toBe("definition");
    expect(commandFor(press("b", { ctrlKey: true }))?.id).toBe("definition");
    expect(commandFor(press("b", { metaKey: true }))?.id).toBe("definition");
    expect(commandFor(press("F12"))?.id).toBe("definition");
    expect(commandFor(press("F12", { shiftKey: true }))?.id).toBe("usages");
  });
  it("works on a Ukrainian keyboard layout", () => {
    expect(commandFor(press("в", {}, "KeyD"))?.id).toBe("definition");
    expect(commandFor(press("з", { ctrlKey: true }, "KeyP"))?.id).toBe("files");
  });
  it("follows the letter, not its position, on Latin layouts", () => {
    expect(commandFor(press("z", {}, "KeyD"))).toBeNull();
  });
  it("tells the whole file from one change by Shift", () => {
    expect(commandFor(press("r"))?.id).toBe("reviewed");
    expect(commandFor(press("R", { shiftKey: true }))).toEqual({ id: "fileReviewed", plain: true });
    expect(commandFor(press("К", { shiftKey: true }, "KeyR"))?.id).toBe("fileReviewed");
  });
  it("leaves other combinations to the browser", () => {
    expect(commandFor(press("d", { ctrlKey: true }))).toBeNull();
    expect(commandFor(press("c", { ctrlKey: true }))).toBeNull();
    expect(commandFor(press("D", { shiftKey: true }))).toBeNull();
    expect(commandFor(press("ArrowLeft"))).toBeNull();
  });
  it("goes back and forward with Alt, also together with Ctrl", () => {
    expect(commandFor(press("ArrowLeft", { altKey: true }))?.id).toBe("back");
    expect(commandFor(press("ArrowRight", { altKey: true, ctrlKey: true }))?.id).toBe("forward");
  });
  it("opens help with F1 and ?", () => {
    expect(commandFor(press("F1"))?.id).toBe("help");
    expect(commandFor(press("?", { shiftKey: true }))?.id).toBe("help");
  });
  it("tells plain characters, which belong to text fields, from the rest", () => {
    expect(commandFor(press("d"))?.plain).toBe(true);
    expect(commandFor(press("?", { shiftKey: true }))?.plain).toBe(true);
    expect(commandFor(press("F12"))?.plain).toBe(false);
    expect(commandFor(press("p", { ctrlKey: true }))?.plain).toBe(false);
  });
});

describe("holds", () => {
  it("knows the key that is released, also when Shift came in between", () => {
    expect(holds("only", press("h"))).toBe(true);
    expect(holds("only", press("H", { shiftKey: true }))).toBe(true);
    expect(holds("only", press("р", {}, "KeyH"))).toBe(true);
    expect(holds("only", press("n"))).toBe(false);
  });
});

describe("COMMANDS", () => {
  it("needs Ctrl where a combination names it beside Alt", () => {
    expect(commandFor(press("b", { ctrlKey: true, altKey: true }))?.id).toBe("implementations");
    expect(commandFor(press("b", { altKey: true }))).toBeNull();
    expect(commandFor(press("b", { ctrlKey: true }))?.id).toBe("definition");
  });
  it("gives every key to one command only", () => {
    const keys = COMMANDS.flatMap((c) => c.keys);
    expect(new Set(keys).size).toBe(keys.length);
  });
  it("does not need a function key for anything", () => {
    for (const c of COMMANDS) expect(c.keys.some((k) => !/F\d/.test(k)), c.id).toBe(true);
  });
});

describe("keyLabel", () => {
  it("is written the way the system does it", () => {
    expect(keyLabel("Mod+B", false)).toBe("Ctrl+B");
    expect(keyLabel("Mod+B", true)).toBe("⌘B");
    expect(keyLabel("Alt+ArrowLeft", false)).toBe("Alt+←");
    expect(keyLabel("Shift+F12", true)).toBe("⇧F12");
    expect(keyLabel("Shift Shift", false)).toBe("Shift Shift");
    expect(keyLabel("Shift Shift", true)).toBe("⇧ ⇧");
  });
});
