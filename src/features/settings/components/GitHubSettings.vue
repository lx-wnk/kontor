<script setup lang="ts">
import type { SelectOption } from '@/components/ui/selectOption'
import type { SettingView } from '@/features/settings/composables/useSettings'
import { computed, onMounted, ref, watch } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import { toast } from '@/composables/useToast'
import { useSettings } from '@/features/settings/composables/useSettings'
import { errorMessage } from '@/utils/errorMessage'

const KEY_TOKEN = 'github.token'
const KEY_REPOS = 'github.repos'
const KEY_EXCLUDE = 'github.exclude'
const KEY_BASE_URL = 'github.baseURL'
const KEY_TOKEN_SOURCE = 'github.tokenSource'

interface GitHubFormState {
  token: string
  repos: string
  exclude: string
  baseURL: string
  tokenSource: string
}

const { items, loading, refetch, update } = useSettings()

const form = ref<GitHubFormState>({ token: '', repos: '', exclude: '', baseURL: '', tokenSource: 'setting' })
const saving = ref(false)

// Seeded exactly once from whatever the server first reports — items updates
// again after every save (useSettings.update patches the array in place),
// and re-seeding on that would clobber whatever the user is mid-typing.
const seeded = ref(false)
// github.repos is the older allow-list, now "also list the open pull requests
// of these". It is offered only to an install that already has a value, so new
// ones never see a second list next to the exclude list.
const showWatched = ref(false)
watch(items, (list: SettingView[]) => {
  if (seeded.value)
    return
  const byKey = new Map(list.map(i => [i.key, i]))
  const token = byKey.get(KEY_TOKEN)
  if (!token)
    return
  form.value = {
    token: token.value,
    repos: byKey.get(KEY_REPOS)?.value ?? '',
    exclude: byKey.get(KEY_EXCLUDE)?.value ?? '',
    baseURL: byKey.get(KEY_BASE_URL)?.value ?? '',
    tokenSource: byKey.get(KEY_TOKEN_SOURCE)?.value || 'setting',
  }
  showWatched.value = form.value.repos !== ''
  seeded.value = true
}, { immediate: true })

onMounted(refetch)

// The project replaced native selects deliberately (see CHANGELOG, custom
// listbox): AppSelect keeps the keyboard and Escape behaviour those lost.
const TOKEN_SOURCE_OPTIONS: SelectOption<string>[] = [
  { value: 'setting', label: 'Stored here (personal access token)' },
  { value: 'gh-cli', label: 'From the GitHub CLI (gh auth token)' },
]

const fromGhCLI = computed(() => form.value.tokenSource === 'gh-cli')

async function save() {
  saving.value = true
  try {
    // github.token always reads back as the mask sentinel once it is set;
    // sending it back untouched is how the server knows to leave it alone,
    // and sending an empty string is how the user clears it — the field can
    // never show the real token to leave behind.
    const pairs: Array<[string, string]> = [
      [KEY_TOKEN, form.value.token],
      [KEY_REPOS, form.value.repos],
      [KEY_EXCLUDE, form.value.exclude],
      [KEY_BASE_URL, form.value.baseURL],
      [KEY_TOKEN_SOURCE, form.value.tokenSource],
    ]

    let applied: 'live' | 'restart' = 'live'
    for (const [key, value] of pairs) {
      const result = await update(key, value)
      if (result === 'restart')
        applied = 'restart'
    }
    toast.success(applied === 'restart' ? 'Saved — applies after a server restart.' : 'Saved.')
  }
  catch (e) {
    toast.error(errorMessage(e, 'Failed to save GitHub settings'))
  }
  finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="flex flex-col gap-4">
    <div>
      <h3 class="set-panel-title text-[1.0625rem] font-bold text-fg mb-1">
        GitHub
      </h3>
      <p class="text-xs text-fg-mute">
        Connect a personal access token. Kontor tracks every repository you are involved in. Exclusions apply at once; the token, its source, repositories and API URL apply after a server restart.
      </p>
    </div>

    <div v-if="loading" class="text-center py-12 text-fg-mute text-sm">
      Loading...
    </div>

    <template v-else>
      <div class="grid grid-cols-1 gap-3 max-w-md">
        <div>
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1">Token source</label>
          <AppSelect
            v-model="form.tokenSource"
            :options="TOKEN_SOURCE_OPTIONS"
            aria-label="GitHub token source"
            data-testid="github-token-source"
            class="w-full"
          />
          <p class="text-[0.6875rem] text-fg-mute mt-1">
            <template v-if="fromGhCLI">
              Read from <code>gh</code> at each start, so no token is stored here. GitHub stays off, and the server log says why, if <code>gh</code> is missing or logged out.
            </template>
            <template v-else>
              Stored encrypted in the dashboard's database.
            </template>
          </p>
        </div>
        <div v-if="!fromGhCLI">
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1" for="github-token">Token</label>
          <input
            id="github-token"
            v-model="form.token"
            data-testid="github-token"
            type="password"
            autocomplete="off"
            placeholder="Fine-grained personal access token"
            class="w-full bg-card border border-line rounded px-2.5 py-1.5 text-sm text-fg focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:border-accent"
          >
        </div>
        <div>
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1" for="github-exclude">Exclude repositories</label>
          <input
            id="github-exclude"
            v-model="form.exclude"
            data-testid="github-exclude"
            type="text"
            placeholder="owner/repo, owner/*"
            class="w-full bg-card border border-line rounded px-2.5 py-1.5 text-sm text-fg focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:border-accent"
          >
          <p class="text-[0.6875rem] text-fg-mute mt-1">
            Kontor tracks every repository you are involved in. Exclude <code>owner/repo</code> or <code>owner/*</code>.
          </p>
        </div>
        <div v-if="showWatched">
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1" for="github-repos">Also list pull requests of</label>
          <input
            id="github-repos"
            v-model="form.repos"
            data-testid="github-repos"
            type="text"
            placeholder="owner/repo, owner/other-repo"
            class="w-full bg-card border border-line rounded px-2.5 py-1.5 text-sm text-fg focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:border-accent"
          >
          <p class="text-[0.6875rem] text-fg-mute mt-1">
            Older setting: every open pull request in these repositories, involved or not. Clear it to drop that.
          </p>
        </div>
        <div>
          <label class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1" for="github-baseurl">Base URL</label>
          <input
            id="github-baseurl"
            v-model="form.baseURL"
            data-testid="github-baseurl"
            type="url"
            placeholder="https://api.github.com"
            class="w-full bg-card border border-line rounded px-2.5 py-1.5 text-sm text-fg focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:border-accent"
          >
        </div>
      </div>

      <div>
        <AppButton variant="primary" data-testid="github-save" :disabled="saving" @click="save">
          {{ saving ? 'Saving…' : 'Save' }}
        </AppButton>
      </div>
    </template>
  </div>
</template>
