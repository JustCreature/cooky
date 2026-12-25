/** Keeps one Server-Sent Events connection open and tells listeners when data changed. */
export interface LiveOptions {
  open: () => EventSource;
  retryMs?: number;
}

type Listener = () => void;

export class Live {
  connected = false;
  private source: EventSource | null = null;
  private retry: ReturnType<typeof setTimeout> | undefined;
  private readonly statusListeners = new Set<Listener>();
  private readonly dataListeners = new Set<(type: string) => void>();

  constructor(private readonly options: LiveOptions) {}

  /** Opens a fresh connection. Also call it when the tab wakes up: a suspended stream can look open but be dead. */
  connect = () => {
    clearTimeout(this.retry);
    this.source?.close();
    const source = this.options.open();
    this.source = source;
    source.onmessage = (message: MessageEvent<string>) => {
      const { type } = JSON.parse(message.data) as { type: string };
      if (type === "connected") this.setConnected(true);
      this.notify(type);
    };
    source.onerror = () => {
      source.close();
      this.setConnected(false);
      clearTimeout(this.retry);
      this.retry = setTimeout(this.connect, this.options.retryMs ?? 3000);
    };
  };

  /** Tells listeners that data of this type changed. */
  notify = (type: string) => {
    for (const listener of this.dataListeners) listener(type);
  };

  /** Called with the event type. "connected" means anything may have changed while offline. */
  onEvent = (listener: (type: string) => void) => {
    this.dataListeners.add(listener);
    return () => void this.dataListeners.delete(listener);
  };

  onStatus = (listener: Listener) => {
    this.statusListeners.add(listener);
    return () => void this.statusListeners.delete(listener);
  };

  /** Ends the connection and any planned retry. connect() starts again. */
  close = () => {
    clearTimeout(this.retry);
    this.source?.close();
    this.source = null;
    this.setConnected(false);
  };

  private setConnected(connected: boolean) {
    if (this.connected === connected) return;
    this.connected = connected;
    for (const listener of this.statusListeners) listener();
  }
}
