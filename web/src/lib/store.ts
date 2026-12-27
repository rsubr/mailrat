import { useSyncExternalStore } from 'react';

/** A minimal external store: set() shallow-merges and notifies subscribers. */
export function createStore<S extends object>(initial: S) {
  let state = initial;
  const subs = new Set<() => void>();
  const subscribe = (fn: () => void) => { subs.add(fn); return () => { subs.delete(fn); }; };
  return {
    get: () => state,
    set(patch: Partial<S> | ((s: S) => Partial<S>)) {
      state = { ...state, ...(typeof patch === 'function' ? patch(state) : patch) };
      subs.forEach((fn) => fn());
    },
    use<R>(select: (s: S) => R): R {
      return useSyncExternalStore(subscribe, () => select(state));
    },
  };
}
