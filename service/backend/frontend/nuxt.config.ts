// The website is a static single page app: `nuxt generate` builds it into .output/public,
// which the Go backend embeds and serves next to its API (see embed.go).
const backend = process.env.KITTYBOT_BACKEND_URL || "http://127.0.0.1:8080";

export default defineNuxtConfig({
  ssr: false,
  // The same code builds the same files, so the workflow can tell whether the backend changed by its binary. Nuxt
  // otherwise stamps a random build id into every page.
  buildId: "kittybot",
  experimental: {
    // The app manifest (_nuxt/builds/latest.json) checks for new deployments, which a static single page app doesn't
    // need. It would also be cached forever with the rest of _nuxt/.
    appManifest: false,
  },
  compatibilityDate: "2026-01-01",
  modules: ["@nuxt/ui"],
  css: ["~/assets/css/main.css"],
  devtools: { enabled: false },
  ui: {
    // The fonts ship in public/fonts, so builds don't download any.
    fonts: false,
  },
  icon: {
    // There is no Nitro server in a static build to serve icons from, so bundle the used ones. The dev server has one,
    // which serves icons as they are first used, so new icons show up without a restart.
    provider: process.env.NODE_ENV === "development" ? "server" : "none",
    // Off /api, which the dev server forwards to the backend.
    localApiEndpoint: "/_nuxt_icon",
    clientBundle: {
      // Also scan TypeScript, where icon names like the music services' logos live in tables.
      scan: { globInclude: ["**/*.{vue,ts}"], globExclude: ["node_modules", ".nuxt", ".output", "dist"] },
      sizeLimitKb: 1024,
    },
  },
  colorMode: {
    preference: "dark",
  },
  nitro: {
    preset: "static",
    hooks: {
      // Nuxt writes the build time into each page as prerenderedAt, which a single page app doesn't use. Zeroing it
      // keeps builds of the same code identical. Should the format change, the backend just deploys more often.
      "prerender:generate"(route) {
        route.contents = route.contents?.replace(/("prerenderedAt":1,"serverRendered":2\},)\d+/, (_, head: string) => `${head}0`);
      },
    },
  },
  app: {
    head: {
      title: "KittyBot",
      htmlAttrs: { lang: "en" },
      meta: [
        { name: "viewport", content: "width=device-width, initial-scale=1" },
        { name: "description", content: "KittyBot is a free Discord bot with music, tags, moderation and more." },
        { name: "theme-color", content: "#5c5fea" },
        { property: "og:title", content: "KittyBot" },
        { property: "og:description", content: "A free Discord bot with music, tags, moderation and more." },
        // Link previews need the image's full address; Discord and Twitter skip relative ones.
        { property: "og:image", content: "https://kittybot.de/SocialMediaPreview.png" },
        { property: "og:image:width", content: "1200" },
        { property: "og:image:height", content: "630" },
        { property: "og:url", content: "https://kittybot.de" },
        { name: "twitter:card", content: "summary_large_image" },
        { name: "twitter:image", content: "https://kittybot.de/SocialMediaPreview.png" },
      ],
      link: [
        { rel: "icon", type: "image/png", href: "/favicon.png" },
        // Every page uses both fonts right away, and the browser would only find them in the stylesheet.
        { rel: "preload", as: "font", type: "font/woff2", href: "/fonts/Quicksand-Medium.woff2", crossorigin: "" },
        { rel: "preload", as: "font", type: "font/woff2", href: "/fonts/Bungee-Regular.woff2", crossorigin: "" },
      ],
    },
  },
  vite: {
    server: {
      // `npm run dev` talks to the Go backend for everything that isn't the website.
      proxy: {
        "/api": { target: backend, changeOrigin: false },
        "/auth": { target: backend, changeOrigin: false },
        "/invite": { target: backend, changeOrigin: false },
        "/support": { target: backend, changeOrigin: false },
        "/webhooks": { target: backend, changeOrigin: false },
      },
    },
  },
});
