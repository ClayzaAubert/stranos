<script setup lang="ts">
import type { Detection, Installation, Project, Repo, SlugCheck } from '~/types/api'
import { ApiError } from '~/composables/useApi'

const { t } = useI18n()
const router = useRouter()
const toast = useToast()
const { info, loadInfo } = useSession()
const { installations, repos, installURL, loading: reposLoading, loadInstallations, loadRepos } = useRepos()

const installationID = ref('')
const query = ref('')
const selectedRepo = ref<Repo | null>(null)
const detection = ref<Detection | null>(null)
const detecting = ref(false)
const creating = ref(false)
const errorMessage = ref('')
const step = ref<'repo' | 'configure'>('repo')

const form = reactive({
  name: '',
  slug: '',
  branch: '',
  framework: '',
  autoPromote: true,
  nodeVersion: '',
  installCommand: '',
  buildCommand: '',
  outputDir: '',
})
const envRows = ref<Array<{ key: string; value: string; target: 'runtime' | 'build' }>>([])

const slugState = ref<'idle' | 'checking' | 'available' | 'taken' | 'reserved' | 'invalid'>('idle')
const slugSuggestion = ref('')

const frameworks = computed(() => (info.value?.frameworks || ['nextjs', 'nuxt', 'static', 'go']).map(f => ({ label: f, value: f })))
const installationItems = computed(() => installations.value.map((i: Installation) => ({
  label: `${i.account_login} (${i.repository_selection})`,
  value: i.id,
})))

const currentInstallation = computed(() => installations.value.find(i => i.id === installationID.value) || null)

async function boot() {
  await loadInfo()
  try {
    const list = await loadInstallations()
    if (list.length) {
      installationID.value = list[0]!.id
      await loadRepos(installationID.value)
    }
  } catch (e) {
    errorMessage.value = messageOf(e)
  }
}

onMounted(boot)

watch(installationID, async (id) => {
  if (!id) return
  try {
    await loadRepos(id, query.value.trim())
  } catch (e) {
    errorMessage.value = messageOf(e)
  }
})

let searchTimer: ReturnType<typeof setTimeout> | undefined
watch(query, () => {
  if (!installationID.value) return
  clearTimeout(searchTimer)
  searchTimer = setTimeout(() => void loadRepos(installationID.value, query.value.trim()), 300)
})

async function chooseRepo(repo: Repo) {
  if (repo.project_id) return
  selectedRepo.value = repo
  detecting.value = true
  detection.value = null
  errorMessage.value = ''
  try {
    const det = await useApi()<Detection>('/api/v1/projects/detect', {
      method: 'POST',
      body: { repo_id: repo.repo_id, branch: repo.default_branch },
    })
    detection.value = det
    form.name = det.suggested.name
    form.slug = det.suggested.slug
    form.branch = repo.default_branch
    form.framework = det.framework
    form.nodeVersion = det.suggested.node_version
    form.installCommand = det.suggested.install_command
    form.buildCommand = det.suggested.build_command
    form.outputDir = det.suggested.output_dir
    step.value = 'configure'
    void checkSlug()
  } catch (e) {
    errorMessage.value = messageOf(e)
  } finally {
    detecting.value = false
  }
}

let slugTimer: ReturnType<typeof setTimeout> | undefined
function onSlugInput() {
  slugState.value = 'idle'
  clearTimeout(slugTimer)
  slugTimer = setTimeout(() => void checkSlug(), 400)
}

async function checkSlug() {
  const slug = form.slug.trim().toLowerCase()
  if (!slug) {
    slugState.value = 'idle'
    return
  }
  slugState.value = 'checking'
  try {
    const res = await useApi()<SlugCheck>('/api/v1/slugs/check', { query: { slug } })
    slugState.value = res.available ? 'available' : (res.reason || 'invalid')
    slugSuggestion.value = res.suggestion || ''
  } catch {
    slugState.value = 'idle'
  }
}

function applySuggestion() {
  if (slugSuggestion.value) {
    form.slug = slugSuggestion.value
    void checkSlug()
  }
}

function addEnv() {
  envRows.value.push({ key: '', value: '', target: 'runtime' })
}

function removeEnv(index: number) {
  envRows.value.splice(index, 1)
}

async function create() {
  if (!selectedRepo.value || creating.value) return
  creating.value = true
  errorMessage.value = ''
  try {
    const project = await useApi()<Project>('/api/v1/projects', {
      method: 'POST',
      body: {
        repo_id: selectedRepo.value.repo_id,
        name: form.name.trim(),
        slug: form.slug.trim().toLowerCase(),
        production_branch: form.branch.trim(),
        framework: form.framework,
        auto_promote: form.autoPromote,
        build_config: {
          node_version: form.nodeVersion || undefined,
          install_command: form.installCommand || undefined,
          build_command: form.buildCommand || undefined,
          output_dir: form.outputDir || undefined,
        },
        env: envRows.value
          .filter(r => r.key.trim())
          .map(r => ({ key: r.key.trim(), value: r.value, target: r.target })),
      },
    })
    toast.add({ title: t('new.created'), color: 'success' })
    await router.push(`/projects/${project.id}`)
  } catch (e) {
    errorMessage.value = messageOf(e)
    if (e instanceof ApiError && e.code === 'slug_taken') slugState.value = 'taken'
  } finally {
    creating.value = false
  }
}

