import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Api } from "../api";
import type { Done } from "../guide/finished";
import type { Marker } from "../types";
import { asHint, noMarkers, offAfter, toLookAt, withDone, type Markers } from "./markers";

/** Markers of the whole change; they are there once the analysis has ended, also without a result. */
export function useMarkers(api: Api, ready: boolean, onError: (e: unknown) => void) {
  const [all, setAll] = useState<Markers>(noMarkers);
  const [loaded, setLoaded] = useState(false);
  const now = useRef(all);
  now.current = all;

  const reload = useCallback(() => {
    api.markers().then((m) => {
      setAll(m);
      setLoaded(true);
    }, onError);
  }, [api, onError]);
  useEffect(() => {
    if (ready) reload();
  }, [ready, reload]);

  const finish = useCallback(
    (m: Marker, done: Done) => {
      setAll((a) => withDone(a, m.id, done || undefined));
      api.finishHint(asHint(m), done).catch((e) => {
        setAll((a) => withDone(a, m.id, m.done));
        onError(e);
      });
    },
    [api, onError],
  );

  const toggle = useCallback(
    (kind: string) => {
      const before = now.current.kinds;
      const off = offAfter(before, kind);
      setAll((a) => ({ ...a, kinds: a.kinds.map((k) => ({ ...k, on: !off.includes(k.id) })) }));
      api.setMarkers(off).catch((e) => {
        setAll((a) => ({ ...a, kinds: before }));
        onError(e);
      });
    },
    [api, onError],
  );

  const open = useMemo(() => toLookAt(all), [all]);
  return { all, open, loaded, finish, toggle, reload };
}
