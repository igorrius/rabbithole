import { Fragment, useEffect, useRef } from "react";
import { COMMANDS, commandFor, keyLabel } from "./keys";

const MOUSE: [string, string][] = [
  [`${keyLabel("Mod")}${keyLabel("Mod") === "Ctrl" ? "+" : ""}click on a name`, "Go to definition"],
  [`${keyLabel("Mod+Shift")}${keyLabel("Mod") === "Ctrl" ? "+" : ""}click on a name`, "Go to definition in a new tab beside"],
  [`${keyLabel("Mod")}${keyLabel("Mod") === "Ctrl" ? "+" : ""}click or ${keyLabel("Mod+Enter")} on a usage`, "Open it in a new tab beside"],
  ["Rest on a name", "What it is, where it lives"],
  [`Hold ${keyLabel("Mod")} over a name`, "Look inside"],
  ["Middle click on a tab", "Close the file"],
  ["Double click on a tab", "Keep it open"],
  ["+ in the gutter", "Comment on the line"],
  ["Drag a border", "Resize a panel; double-click resets"],
];

/** The cheat sheet. Esc, the same key or a click outside closes it. */
export function KeyHelp({ inEditor, onClose }: { inEditor: boolean; onClose: () => void }) {
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => box.current?.focus(), []);
  return (
    <div className="qo-backdrop" onMouseDown={onClose}>
      <div
        className="qo key-help"
        role="dialog"
        aria-label="Keyboard shortcuts"
        ref={box}
        tabIndex={-1}
        onMouseDown={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          if (e.key !== "Escape" && commandFor(e.nativeEvent)?.id !== "help") return;
          e.preventDefault();
          e.stopPropagation();
          onClose();
        }}
      >
        {(["Navigate", "Review", "Guide"] as const).map((group) => (
          <section key={group}>
            <div className="panel-title">{group}</div>
            {COMMANDS.filter((c) => c.group === group && (inEditor || !c.inEditor)).map((c) => (
              <div key={c.id} className="key-row">
                <span>{c.label}</span>
                <span>
                  {c.keys.map((k, i) => (
                    <Fragment key={k}>
                      {i > 0 && <span className="ctx-dim"> or </span>}
                      <kbd>{keyLabel(k)}</kbd>
                    </Fragment>
                  ))}
                </span>
              </div>
            ))}
          </section>
        ))}
        <section className="key-mouse">
          <div className="panel-title">Mouse</div>
          {MOUSE.map(([what, label]) => (
            <div key={what} className="key-row">
              <span>{label}</span>
              <span className="ctx-dim">{what}</span>
            </div>
          ))}
        </section>
      </div>
    </div>
  );
}