function messageOf(e: unknown): string {
  if (e instanceof ApiError) {
    const key = `errors.${e.code}`
    const msg = t(key)
    return msg === key ? e.message : msg
  }
  return (e as Error)?.message || t('common.error')
}

const slugMessage = computed(() => {
  switch (slugState.value) {
    case 'checking': return t('new.checking')
    case 'available': return t('new.available')
    case 'taken': return t('new.taken')
    case 'reserved': return t('new.reserved')
    case 'invalid': return t('new.invalid')
    default: return ''
  }
})
</script>

<template>
  <div class="mx-auto max-w-5xl">
    <div class="mb-6">
      <NuxtLink to="/" class="text-sm text-gray-400 hover:text-white">← {{ t('nav.projects') }}</NuxtLink>
      <h1 class="mt-2 text-2xl font-semibold tracking-tight text-white">{{ t('new.title') }}</h1>
      <p class="mt-1 text-sm text-gray-400">{{ t('new.subtitle') }}</p>
    </div>

    <UAlert v-if="errorMessage" color="error" variant="subtle" class="mb-4" :title="t('common.error')" :description="errorMessage" />

    <template v-if="step === 'repo'">
      <div v-if="!installations.length && !reposLoading" class="rounded-xl border border-white/10 bg-white/[0.02] p-8 text-center">
        <UIcon name="i-lucide-github" class="mx-auto mb-3 size-8 text-gray-400" />
        <h2 class="font-medium text-white">{{ t('new.noInstallations.title') }}</h2>
        <p class="mx-auto mt-1 max-w-md text-sm text-gray-400">{{ t('new.noInstallations.description') }}</p>
        <UButton v-if="installURL" :to="installURL" external class="mt-4" icon="i-lucide-external-link" :label="t('new.install')" />
      </div>

      <template v-else>
        <div class="mb-4 flex flex-col gap-3 sm:flex-row sm:items-end">
          <UFormField :label="t('new.chooseInstallation')" class="sm:w-72">
            <USelect v-model="installationID" :items="installationItems" class="w-full" />
          </UFormField>
          <UInput v-model="query" icon="i-lucide-search" :placeholder="t('new.searchRepo')" class="flex-1" />
        </div>

        <div class="overflow-hidden rounded-xl border border-white/10">
          <div v-if="reposLoading" class="space-y-2 p-4">
            <USkeleton v-for="i in 5" :key="i" class="h-12" />
          </div>
          <div v-else-if="!repos.length" class="p-8 text-center text-sm text-gray-400">{{ t('new.noRepos') }}</div>
          <ul v-else class="divide-y divide-white/5">
            <li v-for="repo in repos" :key="repo.repo_id">
              <button
                type="button"
                class="flex w-full items-center gap-3 px-4 py-3 text-left transition hover:bg-white/[0.04] disabled:cursor-not-allowed disabled:opacity-50"
                :disabled="!!repo.project_id || detecting"
                @click="chooseRepo(repo)"
              >
                <UIcon name="i-lucide-git-branch" class="size-4 shrink-0 text-gray-400" />
                <span class="min-w-0 flex-1">
                  <span class="block truncate text-sm text-white">{{ repo.full_name }}</span>
                  <span class="block text-xs text-gray-400">{{ repo.default_branch }}</span>
                </span>
                <UBadge v-if="repo.private" color="warning" variant="subtle" size="sm">private</UBadge>
                <UBadge v-if="repo.project_id" color="neutral" variant="subtle" size="sm">imported</UBadge>
                <UIcon v-else name="i-lucide-chevron-right" class="size-4 text-gray-400" />
              </button>
            </li>
          </ul>
        </div>
        <p v-if="detecting" class="mt-4 text-sm text-gray-400">{{ t('new.detecting') }}</p>
        <p v-if="currentInstallation" class="mt-4 text-xs text-gray-400">
          {{ currentInstallation.account_login }} · {{ currentInstallation.repository_selection }}
        </p>
      </template>
    </template>

    <form v-else class="grid gap-6 lg:grid-cols-[1fr_340px]" @submit.prevent="create">
      <div class="space-y-6">
        <section class="rounded-xl border border-white/10 bg-white/[0.02] p-5">
          <div class="flex items-center justify-between gap-3">
            <div>
              <h2 class="font-medium text-white">{{ selectedRepo?.full_name }}</h2>
              <p class="text-xs text-gray-400">{{ selectedRepo?.default_branch }}</p>
            </div>
            <UButton color="neutral" variant="ghost" size="xs" :label="t('common.back')" @click="() => { step = 'repo' }" />
          </div>

          <div class="mt-5 grid gap-4 sm:grid-cols-2">
            <UFormField :label="t('new.name')">
              <UInput v-model="form.name" class="w-full" required />
            </UFormField>
            <UFormField :label="t('new.slug')" :error="slugState === 'taken' || slugState === 'reserved' || slugState === 'invalid' ? slugMessage : undefined">
              <UInput v-model="form.slug" class="w-full" required @input="onSlugInput" />
              <template #hint>
                <span v-if="slugState === 'available'" class="text-emerald-400">{{ slugMessage }}</span>
                <span v-else-if="slugState === 'checking'" class="text-gray-400">{{ slugMessage }}</span>
              </template>
            </UFormField>
            <UFormField :label="t('new.branch')">
              <UInput v-model="form.branch" class="w-full" required />
            </UFormField>
            <UFormField :label="t('new.framework')">
              <USelect v-model="form.framework" :items="frameworks" :aria-label="t('new.framework')" class="w-full" />
            </UFormField>
          </div>

          <div class="mt-3 text-xs">
            <button v-if="slugSuggestion" type="button" class="text-blue-400 hover:underline" @click="applySuggestion">
              {{ slugSuggestion }}
            </button>
          </div>

          <div class="mt-4">
            <USwitch v-model="form.autoPromote" :label="t('new.autoPromote')" />
          </div>
        </section>

        <section class="rounded-xl border border-white/10 bg-white/[0.02] p-5">
          <h2 class="font-medium text-white">{{ t('new.buildSettings') }}</h2>
          <div class="mt-4 grid gap-4 sm:grid-cols-2">
            <UFormField :label="t('new.nodeVersion')">
              <UInput v-model="form.nodeVersion" class="w-full" placeholder="22" />
            </UFormField>
            <UFormField :label="t('new.outputDir')">
              <UInput v-model="form.outputDir" class="w-full" placeholder=".next/standalone" />
            </UFormField>
            <UFormField :label="t('new.installCommand')" class="sm:col-span-2">
              <UInput v-model="form.installCommand" class="w-full mono" placeholder="npm ci" />
            </UFormField>
            <UFormField :label="t('new.buildCommand')" class="sm:col-span-2">
              <UInput v-model="form.buildCommand" class="w-full mono" placeholder="npm run build" />
            </UFormField>
          </div>
        </section>

        <section class="rounded-xl border border-white/10 bg-white/[0.02] p-5">
          <div class="flex items-center justify-between">
            <h2 class="font-medium text-white">{{ t('new.env') }}</h2>
            <UButton color="neutral" variant="ghost" size="xs" icon="i-lucide-plus" :label="t('env.add')" @click="addEnv" />
          </div>
          <p v-if="!envRows.length" class="mt-3 text-sm text-gray-400">{{ t('env.empty') }}</p>
          <div v-for="(row, index) in envRows" :key="index" class="mt-3 grid gap-2 sm:grid-cols-[1fr_1fr_110px_auto]">
            <UInput v-model="row.key" placeholder="KEY" class="mono w-full" />
            <UInput v-model="row.value" type="password" placeholder="value" class="mono w-full" />
            <USelect v-model="row.target" :items="[{ label: t('env.runtime'), value: 'runtime' }, { label: t('env.build'), value: 'build' }]" :aria-label="t('env.target')" class="w-full" />
            <UButton color="neutral" variant="ghost" icon="i-lucide-trash-2" :aria-label="t('common.delete')" @click="removeEnv(index)" />
          </div>
        </section>

        <div v-if="detection?.warnings?.length" class="rounded-xl border border-amber-500/20 bg-amber-500/5 p-4">
          <p class="text-sm font-medium text-amber-300">{{ t('new.warnings') }}</p>
          <ul class="mt-2 list-inside list-disc space-y-1 text-xs text-amber-200/80">
            <li v-for="w in detection.warnings" :key="w">{{ w }}</li>
          </ul>
        </div>

        <div class="flex justify-end gap-2">
          <UButton color="neutral" variant="ghost" :label="t('common.cancel')" to="/" />
          <UButton type="submit" :loading="creating" :label="creating ? t('new.creating') : t('new.create')" />
        </div>
      </div>

      <aside class="space-y-4">
        <div class="rounded-xl border border-white/10 bg-white/[0.02] p-5">
          <p class="text-xs uppercase tracking-wide text-gray-400">{{ t('new.urlPreview') }}</p>
          <p class="mono mt-2 break-all text-sm text-blue-300">
            https://{{ form.slug || 'slug' }}.{{ info?.apps_domain || 'apps.example.com' }}
          </p>
        </div>
        <div class="rounded-xl border border-white/10 bg-white/[0.02] p-5 text-sm">
          <div class="flex justify-between py-1">
            <span class="text-gray-400">{{ t('new.framework') }}</span>
            <span class="text-gray-200">{{ form.framework }}</span>
          </div>
          <div class="flex justify-between py-1">
            <span class="text-gray-400">{{ t('new.branch') }}</span>
            <span class="mono text-gray-200">{{ form.branch }}</span>
          </div>
          <div class="flex justify-between py-1">
            <span class="text-gray-400">{{ t('project.autoPromote') }}</span>
            <span class="text-gray-200">{{ form.autoPromote ? 'on' : 'off' }}</span>
          </div>
        </div>
      </aside>
    </form>
  </div>
</template>
