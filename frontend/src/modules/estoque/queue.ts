// Fila de fotos do técnico no próprio aparelho (IndexedDB). A foto é salva
// antes de qualquer envio; o envio é idempotente pelo client_id, então pode
// ser repetido sem duplicar. A cópia local só sai depois que o servidor
// confirma.

import { ApiError, api } from '../../api'

export interface QueuedCapture {
  client_id: string
  user_id: number
  blob: Blob
  sha256: string
  captured_at: string
  typed_code: string
  barcode_code: string
  service_order: string
  reported_model: string
  condition: string
  accessories: string[]
  notes: string
  status: 'pendente' | 'enviando' | 'erro'
  error: string
  attempts: number
}

const DB = 'erp-estoque'
const STORE = 'fila'
export const MAX_PENDING = 100

function open(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB, 1)
    req.onupgradeneeded = () => {
      const store = req.result.createObjectStore(STORE, { keyPath: 'client_id' })
      store.createIndex('user', 'user_id')
    }
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error)
  })
}

async function tx<T>(mode: IDBTransactionMode, fn: (s: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  const db = await open()
  return new Promise((resolve, reject) => {
    const t = db.transaction(STORE, mode)
    const req = fn(t.objectStore(STORE))
    t.oncomplete = () => resolve(req.result)
    t.onerror = () => reject(t.error)
    t.onabort = () => reject(t.error ?? new Error('Transação cancelada'))
  })
}

export const listQueue = (userId: number) =>
  tx<QueuedCapture[]>('readonly', (s) => s.index('user').getAll(userId) as IDBRequest<QueuedCapture[]>)

export const putQueue = (c: QueuedCapture) => tx('readwrite', (s) => s.put(c))
export const removeQueue = (id: string) => tx('readwrite', (s) => s.delete(id))

export async function sha256Hex(blob: Blob) {
  const digest = await crypto.subtle.digest('SHA-256', await blob.arrayBuffer())
  return Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, '0')).join('')
}

/**
 * Reduz a foto para no máximo 2400 px no maior lado, em JPEG. Fotos de
 * celular passam de 5 MB; a etiqueta continua legível e o envio fica rápido.
 */
export async function preparePhoto(file: File): Promise<Blob> {
  let bitmap: ImageBitmap
  try {
    bitmap = await createImageBitmap(file)
  } catch {
    if (file.size <= 12 * 1024 * 1024 && /^image\/(jpeg|png|webp)$/.test(file.type)) return file
    throw new Error('Este formato de foto não abre no aparelho. Use a câmera do aplicativo ou uma foto JPEG.')
  }
  const max = 2400
  const scale = Math.min(1, max / Math.max(bitmap.width, bitmap.height))
  const canvas = document.createElement('canvas')
  canvas.width = Math.round(bitmap.width * scale)
  canvas.height = Math.round(bitmap.height * scale)
  canvas.getContext('2d')!.drawImage(bitmap, 0, 0, canvas.width, canvas.height)
  bitmap.close()
  const blob = await new Promise<Blob | null>((r) => canvas.toBlob(r, 'image/jpeg', 0.88))
  if (!blob) throw new Error('Não foi possível processar a foto.')
  return blob
}

/** Tenta ler um código de barras na foto (Chrome no Android). */
export async function detectBarcode(blob: Blob): Promise<string> {
  const BD = (window as unknown as { BarcodeDetector?: new (o?: unknown) => { detect: (s: ImageBitmapSource) => Promise<{ rawValue: string }[]> } })
    .BarcodeDetector
  if (!BD) return ''
  try {
    const bitmap = await createImageBitmap(blob)
    const found = await new BD().detect(bitmap)
    bitmap.close()
    return found[0]?.rawValue?.trim() ?? ''
  } catch {
    return ''
  }
}

let syncing = false

/**
 * Envia as fotos pendentes, uma por vez. Erros de rede deixam a foto na fila
 * para a próxima tentativa; recusas do servidor ficam marcadas com o motivo.
 */
export async function syncQueue(userId: number, onChange?: () => void): Promise<{ sent: number; failed: number }> {
  if (syncing) return { sent: 0, failed: 0 }
  syncing = true
  let sent = 0
  let failed = 0
  try {
    const items = await listQueue(userId)
    for (const it of items) {
      await putQueue({ ...it, status: 'enviando' })
      onChange?.()
      const form = new FormData()
      form.set('client_id', it.client_id)
      form.set('captured_at', it.captured_at)
      form.set('sha256', it.sha256)
      form.set('typed_code', it.typed_code)
      form.set('barcode_code', it.barcode_code)
      form.set('service_order', it.service_order)
      form.set('reported_model', it.reported_model)
      form.set('condition', it.condition)
      form.set('accessories', it.accessories.join(','))
      form.set('notes', it.notes)
      form.set('foto', it.blob, `${it.client_id}.jpg`)
      try {
        await api.post('/estoque/capturas', form)
        await removeQueue(it.client_id)
        sent++
      } catch (e) {
        failed++
        const offline = e instanceof ApiError && (e.code === 'offline' || e.status >= 500 || e.status === 401)
        await putQueue({ ...it, status: offline ? 'pendente' : 'erro', error: offline ? '' : (e as Error).message, attempts: it.attempts + 1 })
        if (offline) break
      }
      onChange?.()
    }
  } finally {
    syncing = false
  }
  return { sent, failed }
}
