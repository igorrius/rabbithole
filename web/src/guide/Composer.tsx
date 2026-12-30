import { useState, type Ref } from "react";
import { setUnsent, useUnsent } from "./unsent";

interface Props {
  placeholder: string;
  rows: number;
  onSend: (text: string) => void;
  ref?: Ref<HTMLTextAreaElement>;
  /** Keeps the text under this key when the field or the page goes away; see unsent.ts. */
  keep?: string;
}

/** Bytes of a question; the guide refuses more than about this, and an unanswered question cannot be changed. */
const LONGEST = 90_000;

/** A field for a question: Enter sends it, Shift+Enter starts a line. */
export function Composer({ placeholder, rows, onSend, ref, keep }: Props) {
  const [own, setOwn] = useState("");
  const kept = useUnsent(keep ?? "");
  const draft = keep ? kept : own;
  const setDraft = (text: string) => (keep ? setUnsent(keep, text) : setOwn(text));
  const tooLong = draft.length > LONGEST / 4 && new Blob([draft]).size > LONGEST;
  const send = () => {
    const text = draft.trim();
    if (!text || tooLong) return;
    setDraft("");
    onSend(text);
  };
  return (
    <form
      className="guide-ask"
      data-kept={keep ? "" : undefined}
      onSubmit={(e) => {
        e.preventDefault();
        send();
      }}
    >
      <textarea
        ref={ref}
        rows={rows}
        value={draft}
        placeholder={placeholder}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
            e.preventDefault();
            send();
          } else if (e.key === "Escape") {
            e.currentTarget.blur();
          }
        }}
      />
      <button type="submit" disabled={!draft.trim() || tooLong} title={tooLong ? "This is too long for a question: leave a part of it out" : undefined}>
        {tooLong ? "Too long" : "Ask"}
      </button>
    </form>
  );
}
