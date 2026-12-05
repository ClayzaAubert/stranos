<script setup lang="ts">
import type { BuildConfig, Project } from '~/types/api'
import { ApiError } from '~/composables/useApi'

const route = useRoute()
const router = useRouter()
const id = computed(() => String(route.params.id))
const { t } = useI18n()
const toast = useToast()
const { loadInfo } = useSession()

const project = ref<Project | null>(null)
const loading = ref(true)
const saving = ref(false)
const deleting = ref(false)
const errorMessage = ref('')
const deleteOpen = ref(false)
const confirmSlug = ref('')

const form = reactive({
  name: '',
  production_branch: '',
  autoPromote: false,
  framework: '',
  nodeVersion: '',
  installCommand: '',
  buildCommand: '',
  outputDir: '',
  memoryMB: 512,
  cpuPercent: 100,
})

const frameworks = ['nextjs', 'nuxt', 'static', 'go']

async function load() {
  loading.value = true
  try {
    const p = await useApi()<Project>(`/api/v1/projects/${id.value}`)
    project.value = p
    form.name = p.name
    form.production_branch = p.production_branch
    form.autoPromote = p.auto_promote
    form.framework = p.framework
    form.nodeVersion = p.build_config.node_version || ''
    form.installCommand = p.build_config.install_command || ''
    form.buildCommand = p.build_config.build_command || ''
    form.outputDir = p.build_config.output_dir || ''
    form.memoryMB = p.build_config.memory_mb || 512
    form.cpuPercent = p.build_config.cpu_percent || 100
  } catch (e) {
    errorMessage.value = e instanceof ApiError ? e.message : t('common.error')
  } finally {
    loading.value = false
  }
}

onMounted(async () => {
  await Promise.all([load(), loadInfo()])
})

function buildConfig(): BuildConfig {
  return {
    node_version: form.nodeVersion || undefined,
    install_command: form.installCommand || undefined,
    build_command: form.buildCommand || undefined,
    output_dir: form.outputDir || undefined,
    memory_mb: form.memoryMB || undefined,
    cpu_percent: form.cpuPercent || undefined,
  }
}

async function save() {
  saving.value = true
  try {
    const updated = await useApi()<Project>(`/api/v1/projects/${id.value}`, {
      method: 'PATCH',
      body: {
        name: form.name.trim(),
        production_branch: form.production_branch.trim(),
        auto_promote: form.autoPromote,
        framework: form.framework,
        build_config: buildConfig(),
      },
    })
    project.value = updated
    toast.add({ title: t('settings.saved'), color: 'success' })
  } finally {
    saving.value = false
  }
}

async function destroy() {
  if (!project.value || confirmSlug.value !== project.value.slug) return
  deleting.value = true
  try {
    await useApi()(`/api/v1/projects/${id.value}`, {
      method: 'DELETE',
      body: { confirm: confirmSlug.value },
    })
    toast.add({ title: t('settings.deleted'), color: 'success' })
    await router.push('/')
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <div>
    <div v-if="loading" class="space-y-4">
      <USkeleton class="h-8 w-56" />
      <USkeleton class="h-64" />
    </div>

    <UAlert v-else-if="errorMessage" color="error" variant="subtle" :title="t('common.error')" :description="errorMessage" />

    <template v-else-if="project">
      <h1 class="text-2xl font-semibold tracking-tight text-white">{{ project.name }}</h1>
      <p class="mono mt-1 text-sm text-gray-400">{{ project.repo.full_name }}</p>

      <ProjectTabs :project-id="id" class="mt-4" />

      <form class="mt-6 max-w-3xl space-y-6" @submit.prevent="save">
        <section class="rounded-xl border border-white/10 bg-white/[0.02] p-5">
          <h2 class="font-medium text-white">{{ t('settings.general') }}</h2>
          <div class="mt-4 grid gap-4 sm:grid-cols-2">
            <UFormField :label="t('settings.name')">
              <UInput v-model="form.name" class="w-full" required />
            </UFormField>
            <UFormField :label="t('settings.slug')" :help="t('settings.slugLocked')">
              <UInput :model-value="project.slug" class="mono w-full" disabled />
            </UFormField>
            <UFormField :label="t('settings.branch')">
              <UInput v-model="form.production_branch" class="mono w-full" required />
            </UFormField>
            <UFormField :label="t('settings.framework')">
              <USelect
                v-model="form.framework"
                :items="frameworks.map(f => ({ label: f, value: f }))"
                :aria-label="t('settings.framework')"
                class="w-full"
              />
            </UFormField>
          </div>
          <div class="mt-4">
            <USwitch v-model="form.autoPromote" :label="t('settings.autoPromote')" />
          </div>
        </section>

        <section class="rounded-xl border border-white/10 bg-white/[0.02] p-5">
          <h2 class="font-medium text-white">{{ t('settings.build') }}</h2>
          <div class="mt-4 grid gap-4 sm:grid-cols-2">
            <UFormField :label="t('new.nodeVersion')">
              <UInput v-model="form.nodeVersion" class="w-full" placeholder="22" />
            </UFormField>
            <UFormField :label="t('new.outputDir')">
              <UInput v-model="form.outputDir" class="w-full" placeholder=".next/standalone" />
            </UFormField>
            <UFormField :label="t('new.installCommand')" class="sm:col-span-2">
              <UInput v-model="form.installCommand" class="mono w-full" placeholder="npm ci" />
            </UFormField>
            <UFormField :label="t('new.buildCommand')" class="sm:col-span-2">
              <UInput v-model="form.buildCommand" class="mono w-full" placeholder="npm run build" />
            </UFormField>
            <UFormField label="Memory (MB)">
              <UInput v-model.number="form.memoryMB" type="number" min="64" max="8192" class="w-full" />
            </UFormField>
            <UFormField label="CPU (%)">
              <UInput v-model.number="form.cpuPercent" type="number" min="10" max="800" class="w-full" />
            </UFormField>
          </div>
        </section>

        <div class="flex justify-end">
          <UButton type="submit" :loading="saving" :label="t('common.save')" />
        </div>
      </form>

      <EnvEditor v-if="project" :project-id="id" class="mt-6 max-w-3xl" />

      <section class="mt-6 max-w-3xl rounded-xl border border-red-500/20 bg-red-500/[0.03] p-5">
        <h2 class="font-medium text-red-300">{{ t('settings.danger') }}</h2>
        <p class="mt-1 text-sm text-gray-400">{{ t('settings.deleteDescription') }}</p>
        <UButton class="mt-4" color="error" variant="subtle" :label="t('settings.deleteProject')" @click="() => { deleteOpen = true }" />
      </section>
    </template>

    <UModal v-model:open="deleteOpen" :title="t('settings.deleteProject')" :description="t('settings.deleteDescription')">
      <template #body>
        <UFormField :label="t('settings.confirmSlug')">
          <UInput v-model="confirmSlug" class="mono w-full" :placeholder="project?.slug" />
        </UFormField>
      </template>
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton color="neutral" variant="ghost" :label="t('common.cancel')" @click="() => { deleteOpen = false }" />
          <UButton
            color="error"
            :disabled="confirmSlug !== project?.slug"
            :loading="deleting"
            :label="t('common.delete')"
            @click="destroy"
          />
        </div>
      </template>
    </UModal>
  </div>
</template>
