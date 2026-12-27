/** Says that a comment has followed its function to another file. */
export function MovedBadge({ from }: { from?: string }) {
  if (!from) return null;
  return (
    <span className="moved-badge" title={`Written in ${from}. The function has been moved here since.`}>
      moved from {from.slice(from.lastIndexOf("/") + 1)}
    </span>
  );
}
