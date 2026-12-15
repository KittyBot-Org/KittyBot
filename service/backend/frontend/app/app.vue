<script setup lang="ts">
const auth = useAuth();
// Who is logged in decides the header, so ask once on load.
auth.refresh();
</script>

<template>
  <UApp :toaster="{ position: 'bottom-right' }">
    <NuxtLayout>
      <NuxtPage />
    </NuxtLayout>
  </UApp>
</template>
