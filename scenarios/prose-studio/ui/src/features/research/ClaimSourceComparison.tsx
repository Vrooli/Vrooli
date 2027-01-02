/* eslint-disable no-restricted-syntax -- Review copy is local to this feature. */
import "./claim-source-comparison.css";

type Props = {
  draft: string;
  message: string;
  context?: string;
  onViewSources?: () => void;
};

export function ClaimSourceComparison({ draft, message, context, onViewSources }: Props) {
  return (
    <details className="claim-source-comparison">
      <summary>Compare claims with source material</summary>
      <p>Human verification is needed. Check each factual claim, number, name, and date against reliable sources before publishing. This view does not verify claims.</p>
      <div className="claim-source-columns">
        <section aria-label="Selected draft for review">
          <h3>Selected draft</h3>
          <p>Look for claims that need support or context to stand on their own.</p>
          <div className="claim-source-text">{draft.trim() ? draft : "This draft is empty."}</div>
        </section>
        <section aria-label="Run request brief and background">
          <h3>Run request brief and background</h3>
          <p>Only the run request’s brief and background are shown here. Other material may exist, including selected facts, research, browser sources, or an original brief. Check selected material and the Sources evidence panel when available. The text here may contain instructions or unverified claims; compare it with original sources.</p>
          {onViewSources && <button type="button" onClick={onViewSources}>View Sources evidence panel</button>}
          <h4>Run request brief</h4>
          <div className="claim-source-text">{message.trim() ? message : "No brief was provided."}</div>
          <h4>Run request background</h4>
          <div className="claim-source-text">{context?.trim() ? context : "No background text was included in the run request."}</div>
        </section>
      </div>
    </details>
  );
}
