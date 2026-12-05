<template>
  <div class="min-h-dvh bg-black">
    <TopBar />
    <main class="mx-auto max-w-7xl px-4 py-6 sm:px-6 sm:py-8">
      <slot />
    </main>
    <footer class="mx-auto max-w-7xl px-4 pb-8 text-xs text-gray-400 sm:px-6">
      Stranos · self-hosted deploys
    </footer>
  </div>
</template>
