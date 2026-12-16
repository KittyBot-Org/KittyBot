import type { Shard } from "./types";

export type ShardState = "ready" | "starting" | "down";

export function shardState(shard: Shard): ShardState {
  if (shard.no_bot) return "down";
  const status = shard.status.toLowerCase();
  if (status === "ready") return "ready";
  if (/(connect|identif|resum|wait|start)/.test(status) && !status.includes("disconnect")) return "starting";
  return "down";
}
