import { Component, type ReactNode } from "react";

/** Says that the page has failed, instead of leaving it blank. */
export class Broken extends Component<{ children: ReactNode }, { error: Error | null }> {
  state = { error: null as Error | null };

  static getDerivedStateFromError(error: Error) {
    return { error };
  }

  render() {
    const { error } = this.state;
    if (!error) return this.props.children;
    return (
      <div className="fatal">
        <p>The page of rabbithole has failed: {error.message}</p>
        <p>Your comments and marks are saved. Reload the page to go on. If it fails again, please tell what you have opened at github.com/igorrius/rabbithole/issues.</p>
        <button onClick={() => location.reload()}>Reload</button>
      </div>
    );
  }
}
