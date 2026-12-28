import { failureAdvice } from "./failureAdvice";
import { useEffect, useState } from "react";
import { LoaderCircle, RefreshCw } from "lucide-react";

export function Waiting({
  children,
  since,
}: {
  children: string;
  since?: number;
}) {
  const [start] = useState(Date.now);
  const [now, setNow] = useState(start);
  useEffect(() => {
    const clock = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(clock);
  }, []);
  const seconds = Math.max(0, Math.floor((now - (since || start)) / 1000));
  return (
    <span className="wait-line" role="status">
      <LoaderCircle size={18} aria-hidden />
      {children}
      <span aria-hidden>{seconds >= 3 ? String(seconds) + "s" : ""}</span>
    </span>
  );
}

export function Retry({
  title,
  error,
  retry,
  unconfirmed,
}: {
  title: string;
  error: Error;
  retry: () => void;
  unconfirmed?: string;
}) {
  return (
    <div role="alert" className="retry-read">
      <div>
        <strong>{title}</strong>
        <p>{failureAdvice(error, unconfirmed)}</p>
      </div>
      <button type="button" className="b" onClick={retry}>
        <RefreshCw size={16} />
        Try again
      </button>
    </div>
  );
}
