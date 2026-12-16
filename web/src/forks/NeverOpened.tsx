import { useState } from "react";
import { symbolLabel } from "../nav/symbols";
import type { Fn } from "./forks";

const SHOWN = 5;

/** Before the report is taken away: changed functions the reviewer has not looked at. */
export function NeverOpened({ functions, onOpen }: { functions: Fn[]; onOpen: (f: Fn) => void }) {
  const [all, setAll] = useState(false);
  if (functions.length === 0) return null;
  const n = functions.length;
  return (
    <div className="never-opened">
      You have not opened {n} changed {n === 1 ? "function" : "functions"}:{" "}
      {(all ? functions : functions.slice(0, SHOWN)).map((f, i) => (
        <span key={f.symbol.id}>
          {i > 0 && ", "}
          <a onClick={() => onOpen(f)} title={f.reasons.join("\n")}>
            {symbolLabel(f.symbol)}
          </a>
        </span>
      ))}
      {!all && n > SHOWN && (
        <>
          {" "}
          and <a onClick={() => setAll(true)}>{n - SHOWN} more</a>
        </>
      )}
    </div>
  );
}
