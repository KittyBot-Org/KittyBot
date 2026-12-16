// auth sends visitors who aren't logged in to Discord's login first.
export default defineNuxtRouteMiddleware(async (to) => {
  const me = await useAuth().ready();
  if (!me) {
    // The browser may keep this half-loaded page and show it again on "back", so load it properly then.
    window.addEventListener("pageshow", (event) => event.persisted && window.location.reload(), { once: true });
    // Unlike aborting the navigation, this doesn't show the 404 page until the browser is gone.
    return navigateTo(loginURL(to.fullPath), { external: true });
  }
});
