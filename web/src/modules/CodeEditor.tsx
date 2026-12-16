import { useState } from "react";

interface Props {
  code?: string;
  example: () => Promise<{ code: string }>;
  /** What it has to export, for people. */
  functions: string;
  onSave: (code: string) => Promise<void>;
  onCancel: () => void;
}

/** The code of a module or a rule. It is checked when saved, and runs only in a sandbox. */
export function CodeEditor({ code, example, functions, onSave, onCancel }: Props) {
  const [text, setText] = useState(code ?? "");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    setError("");
    try {
      await onSave(text);
    } catch (e) {
      setError(String((e as Error).message ?? e));
      setBusy(false);
    }
  };
  return (
    <div className="module-detail module-editor">
      <div className="comment-actions">
        <input type="file" accept=".js,.mjs,text/javascript" aria-label="Read the code from a file" onChange={(e) => void e.target.files?.[0]?.text().then(setText)} />
        {!text && <button onClick={() => void example().then((x) => setText(x.code))}>Start from an example</button>}
      </div>
      <textarea value={text} spellCheck={false} placeholder={`JavaScript with the functions ${functions}`} onChange={(e) => setText(e.target.value)} onKeyDown={(e) => e.key === "Escape" && onCancel()} />
      {error && <div className="comment-err">{error}</div>}
      <div className="comment-actions">
        <button onClick={() => void save()} disabled={busy || !text.trim()}>
          Save
        </button>
        <button onClick={onCancel}>Cancel</button>
      </div>
    </div>
  );
}
