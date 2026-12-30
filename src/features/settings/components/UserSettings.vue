<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useUser } from '@/composables/useUser'
import { errorMessage, readErrorMessage } from '@/utils/errorMessage'

// Hand-kept parity with Go `userView` in server/internal/api/users/handler.go.
interface KontorUser {
  id: string
  login: string
  displayName: string
  isAdmin: boolean
}

const { user: me, isAdmin, loadUser } = useUser()
const users = ref<KontorUser[]>([])
const loading = ref(false)
const busy = ref(false)
const error = ref<string | null>(null)

async function load() {
  loading.value = true
  try {
    const res = await fetch('/api/users')
    if (!res.ok)
      throw new Error(await readErrorMessage(res, 'The users could not be loaded.'))
    users.value = await res.json()
  }
  catch (e) {
    error.value = errorMessage(e)
  }
  finally {
    loading.value = false
  }
}

async function setAdmin(u: KontorUser) {
  busy.value = true
  error.value = null
  try {
    const res = await fetch(`/api/users/${encodeURIComponent(u.id)}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ isAdmin: !u.isAdmin }),
    })
    if (!res.ok)
      throw new Error(await readErrorMessage(res, 'The role could not be changed.'))
    const saved = await res.json() as KontorUser
    users.value = users.value.map(x => (x.id === saved.id ? saved : x))
    if (saved.id === me.value?.id)
      await loadUser()
  }
  catch (e) {
    error.value = errorMessage(e)
  }
  finally {
    busy.value = false
  }
}

onMounted(() => {
  if (isAdmin.value)
    void load()
})
</script>

<template>
  <div class="flex flex-col gap-4" data-testid="user-settings">
    <p class="text-xs text-fg-mute">
      {{ isAdmin ? 'Everyone who has signed in to Kontor. Only an admin can change spawners, grants, applications, plugins and the server\'s settings.' : 'Only an admin sees who has signed in, and can give you the role.' }}
    </p>
    <p v-if="error" class="k-field__error" role="alert">
      {{ error }}
    </p>
    <p v-if="loading" class="small muted" role="status">
      Loading…
    </p>
    <div v-for="u in isAdmin ? users : []" :key="u.id" class="set-row">
      <div class="set-row__text">
        <span class="text-sm text-fg">{{ u.displayName || u.login }}{{ u.id === me?.id ? ' (you)' : '' }}</span>
        <span :id="`user-${u.id}-h`" class="text-xs text-fg-mute">{{ u.login }} · {{ u.isAdmin ? 'Admin' : 'No admin role' }}</span>
      </div>
      <button
        type="button"
        class="k-toggle"
        role="switch"
        :aria-checked="u.isAdmin"
        :aria-label="`Admin role for ${u.login}`"
        :aria-describedby="`user-${u.id}-h`"
        :disabled="busy"
        :data-testid="`user-admin-${u.login}`"
        @click="setAdmin(u)"
      />
    </div>
  </div>
</template>
