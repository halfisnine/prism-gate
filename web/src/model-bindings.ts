import type { Model, ModelChannel, Channel } from "./contracts";
export function modelBindings(model: Model): ModelChannel[] {
  return model.channel_bindings?.length
    ? model.channel_bindings
    : model.channel_id
      ? [
          {
            association_id: model.legacy_association_id ?? "",
            channel_id: model.channel_id,
            enabled: true,
            weight: 1,
            routing_strategy: model.routing_strategy ?? "round_robin",
            routes: model.routes,
          },
        ]
      : [];
}

// A displayed share always names its request protocol; mixed-protocol candidates differ.
export function bindingShare(
  model: Model,
  channelID: string,
  channels: Channel[],
  protocol = model.protocols[0],
): number {
  const eligible = modelBindings(model).filter(
    (b) =>
      b.enabled &&
      channels.some(
        (c) =>
          c.id === b.channel_id && c.enabled && c.protocols.includes(protocol),
      ),
  );
  const weight = (b: ModelChannel) =>
    model.channel_strategy === "weighted" ? b.weight : 1;
  const total = eligible.reduce((sum, b) => sum + weight(b), 0);
  const current = eligible.find((b) => b.channel_id === channelID);
  return current && total ? (weight(current) / total) * 100 : 0;
}
