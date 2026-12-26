export interface Pairing {
  /** The public half the server gave out, "<id>.<expiry>.<port>". */
  id: string
  /** Cannot be exported, so no page of this address can carry it away. */
  key: CryptoKey
}

const STORE = 'pairing'

async function run<T>(mode: IDBTransactionMode, act: (store: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  const db = await new Promise<IDBDatabase>((resolve, reject) => {
    const open = indexedDB.open('kontor-pairing', 1)
    open.onupgradeneeded = () => open.result.createObjectStore(STORE)
    open.onsuccess = () => resolve(open.result)
    open.onerror = () => reject(open.error)
  })
  try {
    return await new Promise<T>((resolve, reject) => {
      const tx = db.transaction(STORE, mode)
      const request = act(tx.objectStore(STORE))
      tx.oncomplete = () => resolve(request.result)
      tx.onabort = () => reject(tx.error)
    })
  }
  finally {
    db.close()
  }
}

export async function loadPairing(): Promise<Pairing | null> {
  return await run<Pairing | undefined>('readonly', s => s.get('current')) ?? null
}

export async function savePairing(pairing: Pairing): Promise<void> {
  await run('readwrite', s => s.put(pairing, 'current'))
}
