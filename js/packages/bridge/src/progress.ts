/** Options of the progress bar shown during visits. */
export interface ProgressOptions {
    /** Milliseconds before the bar appears, so quick visits show none; 250 by default. */
    delay?: number;
    /** The bar's CSS color; "#4b5563" by default. */
    color?: string;
}

/** A thin bar at the top of the page while a visit runs. */
export class ProgressBar {
    private el: HTMLElement | null = null;
    private timer: ReturnType<typeof setTimeout> | undefined;
    private trickle: ReturnType<typeof setInterval> | undefined;
    private value = 0;
    private readonly delay: number;
    private readonly color: string;

    constructor(options: ProgressOptions = {}) {
        this.delay = options.delay ?? 250;
        this.color = options.color ?? '#4b5563';
    }

    /** Starts the bar after the delay. */
    start(): void {
        this.clear();
        this.timer = setTimeout(() => this.show(), this.delay);
    }

    /** Completes and hides the bar. */
    finish(): void {
        this.clear();
        if (!this.el) return;
        const el = this.el;
        this.set(1);
        setTimeout(() => {
            el.style.opacity = '0';
            setTimeout(() => el.remove(), 200);
        }, 150);
        this.el = null;
    }

    private show(): void {
        const el = document.createElement('div');
        el.setAttribute('data-bridge-progress', '');
        Object.assign(el.style, {
            position: 'fixed',
            top: '0',
            left: '0',
            height: '2px',
            width: '100%',
            background: this.color,
            transformOrigin: 'left',
            transform: 'scaleX(0)',
            transition: 'transform 200ms ease, opacity 200ms ease',
            zIndex: '2147483647',
            pointerEvents: 'none',
        });
        document.body.appendChild(el);
        this.el = el;
        this.set(0.1);
        this.trickle = setInterval(() => this.set(this.value + (0.95 - this.value) * 0.1), 300);
    }

    private set(value: number): void {
        this.value = value;
        if (this.el) this.el.style.transform = `scaleX(${value})`;
    }

    private clear(): void {
        clearTimeout(this.timer);
        clearInterval(this.trickle);
    }
}
