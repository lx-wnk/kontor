<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { chooseFolders } from '@/composables/projectSuggestions'
import { useServerConfig } from '@/composables/useServerConfig'
import { useUser } from '@/composables/useUser'
import { errorMessage } from '@/utils/errorMessage'
import { isAbsolutePath } from '@/utils/validation'
import AppButton from './ui/AppButton.vue'
import AppIcon from './ui/AppIcon.vue'

/**
 * Folders from the system's own dialog, or as a typed path: the dialog opens on the computer
 * Kontor runs on, which need not be this one. With `single` the caller has a field for the path.
 */
const props = defineProps<{ single?: boolean }>()

const emit = defineEmits<{ chosen: [paths: string[]] }>()

const TRAILING_SLASH_RE = /(?<=.)\/+$/

const { folderDialog, loadServerConfig } = useServerConfig()
const { authEnabled } = useUser()

const choosing = ref(false)
const error = ref('')
const typed = ref('')
const hasDialog = computed(() => folderDialog.value && !authEnabled.value)

async function choose() {
  choosing.value = true
  error.value = ''
  try {
    const paths = await chooseFolders(!props.single)
    if (paths.length > 0)
      emit('chosen', paths)
  }
  catch (e) {
    error.value = errorMessage(e)
  }
  finally {
    choosing.value = false
  }
}

function addTyped() {
  if (!typed.value.trim())
    return
  const path = typed.value.trim().replace(TRAILING_SLASH_RE, '')
  if (!isAbsolutePath(path)) {
    error.value = 'Enter the full path. It starts with / and has no "..".'
    return
  }
  error.value = ''
  typed.value = ''
  emit('chosen', [path])
}

onMounted(loadServerConfig)
</script>

<template>
  <div v-if="hasDialog || !single" class="flex flex-col gap-2">
    <div v-if="hasDialog">
      <AppButton type="button" variant="secondary" data-testid="choose-folders" :disabled="choosing" @click="choose">
        <AppIcon name="folder" />
        {{ choosing ? 'Waiting for your choice…' : single ? 'Choose folder…' : 'Choose folders…' }}
      </AppButton>
    </div>
    <div v-if="!single" class="flex gap-2">
      <input
        v-model="typed"
        type="text"
        class="k-input k-input--mono"
        placeholder="/home/me/projects/my-project"
        aria-label="Path of a folder"
        data-testid="folder-path"
        @keydown.enter.prevent="addTyped"
        @change="addTyped"
      >
      <AppButton type="button" variant="secondary" data-testid="folder-path-add" :disabled="!typed.trim()" @click="addTyped">
        Add folder
      </AppButton>
    </div>
    <p v-if="error" class="k-field__error" role="alert">
      {{ error }}
    </p>
  </div>
</template>
