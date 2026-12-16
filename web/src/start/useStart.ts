import { useEffect, useState } from "react";
import type { Api } from "../api";
import type { Companion, RatedFunction } from "../types";

export interface Start {
  /** null until the code is analyzed. */
  functions: RatedFunction[] | null;
  companions: Companion[];
}

/** What to read first. markers changes when the reviewer deals with one: that can change the order. */
export function useStart(api: Api, ready: boolean, markers: number, onError: (e: unknown) => void): Start {
  const [functions, setFunctions] = useState<RatedFunction[] | null>(null);
  const [companions, setCompanions] = useState<Companion[]>([]);
  useEffect(() => {
    if (!ready) return;
    let late = false;
    // A click on "Dismiss" is saved at the same time, so the answer comes a moment after it.
    const t = setTimeout(() => api.start().then((f) => late || setFunctions(f), onError), functions ? 400 : 0);
    return () => {
      late = true;
      clearTimeout(t);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [api, ready, markers, onError]);
  useEffect(() => {
    api.companions().then(setCompanions, () => {}); // a hint, not worth an error
  }, [api]);
  return { functions, companions };
}
