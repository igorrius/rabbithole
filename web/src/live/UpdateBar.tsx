import { useEffect, useRef, useState } from "react";
import type { Api } from "../api";
import { ProgressPill } from "../layout/ProgressPill";
import type { UpdateState } from "../types";
import { checked, releaseNotes, updateNotice } from "./updateText";

const SELDOM = 5 * 60_000;
const OFTEN = 500;
/** How long a new version may take to answer before the page says that something is wrong. */
const PATIENCE = 90_000;
const LATER = "rabbithole.later";
/** How long the answer to a check stays when there is nothing newer. */
const SAID = 6_000;

interface Props {
  api: Api;
  /** The version that has made this page. */
  version: string;
  /** Saves what is not saved yet; returns what the person has to finish first, or "". */
  onLeave: () => Promise<string>;
  /** Grows with every press of the button that checks for a newer release now. */
  checks?: number;
}

const later = () => {
  try {
    return window.sessionStorage.getItem(LATER) ?? "";
  } catch {
    return "";
  }
};

/** Tells about a new release; on request it is installed and this page goes on with it. */
export function UpdateBar({ api, version, onLeave, checks = 0 }: Props) {
  const [state, setState] = useState<UpdateState | null>(null);
  const [problem, setProblem] = useState("");
  const [hidden, setHidden] = useState(later);
  /** Set from the press of the button until the new version answers. */
  const [waiting, setWaiting] = useState(false);
  /** The answer to a check the person has asked for, shown for a while. */
  const [said, setSaid] = useState("");
  const leave = useRef(onLeave);
  leave.current = onLeave;

  useEffect(() => {
    if (!checks) return;
    let gone = false;
    setProblem("");
    setSaid("Checking for a newer version…");
    api.checkUpdate().then(
      (s) => {
        if (gone) return;
        setState(s);
        setHidden(""); // asked again, so told again
        try {
          window.sessionStorage.removeItem(LATER);
        } catch {
          /* nothing was kept */
        }
        setSaid(checked(s, version));
      },
      (e) => {
        if (gone) return;
        setSaid("");
        setProblem(`Not checked: ${e instanceof Error ? e.message : String(e)}`);
      },
    );
    return () => {
      gone = true;
    };
  }, [api, version, checks]);

  useEffect(() => {
    if (!said || said.endsWith("…")) return;
    const t = setTimeout(() => setSaid(""), SAID);
    return () => clearTimeout(t);
  }, [said]);

  useEffect(() => {
    if (!problem.startsWith("Not checked")) return;
    const t = setTimeout(() => setProblem(""), SAID);
    return () => clearTimeout(t);
  }, [problem]);

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout>;
    let gone = false;
    const since = Date.now();
    const look = async () => {
      let busy = waiting;
      if (waiting || !document.hidden)
        try {
          const s = await api.update();
          if (gone) return;
          setState(s);
          busy ||= s.stage !== "";
          if (waiting && s.version !== version) {
            setWaiting(false);
            if (!(await leave.current())) window.location.reload();
            return;
          }
          if (waiting && s.stage === "") return setWaiting(false); // failed, the state tells why
        } catch {
          if (gone) return;
          if (waiting && Date.now() - since > PATIENCE) {
            setProblem("The new version does not answer: see the terminal");
            return setWaiting(false);
          }
        }
      if (!gone) timer = setTimeout(look, busy ? OFTEN : SELDOM);
    };
    const seen = () => {
      if (document.hidden || waiting) return;
      clearTimeout(timer);
      void look();
    };
    void look();
    document.addEventListener("visibilitychange", seen);
    return () => {
      gone = true;
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", seen);
    };
  }, [api, version, waiting]);

  const n = updateNotice(state, version);
  if (!n || (n.action === "update" && !waiting && n.release === hidden)) {
    const text = problem || said;
    return text ? (
      <span className="news update" role="status">
        <span className="news-text" title={text}>
          {text}
        </span>
      </span>
    ) : null;
  }
  const go = async () => {
    setProblem("");
    const first = await onLeave();
    if (first) return setProblem(first);
    if (n.action === "reload") return window.location.reload();
    try {
      await api.startUpdate();
      setWaiting(true);
    } catch (e) {
      setProblem(e instanceof Error ? e.message : String(e));
    }
  };
  const hide = () => {
    setHidden(n.release);
    try {
      window.sessionStorage.setItem(LATER, n.release);
    } catch {
      /* it is offered again after a reload */
    }
  };
  if (n.part !== undefined && !problem)
    return (
      <ProgressPill part={n.part} className="update" title={n.text}>
        {n.text}
      </ProgressPill>
    );
  const text = problem || n.text;
  return (
    <span className="news update" role="status">
      <span className="news-text" title={text}>
        {!problem && n.release && n.action === "update" && !state?.error ? (
          <a href={releaseNotes(n.release)} target="_blank" rel="noreferrer" title="What's new in this version">
            {text}
          </a>
        ) : (
          text
        )}
      </span>
      {n.action === "reload" && <button onClick={() => void go()}>Reload</button>}
      {n.action === "update" && (
        <>
          <button onClick={() => void go()} disabled={waiting} title="Installs it and starts rabbithole again at the same address. Your review stays; an answer the guide is writing now is stopped">
            Update
          </button>
          <button className="news-later" onClick={hide} title="Do not tell me about this version again" aria-label="Later">
            ×
          </button>
        </>
      )}
    </span>
  );
}
