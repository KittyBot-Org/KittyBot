<script setup lang="ts">
useHead({ title: "Privacy · KittyBot" });
const { data: config } = useSiteConfig();

// Keep this in step with what the bot and backend actually store (internal/db/migrations).
const updated = "December 15, 2026";

const aboutYou = [
  { icon: "i-lucide-heart", title: "Music", text: "Your liked songs, your playlists, saved filters, and the last 10 songs you played, so you can find them again." },
  { icon: "i-lucide-vote", title: "Votes", text: "When your vote for KittyBot on a bot list runs out, so you get the voter perks until then." },
  { icon: "i-lucide-log-in", title: "Website login", text: "Your Discord user id and the tokens Discord gives the website to list your servers. A login ends after 30 days or when you log out." },
];

const aboutServers = [
  { icon: "i-lucide-settings", title: "Settings", text: "The announcement and moderation channels, join and leave messages, the DJ role and which features are on." },
  { icon: "i-lucide-tags", title: "Tags", text: "Each tag's name and content, who created it, and when." },
  { icon: "i-lucide-shield", title: "Reports", text: "Who reported whom, the reason, the reported message's link, and what moderators did about it. For AutoMod hits, the rule and the matched keyword." },
  { icon: "i-lucide-users", title: "Role saver", text: "The roles of members who leave, if the server turned on the role saver, so they get them back when they return." },
];

const notStored = [
  "The content of your messages. KittyBot doesn't have access to it.",
  "Anything said in voice channels. KittyBot only plays audio, it never listens.",
  "Your email address, or anything else from your Discord account beyond your user id.",
];
</script>

<template>
  <UContainer class="max-w-3xl py-10">
    <h1 class="text-3xl font-semibold">Privacy</h1>
    <p class="mt-1 text-sm text-muted">Last updated {{ updated }}</p>

    <p class="mt-6 leading-relaxed">
      KittyBot stores only what its features need to work. It doesn't sell your data, show ads or track you across the web.
      This page lists everything it keeps.
    </p>

    <div class="mt-10 space-y-10 leading-relaxed">
      <section>
        <h2 class="mb-4 text-xl font-semibold">About you</h2>
        <div class="grid gap-3 sm:grid-cols-2">
          <UCard v-for="item in aboutYou" :key="item.title" variant="subtle">
            <div class="flex items-center gap-2 font-medium">
              <UIcon :name="item.icon" class="size-4 text-primary" />
              {{ item.title }}
            </div>
            <p class="mt-1 text-sm text-muted">{{ item.text }}</p>
          </UCard>
        </div>
      </section>

      <section>
        <h2 class="mb-4 text-xl font-semibold">About servers</h2>
        <div class="grid gap-3 sm:grid-cols-2">
          <UCard v-for="item in aboutServers" :key="item.title" variant="subtle">
            <div class="flex items-center gap-2 font-medium">
              <UIcon :name="item.icon" class="size-4 text-primary" />
              {{ item.title }}
            </div>
            <p class="mt-1 text-sm text-muted">{{ item.text }}</p>
          </UCard>
        </div>
        <p class="mt-3 text-sm text-muted">
          Server admins see their server's settings and tags on this website, and moderators see its reports.
        </p>
      </section>

      <section>
        <h2 class="mb-2 text-xl font-semibold">What KittyBot doesn't store</h2>
        <ul class="list-disc space-y-1 pl-6">
          <li v-for="item in notStored" :key="item">{{ item }}</li>
        </ul>
      </section>

      <section>
        <h2 class="mb-2 text-xl font-semibold">Who else is involved</h2>
        <ul class="list-disc space-y-1 pl-6">
          <li><strong>Discord</strong> delivers everything between you and KittyBot, under <a href="https://discord.com/privacy" target="_blank" rel="noopener" class="text-primary hover:underline">Discord's privacy policy</a>.</li>
          <li><strong>Music sources</strong> like YouTube or SoundCloud get your song searches and links when KittyBot looks them up. They see KittyBot's server, not you.</li>
          <li><strong>Bot lists</strong> like top.gg tell KittyBot when you vote. What they store is up to them.</li>
        </ul>
        <p class="mt-2">Nobody else gets your data.</p>
      </section>

      <section>
        <h2 class="mb-2 text-xl font-semibold">Logs</h2>
        <p>KittyBot keeps technical logs to find and fix bugs. They can contain user, server and channel ids, and are deleted after a short time.</p>
      </section>

      <section>
        <h2 class="mb-2 text-xl font-semibold">Deleting your data</h2>
        <p>You can delete most of it yourself:</p>
        <ul class="mt-2 list-disc space-y-1 pl-6">
          <li>Liked songs in the <code>/liked-songs</code> menu, playlists in the <code>/playlist</code> menu, and saved filters in the filter editor of the web player.</li>
          <li>Your website login by logging out.</li>
          <li>Tags and reports, if you are an admin or moderator, here on the website, in the <code>/tags</code> menu, or with <code>/mod delete-reports</code>.</li>
        </ul>
        <p class="mt-2">
          For anything else, like your play history or a server's settings, ask us on the
          <NuxtLink v-if="config?.support_invite" to="/support" external class="text-primary hover:underline">support server</NuxtLink>
          <span v-else>support server</span>
          and we'll delete it.
        </p>
      </section>

      <section v-if="config?.source_url">
        <h2 class="mb-2 text-xl font-semibold">Check for yourself</h2>
        <p>
          KittyBot is open source. The
          <a :href="config.source_url" target="_blank" rel="noopener" class="text-primary hover:underline">source code</a>
          shows exactly what it stores and why.
        </p>
      </section>
    </div>
  </UContainer>
</template>
