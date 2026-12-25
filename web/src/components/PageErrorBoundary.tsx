import { Component, ErrorInfo, ReactNode } from "react";

type Props = {
  /** Changes when the person moves to another page or tab, which clears the error. */
  resetKey: string;
  children: ReactNode;
};

type State = { error: Error | null; resetKey: string };

/**
 * Catches render errors in the signed-in page content so a failure shows a
 * friendly message with the navigation still working, instead of a blank page.
 */
export class PageErrorBoundary extends Component<Props, State> {
  state: State = { error: null, resetKey: this.props.resetKey };

  static getDerivedStateFromError(error: Error): Partial<State> {
    return { error };
  }

  static getDerivedStateFromProps(props: Props, state: State): Partial<State> | null {
    if (props.resetKey !== state.resetKey) {
      return { error: null, resetKey: props.resetKey };
    }
    return null;
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error("Page failed to render", error, info.componentStack);
  }

  render() {
    if (this.state.error) {
      return (
        <section className="sa-card" role="alert">
          <h1 className="sa-card-title">This page could not be shown</h1>
          <p className="sa-card-sub">
            Something went wrong while opening this page. Nothing you saved has been lost. Try
            again, or use the menu to open another page.
          </p>
          <button
            type="button"
            className="sa-btn sa-btn-primary"
            onClick={() => this.setState({ error: null })}
          >
            Try again
          </button>
        </section>
      );
    }
    return this.props.children;
  }
}
