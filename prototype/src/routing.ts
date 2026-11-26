import type {
  Channel,
  KeyState,
  Model,
  ModelRoute,
  PoolKey,
  Protocol,
} from "./data";

export function routeExclusion(
  route: ModelRoute,
  channel: Channel | undefined,
  protocol: Protocol,
  keys: PoolKey[],
  states: Record<string, KeyState>,
  weighted = false,
): string {
  if (!route.enabled) return "路由已关闭";
  if (!channel) return "渠道不存在";
  if (!channel.enabled) return "渠道已关闭";
  if (!channel.protocols.includes(protocol)) return `渠道不支持 ${protocol}`;
  if (weighted && (!Number.isSafeInteger(route.weight) || route.weight < 1))
    return "权重无效";
  if (!keys.some((k) => k.channelId === channel.id && states[k.id]?.enabled))
    return "渠道没有启用的 Key";
  return "";
}

// Deterministic local preview. The gateway and shared state are not invoked.
export function previewRouting(
  model: Model,
  protocol: Protocol,
  channels: Channel[],
  keys: PoolKey[],
  states: Record<string, KeyState>,
  count: number,
) {
  const routes = model.routes.filter(
    (r) =>
      !routeExclusion(
        r,
        channels.find((c) => c.id === model.channelId),
        protocol,
        keys,
        states,
        model.routingStrategy === "weighted",
      ),
  );
  const scores = routes.map(() => 0);
  const totalWeight = routes.reduce(
    (sum, r) => sum + (model.routingStrategy === "weighted" ? r.weight : 1),
    0,
  );
  const counts: Record<string, number> = Object.fromEntries(
    routes.map((r) => [r.id, 0]),
  );
  const sequence: string[] = [];
  for (let i = 0; i < count && routes.length; i++) {
    let selected = i % routes.length;
    if (model.routingStrategy === "weighted") {
      for (let j = 0; j < routes.length; j++) scores[j] += routes[j].weight;
      selected = scores.reduce(
        (best, score, j) => (score > scores[best] ? j : best),
        0,
      );
      scores[selected] -= totalWeight;
    }
    const route = routes[selected];
    counts[route.id]++;
    sequence.push(route.id);
  }
  return { routes, counts, sequence, totalWeight };
}
