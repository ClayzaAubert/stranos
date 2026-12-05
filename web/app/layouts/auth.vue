<template>
  <div class="relative grid min-h-dvh place-items-center overflow-hidden bg-black px-4 py-10">
    <div aria-hidden="true" class="pointer-events-none absolute inset-0 bg-[radial-gradient(70%_55%_at_50%_-10%,rgba(0,112,243,0.22),transparent_70%)]" />
    <div aria-hidden="true" class="pointer-events-none absolute inset-x-0 top-0 h-px bg-gradient-to-r from-transparent via-white/15 to-transparent" />
    <div class="relative w-full flex justify-center">
      <slot />
    </div>
  </div>
</template>
