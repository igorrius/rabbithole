/** A path in one line; without enough room it loses its beginning, not the file name. */
export function PathText({ path, className = "" }: { path: string; className?: string }) {
  return (
    <span className={`path-text ${className}`} title={path}>
      <bdi dir="ltr">{path}</bdi>
    </span>
  );
}
