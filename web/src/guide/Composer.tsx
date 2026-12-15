import { useState, type Ref } from "react";

interface Props {
  placeholder: string;
  rows: number;
  onSend: (text: string) => void;
  ref?: Ref<HTMLTextAreaElement>;
}

/** A field for a question: Enter sends it, Shift+Enter starts a line. */
export function Composer({ placeholder, rows, onSend, ref }: Props) {
  const [draft, setDraft] = useState("");
  const send = () => {
    const text = draft.trim();
    if (!text) return;
    setDraft("");
    onSend(text);
  };
  return (
    <form
      className="guide-ask"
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
      <button type="submit" disabled={!draft.trim()}>
        Ask
      </button>
    </form>
  );
}
