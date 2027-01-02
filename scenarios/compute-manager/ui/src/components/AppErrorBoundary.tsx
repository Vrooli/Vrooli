import { Component, type ErrorInfo, type ReactNode } from "react";

import { CrashPage } from "./CrashPage";

interface Props {
  children: ReactNode;
  onError?: (error: unknown, info: ErrorInfo) => void;
}

/** Shows a page that says what happened, instead of an empty screen, when a part of the app fails to draw. */
export class AppErrorBoundary extends Component<Props, { failed?: { error: unknown } }> {
  override state: { failed?: { error: unknown } } = {};

  static getDerivedStateFromError(error: unknown) {
    return { failed: { error } };
  }

  override componentDidCatch(error: unknown, info: ErrorInfo) {
    this.props.onError?.(error, info);
  }

  override render() {
    return this.state.failed ? <CrashPage error={this.state.failed.error} /> : this.props.children;
  }
}
