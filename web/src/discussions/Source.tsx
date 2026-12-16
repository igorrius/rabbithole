/**
 * Where a discussion was written. The name with a drawing of our own: GitLab does not allow its
 * logo in other products (handbook.gitlab.com, Trademark Guidelines).
 */
export function Source({ service }: { service: string }) {
  return (
    <span className="talk-source" title={`Written in ${service}`}>
      <svg viewBox="0 0 16 16" width="12" height="12" aria-hidden fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
        {/* a request to merge: one line of commits joins another */}
        <path d="M4 5.6v4.8 M4 5.6a1.8 1.8 0 1 0 0-3.6 1.8 1.8 0 0 0 0 3.6z M4 14a1.8 1.8 0 1 0 0-3.6A1.8 1.8 0 0 0 4 14z M12 14a1.8 1.8 0 1 0 0-3.6 1.8 1.8 0 0 0 0 3.6z M12 10.4V6a2 2 0 0 0-2-2H7.6 M9.4 2.2L7.6 4l1.8 1.8" />
      </svg>
      {service}
    </span>
  );
}
