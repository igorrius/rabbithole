import type { CodeSymbol, Usages } from "../types";
import { keyLabel } from "../keys";
import { PickPopup } from "./PickPopup";
import { symbolLabel } from "./symbols";

interface Props {
  symbol: CodeSymbol;
  usages: Usages;
  /** newTab: opened with Ctrl or ⌘, in a new tab beside the file on screen. */
  onPick: (u: Usages["locations"][number], newTab: boolean) => void;
  onClose: () => void;
}

/** The list of usages; picking one dives into it. */
export function UsagesPopup({ symbol, usages, onPick, onClose }: Props) {
  const list = usages.locations;
  return (
    <PickPopup
      title={`Usages of ${symbolLabel(symbol)} (${list.length < usages.total ? `${list.length} of ${usages.total}` : usages.total})`}
      rows={list.map((u) => ({ text: u.text, place: `${u.path}:${u.line}`, path: u.path }))}
      hint={`Type to filter by package, path or text… ${keyLabel("Mod")} with a click or Enter: in a new tab`}
      onPick={(i, newTab) => onPick(list[i], newTab)}
      onClose={onClose}
    />
  );
}
