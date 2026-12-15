// useApiAction runs a request that changes something, showing a toast when it fails or has something to say.
export function useApiAction() {
  const toast = useToast();
  const pending = ref(false);

  async function run<T>(request: () => Promise<T>, success?: string): Promise<T | undefined> {
    pending.value = true;
    try {
      const result = await request();
      if (success) {
        toast.add({ title: success, color: "success", icon: "i-lucide-check" });
      }
      return result;
    } catch (error) {
      if (errorStatus(error) === 401) {
        useAuth().login();
        return undefined;
      }
      toast.add({ title: errorMessage(error), color: "error", icon: "i-lucide-circle-alert" });
      return undefined;
    } finally {
      pending.value = false;
    }
  }

  return { run, pending };
}
