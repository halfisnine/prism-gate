import type { Model, ModelChannel } from "./contracts";
export function modelBindings(model: Model): ModelChannel[] {
  return model.channel_bindings?.length
    ? model.channel_bindings
    : model.channel_id
      ? [
          {
            association_id: "",
            channel_id: model.channel_id,
            enabled: true,
            weight: 1,
            routing_strategy: model.routing_strategy ?? "round_robin",
            routes: model.routes,
          },
        ]
      : [];
}
