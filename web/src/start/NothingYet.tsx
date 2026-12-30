interface Props {
  review: { headRef: string; baseRef: string; head: string; mergeBase: string; link?: string };
}

/** The page of a review without files: why it is empty, and how to see something. */
export function NothingYet({ review }: Props) {
  const same = review.head === review.mergeBase;
  return (
    <div className="start-page">
      <div className="empty nothing-yet">
        <p>
          <strong>Nothing to review yet.</strong> {same ? `${review.headRef} has no commits that are not in ${review.baseRef}.` : `The commits of ${review.headRef} change no files, compared with ${review.baseRef}.`}
        </p>
        <p>rabbithole shows commits. Changes you have not committed are not here: commit them, and this page will offer to show them.</p>
        <p>To review something else, start rabbithole with its name:</p>
        <ul>
          <li>
            <code>rabbithole main..my-branch</code> a branch
          </li>
          <li>
            <code>rabbithole HEAD~3..HEAD</code> the last three commits
          </li>
          <li>
            <code>rabbithole https://github.com/team/shop/pull/42</code> a pull or merge request
          </li>
        </ul>
      </div>
    </div>
  );
}
