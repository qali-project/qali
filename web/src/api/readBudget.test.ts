import { expect, it, vi } from "vitest";
import { createReadBudget } from "./readBudget";

it("paces bursts of reads, refills after idle time and cancels queued work", async () => {
  vi.useFakeTimers();
  try {
    const reserve = createReadBudget();
    const ready = vi.fn();
    const controller = new AbortController();
    const requests = Array.from({ length: 10 }, () => reserve(controller.signal).then(ready));
    await vi.advanceTimersByTimeAsync(0);
    expect(ready).toHaveBeenCalledTimes(8);
    await vi.advanceTimersByTimeAsync(80);
    expect(ready).toHaveBeenCalledTimes(9);
    await vi.advanceTimersByTimeAsync(80);
    await Promise.all(requests);
    expect(ready).toHaveBeenCalledTimes(10);
    const cancelled = reserve(controller.signal);
    controller.abort();
    await expect(cancelled).rejects.toMatchObject({ name: "AbortError" });
    await vi.advanceTimersByTimeAsync(2000);
    await reserve(new AbortController().signal);
    expect(vi.getTimerCount()).toBe(0);
  } finally {
    vi.useRealTimers();
  }
});
