import type { GuideEvent } from "../types";

/** Reads server-sent events from the body of a response. */
export async function readEvents(body: ReadableStream<Uint8Array>, on: (e: GuideEvent) => void): Promise<void> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let rest = "";
  for (;;) {
    const { done, value } = await reader.read();
    rest += decoder.decode(value, { stream: !done });
    const lines = rest.split("\n");
    rest = lines.pop()!;
    for (const l of lines) if (l.startsWith("data: ")) on(JSON.parse(l.slice(6)) as GuideEvent);
    if (done) return;
  }
}
