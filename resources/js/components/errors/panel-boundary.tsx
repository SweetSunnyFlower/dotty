'use client';

import { Component, type ErrorInfo, type ReactNode } from 'react';
import { ErrorCard } from './error-card';

type Props = { label: string; className?: string; children: ReactNode };
type State = { error: unknown; resetKey: number };

class Boundary extends Component<Props, State> {
    state: State = { error: null, resetKey: 0 };

    static getDerivedStateFromError(error: unknown): Partial<State> {
        return { error };
    }

    componentDidCatch(error: unknown, info: ErrorInfo) {
        console.error(`[${this.props.label}]`, error, info.componentStack);
    }

    retry = () => this.setState((state) => ({ error: null, resetKey: state.resetKey + 1 }));

    render() {
        if (this.state.error === null) {
            return (
                <div key={this.state.resetKey} className="contents">
                    {this.props.children}
                </div>
            );
        }
        return (
            <div className={this.props.className ?? 'grid h-full place-items-center p-3'}>
                <ErrorCard
                    compact
                    title={`${this.props.label}遇到问题`}
                    error={this.state.error}
                    onRetry={this.retry}
                    className="pointer-events-auto"
                />
            </div>
        );
    }
}

export function PanelBoundary(props: Props) {
    return <Boundary {...props} />;
}
