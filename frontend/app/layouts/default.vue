<script setup lang="ts">
import type { DropdownMenuItem, NavigationMenuItem } from "@nuxt/ui";

const { me, login, logout } = useAuth();
const { data: config } = useSiteConfig();
const route = useRoute();

// A server's pages belong to their list's link, which the router doesn't see as their parent.
const within = (path: string) => route.path === path || route.path.startsWith(`${path}/`);

const links = computed<NavigationMenuItem[]>(() => {
  const items: NavigationMenuItem[] = [
    { label: "Home", to: "/", icon: "i-lucide-house", exact: true },
    { label: "Commands", to: "/commands", icon: "i-lucide-terminal" },
    { label: "Player", to: "/player", icon: "i-lucide-disc-3", active: within("/player") },
    { label: "Dashboard", to: "/guilds", icon: "i-lucide-layout-dashboard", active: within("/guilds") },
    { label: "Status", to: "/status", icon: "i-lucide-activity" },
  ];
  if (me.value?.dev) {
    items.push({ label: "Dev", to: "/dev", icon: "i-lucide-wrench" });
  }
  return items;
});

const userMenu = computed<DropdownMenuItem[][]>(() => [
  [{ label: me.value?.user.name ?? "", type: "label", avatar: { src: me.value?.user.avatar_url } }],
  [
    { label: "Your servers", icon: "i-lucide-server", to: "/guilds" },
    { label: "Log out", icon: "i-lucide-log-out", onSelect: () => logout() },
  ],
]);
</script>

<template>
  <div class="flex min-h-screen flex-col">
    <!-- On phones the menu is a panel as tall as its links, over the dimmed page. It repeats the header, so it must not
         slide in, or the header would move with it. -->
    <UHeader
      to="/"
      title="KittyBot"
      mode="slideover"
      :menu="{ side: 'top' }"
      :ui="{
        overlay: 'bg-black/60',
        content: 'rounded-b-2xl shadow-xl data-[state=open]:animate-none data-[state=closed]:animate-none',
        body: 'p-3 sm:p-4',
      }"
    >
      <template #title>
        <span class="flex items-center gap-2">
          <KittyLogo class="size-8" />
          <span class="font-display text-lg text-primary">KittyBot</span>
        </span>
      </template>

      <UNavigationMenu :items="links" />

      <template #right>
        <UColorModeButton />
        <UButton v-if="me === null" label="Log in" icon="i-simple-icons-discord" @click="login()" />
        <UDropdownMenu v-else-if="me" :items="userMenu">
          <UButton color="neutral" variant="ghost" :avatar="{ src: me.user.avatar_url, alt: me.user.name }" :label="me.user.name" class="max-sm:[&>span:last-child]:hidden" />
        </UDropdownMenu>
      </template>

      <template #body>
        <UNavigationMenu
          :items="links"
          orientation="vertical"
          :ui="{
            list: 'space-y-1',
            link: 'min-h-12 gap-3 px-3 text-base before:rounded-lg data-active:before:bg-primary/10 data-active:after:absolute data-active:after:start-0 data-active:after:inset-y-3 data-active:after:w-1 data-active:after:rounded-full data-active:after:bg-primary',
            linkLeadingIcon: 'size-6',
          }"
        />
      </template>
    </UHeader>

    <UMain class="flex-1">
      <slot />
    </UMain>

    <UFooter>
      <template #left>
        <div class="flex flex-wrap items-center justify-center gap-x-3 gap-y-1">
          <p class="text-sm text-muted">KittyBot · free and open source</p>
          <UButton to="https://ko-fi.com/topi3141" target="_blank" label="Donate" variant="soft" size="sm" icon="i-simple-icons-kofi" />
        </div>
      </template>
      <template #right>
        <UButton to="/privacy" label="Privacy" color="neutral" variant="ghost" size="sm" />
        <UButton v-if="config?.support_invite" to="/support" external label="Support" color="neutral" variant="ghost" size="sm" icon="i-simple-icons-discord" />
        <UButton v-if="config?.source_url" :to="config.source_url" target="_blank" label="Source" color="neutral" variant="ghost" size="sm" icon="i-simple-icons-github" />
      </template>
    </UFooter>
  </div>
</template>
