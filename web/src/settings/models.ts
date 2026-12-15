import { advice, price } from "../guide/answer";
import type { ModelCheck, ModelInfo, ModelRef, ProviderInfo } from "../types";

/** "$2.50", or "$0.075" when cents are not enough. */
const dollars = (v: number) => `$${Number.isInteger(v) || Math.abs(v * 100 - Math.round(v * 100)) > 1e-9 ? v : v.toFixed(2)}`;

/** What a model costs, for a million tokens in and out; "" when it is unknown. */
export function priceOf(m: ModelInfo): string {
  if (m.subscription) return "subscription";
  if (!m.price) return "";
  return m.price.input === 0 && m.price.output === 0 ? "free" : `${dollars(m.price.input)} / ${dollars(m.price.output)}`;
}

/** "200K" tokens, or "" when it is unknown. */
export function contextSize(tokens?: number): string {
  if (!tokens) return "";
  return tokens >= 1e6 ? `${Number((tokens / 1e6).toFixed(1))}M` : `${Math.round(tokens / 1000)}K`;
}

/** Providers that were set up. One that does not work now keeps its models: the reason is shown beside it. */
export const usable = (providers: ProviderInfo[]) => providers.filter((p) => p.status.problem !== "not-set-up");

const same = (a: ModelRef, b: ModelRef) => a.provider === b.provider && a.id === b.id;

const modelIn = (providers: ProviderInfo[], m: ModelRef) => providers.find((p) => p.id === m.provider)?.models.find((x) => x.id === m.id);

/** The name of a model, or its ID when it is not in the list. */
export const modelName = (providers: ProviderInfo[], m: ModelRef) => modelIn(providers, m)?.name ?? m.id;

export interface ModelRow {
  model: ModelRef;
  text: string;
  place: string;
  note: string;
  find: string;
  title: string;
  group?: string;
}

/** The models of all providers to choose from, those chosen lately first. */
export function modelRows(providers: ProviderInfo[], recent: ModelRef[]): ModelRow[] {
  const from = usable(providers);
  const row = (p: ProviderInfo, m: ModelInfo): ModelRow => ({
    model: { provider: p.id, id: m.id }, text: m.name, place: p.name, note: [priceOf(m), contextSize(m.context)].filter(Boolean).join(" · "), find: m.id, title: m.id,
  });
  const lately = recent.flatMap((r) => {
    const p = from.find((p) => p.id === r.provider);
    return p ? [row(p, modelIn(from, r) ?? { id: r.id, name: r.id })] : [];
  });
  const all = from.flatMap((p) => p.models.map((m) => row(p, m))).filter((r) => !lately.some((l) => same(l.model, r.model)));
  if (lately.length === 0) return all;
  return [...lately.map((r) => ({ ...r, group: "Recent" })), ...all.map((r) => ({ ...r, group: "All models" }))];
}

/** Who answers, at what price, and how much the model keeps in mind. */
export function aboutModel(providers: ProviderInfo[], ref: ModelRef): string {
  const m = modelIn(providers, ref);
  const cost = m && priceOf(m);
  const from = providers.find((p) => p.id === ref.provider);
  return [
    from?.name ?? ref.provider,
    from?.experimental && "experimental",
    cost?.includes("/") ? `${cost.replace(" / ", " in, ")} out for a million tokens` : cost,
    m?.context && `${contextSize(m.context)} context`,
  ].filter(Boolean).join(" · ");
}

/** What a check has shown, and the command that helps if it has failed. */
export function checkResult(c: ModelCheck): { ok: boolean; text: string; command?: string } {
  if (c.problem) {
    const { text, command } = advice(c.problem, c.detail);
    return { ok: false, text, command };
  }
  return { ok: true, text: `It answers: ${[`${(c.tookMs / 1000).toFixed(1)} s`, price(c.cost)].filter(Boolean).join(", ")}` };
}
