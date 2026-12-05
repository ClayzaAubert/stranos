<script setup lang="ts">
const { t, locale, locales, setLocale } = useI18n()
const { user, logout } = useSession()
const route = useRoute()

const mobileOpen = ref(false)
watch(() => route.fullPath, () => { mobileOpen.value = false })

const nav = computed(() => {
  const items = [
    { label: t('nav.projects'), to: '/', icon: 'i-lucide-layers' },
    { label: t('nav.newProject'), to: '/projects/new', icon: 'i-lucide-plus' },
  ]
  if (user.value?.role === 'admin') {
    items.push({ label: t('nav.setup'), to: '/setup', icon: 'i-lucide-shield-check' })
  }
  return items
})

const availableLocales = computed(() =>
  (locales.value as Array<{ code: string; name?: string }>).map(l => ({ label: l.name || l.code, value: l.code })),
)

async function onLocale(value: string) {
  await setLocale(value as 'en' | 'id')
}
</script>

<template>
  <header class="sticky top-0 z-40 border-b border-white/10 bg-black/80 backdrop-blur">
    <div class="mx-auto flex h-14 max-w-7xl items-center gap-4 px-4 sm:px-6">
      <NuxtLink to="/" aria-label="Stranos" class="group flex items-center gap-2.5 font-semibold tracking-tight text-white">
        <img src="/logo-mark.svg" alt="" width="28" height="28" class="size-7 transition group-hover:opacity-90">
        <span class="hidden text-[15px] sm:inline">Stranos</span>
      </NuxtLink>

      <nav class="hidden items-center gap-1 md:flex" aria-label="Main">
        <NuxtLink
          v-for="item in nav"
          :key="item.to"
          :to="item.to"
          class="rounded-md px-3 py-1.5 text-sm text-gray-400 transition hover:bg-white/5 hover:text-white"
          active-class="bg-white/[0.07] text-white"
        >
          {{ item.label }}
        </NuxtLink>
      </nav>

      <div class="ml-auto flex items-center gap-2">
        <USelect
          :model-value="locale"
          :items="availableLocales"
          size="xs"
          color="neutral"
          variant="ghost"
          class="w-24"
          :aria-label="t('common.language')"
          @update:model-value="onLocale"
        />
        <UDropdownMenu
          :items="[
            [
              { label: user?.login || '', type: 'label' },
              { label: t('nav.settings'), icon: 'i-lucide-settings', to: '/setup' },
            ],
            [{ label: t('nav.logout'), icon: 'i-lucide-log-out', onSelect: logout }],
          ]"
        >
          <UButton color="neutral" variant="ghost" class="gap-2 px-2">
            <UAvatar :src="user?.avatar_url || '/avatar.png'" :alt="user?.login" size="xs" />
            <span class="hidden text-sm text-gray-300 sm:inline">{{ user?.login }}</span>
          </UButton>
        </UDropdownMenu>
        <UButton
          class="md:hidden"
          color="neutral"
          variant="ghost"
          icon="i-lucide-menu"
          :aria-label="t('nav.menu')"
          @click="() => { mobileOpen = !mobileOpen }"
        />
      </div>
    </div>

    <nav v-if="mobileOpen" class="border-t border-white/10 px-4 py-2 md:hidden" aria-label="Mobile">
      <NuxtLink
        v-for="item in nav"
        :key="item.to"
        :to="item.to"
        class="flex items-center gap-3 rounded-md px-3 py-2 text-sm text-gray-300 hover:bg-white/5 hover:text-white"
        active-class="bg-white/10 text-white"
      >
        <UIcon :name="item.icon" class="size-4" />
        {{ item.label }}
      </NuxtLink>
    </nav>
  </header>
</template>
