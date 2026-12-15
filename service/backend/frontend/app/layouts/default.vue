<script setup lang="ts">
import type { DropdownMenuItem, NavigationMenuItem } from "@nuxt/ui";

const { me, login, logout } = useAuth();
const { data: config } = useSiteConfig();

const links = computed<NavigationMenuItem[]>(() => {
  const items: NavigationMenuItem[] = [
    { label: "Home", to: "/", icon: "i-lucide-house", exact: true },
    { label: "Commands", to: "/commands", icon: "i-lucide-terminal" },
    { label: "Player", to: "/player", icon: "i-lucide-disc-3" },
    { label: "Dashboard", to: "/guilds", icon: "i-lucide-layout-dashboard" },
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
    <UHeader to="/" title="KittyBot">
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
        <UNavigationMenu :items="links" orientation="vertical" class="-mx-2.5" />
      </template>
    </UHeader>

    <UMain class="flex-1">
      <slot />
    </UMain>

    <UFooter>
      <template #left>
        <p class="text-sm text-muted">KittyBot · free and open source</p>
      </template>
      <template #right>
        <UButton to="/privacy" label="Privacy" color="neutral" variant="ghost" size="sm" />
        <UButton v-if="config?.support_invite" to="/support" external label="Support" color="neutral" variant="ghost" size="sm" icon="i-simple-icons-discord" />
        <UButton v-if="config?.source_url" :to="config.source_url" target="_blank" label="Source" color="neutral" variant="ghost" size="sm" icon="i-simple-icons-github" />
      </template>
    </UFooter>
  </div>
</template>
