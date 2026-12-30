import type { Review } from "../types";
import { emptyText } from "./compared";

interface Props {
  review: Review;
}

/** The page of a review without files: why it is empty, and how to see something. */
export function NothingYet({ review }: Props) {
  const { why, then } = emptyText(review);
  return (
    <div className="start-page">
      <div className="empty nothing-yet">
        <p>
          <strong>Nothing to review yet.</strong> {why}
        </p>
        {then && <p>{then}</p>}
        <p>To review something else, start rabbithole with its name:</p>
        <ul>
          <li>
            <code>rabbithole my-branch</code> a branch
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
