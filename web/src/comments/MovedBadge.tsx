/** Says that a comment has followed its function to another file, or to another name. */
export function MovedBadge({ from, was }: { from?: string; was?: string }) {
  if (!from && !was) return null;
  const file = from && `moved from ${from.slice(from.lastIndexOf("/") + 1)}`;
  const about = [from && `Written in ${from}. The function has been moved here since.`, was && `It was called ${was} when this was written.`];
  return (
    <span className="moved-badge" title={about.filter(Boolean).join(" ")}>
      {file && was ? `${file}, was ${was}` : file || `renamed from ${was}`}
    </span>
  );
}
