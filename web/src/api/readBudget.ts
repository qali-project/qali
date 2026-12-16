// A single tab can mount several lists at once. Leave part of the shared
// server budget for mutations, navigation, assets and other clients.
export function createReadBudget() {
  const burst = 8;
  const intervalMs = 80;
  let next = 0;

  return async (signal: AbortSignal) => {
    signal.throwIfAborted();
    const now = performance.now();
    const slot = Math.max(now, next);
    next = slot + intervalMs;
    const delay = slot - now - (burst - 1) * intervalMs;
    if (delay <= 0) return;
    await new Promise<void>((resolve) => {
      const abort = () => {
        clearTimeout(timer);
        resolve();
      };
      const timer = setTimeout(() => {
        signal.removeEventListener("abort", abort);
        resolve();
      }, delay);
      signal.addEventListener("abort", abort, { once: true });
    });
    signal.throwIfAborted();
  };
}
