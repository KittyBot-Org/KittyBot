import type { InjectionKey, Ref } from "vue";
import type { Guild } from "~/utils/types";

export const guildKey: InjectionKey<Ref<Guild>> = Symbol("guild");

// useGuild returns the guild the dashboard page is about, which pages/guilds/[id].vue loads.
export function useGuild(): Ref<Guild> {
  const guild = inject(guildKey);
  if (!guild) {
    throw new Error("useGuild is only available below pages/guilds/[id].vue");
  }
  return guild;
}

// accessAtLeast compares access levels.
export function accessAtLeast(access: Guild["access"], min: Guild["access"]): boolean {
  const order = ["none", "member", "moderator", "admin"];
  return order.indexOf(access) >= order.indexOf(min);
}
