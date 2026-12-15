import type { CodeSymbol, Usages } from "../types";
import { PickPopup } from "./PickPopup";
import { symbolLabel } from "./symbols";

interface Props {
  symbol: CodeSymbol;
  usages: Usages;
  onPick: (u: Usages["locations"][number]) => void;
  onClose: () => void;
}

/** The list of usages; picking one dives into it. */
export function UsagesPopup({ symbol, usages, onPick, onClose }: Props) {
  const list = usages.locations;
  return (
    <PickPopup
      title={`Usages of ${symbolLabel(symbol)} (${list.length < usages.total ? `${list.length} of ${usages.total}` : usages.total})`}
      rows={list.map((u) => ({ text: u.text, place: `${u.path}:${u.line}`, path: u.path }))}
      onPick={(i) => onPick(list[i])}
      onClose={onClose}
    />
  );
}
