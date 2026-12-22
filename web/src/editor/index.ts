import { createBridge } from "./bridge";
import { setColors } from "./colors";

/** The editor this page is in, if it is in one. */
export const bridge = createBridge(window, setColors);
