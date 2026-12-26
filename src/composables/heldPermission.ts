import type { PendingPermission, PermissionRequest } from '@/types'
import { postDecision, usePairing } from './usePairing'
import { toast } from './useToast'

export function permissionLabel(p: PendingPermission | PermissionRequest): string {
  return p.pattern ? `${p.tool}(${p.pattern})` : p.tool
}

/** Answers a held permission prompt; the session goes on at once. Reports every outcome itself. */
export async function answerHeldPermission(request: PendingPermission, decision: 'allow' | 'deny'): Promise<void> {
  try {
    const res = await postDecision('/api/hooks/permission/respond', { id: request.id, decision })
    if (res.status === 409) {
      toast.info('Too late — that prompt was already answered, or only its terminal can answer it now')
      return
    }
    if (res.status === 401) {
      toast.error(`This browser may no longer answer prompts. Run ${usePairing().pairCommand} to pair it again.`)
      return
    }
    if (res.status === 403) {
      // A rule appeared between paint and click, or something posted past the
      // hidden button. Either way the server is the gate, not this template.
      toast.error('Your own permission rules deny this — answer it in the terminal')
      return
    }
    if (!res.ok)
      throw new Error(`HTTP ${res.status}`)
    toast.success(decision === 'allow'
      ? `Allowed ${permissionLabel(request)}`
      : `Denied ${permissionLabel(request)}`)
  }
  catch (e) {
    toast.error(`Could not answer the prompt: ${e instanceof Error ? e.message : String(e)}`)
  }
}
