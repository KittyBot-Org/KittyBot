import type { Me } from "~/utils/types";

// useAuth knows who is logged in. me is null when nobody is, and undefined until the first answer.
export function useAuth() {
  const me = useState<Me | null | undefined>("me", () => undefined);
  const loading = useState<Promise<void> | null>("me-loading", () => null);

  function refresh(): Promise<void> {
    if (!loading.value) {
      loading.value = $fetch<Me | null>("/api/me")
        .then((value) => {
          me.value = value ?? null;
        })
        .catch(() => {
          me.value = null;
        })
        .finally(() => {
          loading.value = null;
        });
    }
    return loading.value;
  }

  // ready waits for the first answer.
  async function ready(): Promise<Me | null> {
    if (me.value === undefined) {
      await refresh();
    }
    return me.value ?? null;
  }

  function login(path?: string) {
    window.location.href = loginURL(path ?? useRoute().fullPath);
  }

  async function logout() {
    await $fetch("/auth/logout", { method: "POST" }).catch(() => {});
    me.value = null;
    await navigateTo("/");
  }

  return { me, refresh, ready, login, logout };
}
