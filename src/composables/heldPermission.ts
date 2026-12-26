import type { PendingPermission, PermissionRequest } from '@/types'
import { toast } from './useToast'

export function permissionLabel(p: PendingPermission | PermissionRequest): string {
  return p.pattern ? `${p.tool}(${p.pattern})` : p.tool
}

/** Answers a hook call the bridge holds open; the session goes on at once. Reports every outcome itself. */
export async function answerHeldPermission(request: PendingPermission, decision: 'allow' | 'deny'): Promise<void> {
  try {
    const res = await fetch('/api/hooks/permission/respond', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id: request.id, decision }),
    })
    if (res.status === 409) {
      // The hold lapsed while the card was on screen: the session has already
      // fallen back to asking in its own terminal.
      toast.info('Too late — that run is now asking in its terminal')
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
