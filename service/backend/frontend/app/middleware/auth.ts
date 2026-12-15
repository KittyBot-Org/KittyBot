// auth sends visitors who aren't logged in to Discord's login first.
export default defineNuxtRouteMiddleware(async (to) => {
  const me = await useAuth().ready();
  if (!me) {
    window.location.href = loginURL(to.fullPath);
    return abortNavigation();
  }
});
