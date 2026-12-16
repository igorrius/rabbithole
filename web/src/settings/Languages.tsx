import { allLanguages, levelText } from "../languages";

const LEVELS = [1, 2, 3];

/** How much is known of the code in each programming language. */
export function Languages() {
  return (
    <section className="code-languages" aria-label="Programming languages">
      <div className="settings-title">Programming languages</div>
      {allLanguages().map((l) => (
        <div key={l.id} className="code-language">
          <span className="code-language-name" title={l.extensions.join(" ")}>
            {l.name}
          </span>
          <span className="code-language-level" title={`Level ${l.level} of ${LEVELS.length}`}>
            {LEVELS.map((n) => (n <= l.level ? "●" : "○")).join("")}
          </span>
          <span className="code-language-text">
            {levelText(l.level)}
            {l.experimental && <span title="Not yet tried on many real projects"> (experimental)</span>}
          </span>
        </div>
      ))}
    </section>
  );
}
