import { Component, type ErrorInfo, type ReactNode } from "react";

interface RouteErrorBoundaryProps {
  children: ReactNode;
  onReset?: () => void;
}

interface RouteErrorBoundaryState {
  error: Error | null;
}

export class RouteErrorBoundary extends Component<
  RouteErrorBoundaryProps,
  RouteErrorBoundaryState
> {
  override state: RouteErrorBoundaryState = { error: null };

  static getDerivedStateFromError(error: Error): RouteErrorBoundaryState {
    return { error };
  }

  override componentDidCatch(_error: Error, _info: ErrorInfo): void {
    // Surface errors via fallback UI without crashing the entire SPA.
  }

  private resetErrorBoundary = () => {
    this.props.onReset?.();
    this.setState({ error: null });
  };

  override render(): ReactNode {
    if (this.state.error) {
      return (
        <section
          role="alert"
          className="mx-auto my-10 max-w-lg rounded-md border border-status-red-border bg-surface p-6 space-y-3"
        >
          <h2 className="text-lg font-semibold text-ink-strong">
            Something went wrong
          </h2>
          <p className="text-sm text-ink-muted">
            {this.state.error.message || "Unable to load this page."}
          </p>
          <button
            type="button"
            onClick={this.resetErrorBoundary}
            className="btn-tactile pointer-coarse:min-h-11 inline-flex h-9 items-center rounded-sm bg-primary px-4 text-sm font-medium text-surface hover:bg-primary-hover"
          >
            Try again
          </button>
        </section>
      );
    }
    return this.props.children;
  }
}
