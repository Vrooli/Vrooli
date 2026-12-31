import React from "react";
import { B, sky, RefreshCw } from "./shared";
export function Skeleton() {
  return (
    <div className="skeleton" role="status">
      <div className="skHead">
        <i />
        <div>
          <i />
          <i />
          <i />
        </div>
      </div>
      <div className="skFinish">
        <span>Loading workspace…</span>
      </div>
      <div className="skGrid">
        {Array.from({ length: 6 }, (_, i) => (
          <i key={i} />
        ))}
      </div>
    </div>
  );
}
export class CatchIssue extends React.Component {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  render() {
    return this.state.failed ? (
      <div className="failure">
        <div
          className="failArt"
          style={{ backgroundImage: "url(" + sky + ")" }}
        />
        <h2>This profile couldn’t load</h2>
        <p>Saved posts and reminders are still in Planner.</p>
        <div className="actions">
          <B cls="primary" onClick={this.props.reset}>
            <RefreshCw />
            Try again
          </B>
          <B cls="line" onClick={this.props.home}>
            Other accounts
          </B>
        </div>
      </div>
    ) : (
      this.props.children
    );
  }
}
