import { useEffect, useState } from 'react'

export interface Polled<T> {
  data: T | undefined
  error: string | undefined
}

/** Calls fn now and every intervalMs; re-subscribes when deps change. */
export function usePolling<T>(fn: (signal: AbortSignal) => Promise<T>, intervalMs: number, deps: unknown[]): Polled<T> {
  const [state, setState] = useState<Polled<T>>({ data: undefined, error: undefined })

  useEffect(() => {
    const ctrl = new AbortController()
    const tick = () =>
      fn(ctrl.signal)
        .then((data) => setState({ data, error: undefined }))
        .catch((err: unknown) => {
          if (ctrl.signal.aborted) return
          setState((s) => ({ data: s.data, error: err instanceof Error ? err.message : String(err) }))
        })
    tick()
    const id = setInterval(tick, intervalMs)
    return () => {
      ctrl.abort()
      clearInterval(id)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- caller supplies deps
  }, deps)

  return state
}
