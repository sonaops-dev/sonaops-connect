import type { SocketEntry as Entry } from './socketHistory'
import { computed, onBeforeUnmount, ref } from 'vue'
import { t } from '../../shared/src/locale'

type State = 'idle' | 'connecting' | 'authorizing' | 'ready' | 'closing' | 'closed' | 'unknown'
const size = (text: string) => new TextEncoder().encode(text).length
const historyLimit = 1 << 20

export function useDebugSocket() {
  const state = ref<State>('idle')
  const active = computed(() =>
    ['connecting', 'authorizing', 'ready', 'closing'].includes(state.value),
  )
  const draft = ref('')
  const invalid = ref(false)
  const entries = ref<Entry[]>([])
  const buffered = ref(0)
  const requestID = ref('')
  const reason = ref('')
  const closeCode = ref<number>()
  let socket: WebSocket | undefined
  let timer: number | undefined
  let historyBytes = 0
  let channel = ''

  function append(direction: Entry['direction'], text: string) {
    const bytes = size(text)
    if (bytes > historyLimit) text = t('socket.truncated')
    const retainedBytes = size(text)
    while (entries.value.length >= 100 || historyBytes + retainedBytes > historyLimit)
      historyBytes -= entries.value.shift()!.retainedBytes
    historyBytes += retainedBytes
    entries.value.push({
      direction,
      time: new Date().toLocaleTimeString(),
      text,
      bytes,
      retainedBytes,
    })
  }
  function reset() {
    const old = socket
    socket = undefined
    channel = ''
    old?.close()
    clearInterval(timer)
    state.value = 'idle'
    entries.value = []
    historyBytes = buffered.value = 0
    draft.value = requestID.value = reason.value = ''
    closeCode.value = undefined
    invalid.value = false
  }
  onBeforeUnmount(reset)
  function stop() {
    if (!socket) return
    state.value = 'closing'
    socket.close(1000)
  }
  function connect(open: string) {
    if (active.value) return
    if (size(open) > 16384) throw new Error(t('socket.openLimit'))
    reset()
    const ws = new WebSocket('wss://' + location.host + '/debug/websocket')
    socket = ws
    state.value = 'connecting'
    ws.onopen = () => {
      if (ws !== socket || state.value !== 'connecting') return
      state.value = 'authorizing'
      ws.send(open)
      open = ''
    }
    ws.onmessage = ({ data }) => {
      if (ws !== socket) return
      try {
        const frame = JSON.parse(data)
        if (frame.type === 'closed') {
          requestID.value = frame.request_id
          reason.value = frame.code
          state.value = 'closing'
        } else if (frame.type === 'ready' && state.value === 'authorizing') {
          requestID.value = frame.request_id
          channel = frame.channel
          state.value = 'ready'
        } else if (frame.type === 'message' && state.value === 'ready') {
          // The gateway emits a fixed compact envelope. Preserve numeric precision for display.
          const prefix = '{"type":"message","data":'
          if (!data.startsWith(prefix)) throw new Error()
          append('received', data.slice(prefix.length, -1))
        } else stop()
      } catch {
        stop()
      }
    }
    ws.onclose = ({ code }) => {
      if (ws !== socket) return
      socket = undefined
      clearInterval(timer)
      buffered.value = 0
      closeCode.value = code
      state.value = reason.value ? 'closed' : 'unknown'
    }
  }
  function send(limit: number) {
    const ws = socket
    if (!ws || state.value !== 'ready' || ws.readyState !== WebSocket.OPEN || ws.bufferedAmount)
      return
    const text = draft.value.trim()
    invalid.value = size(text) > limit
    try {
      JSON.parse(text)
    } catch {
      invalid.value = true
    }
    if (invalid.value) return
    ws.send(`{"type":"message","channel":${JSON.stringify(channel)},"data":${text}}`)
    append('queued', text)
    draft.value = ''
    buffered.value = ws.bufferedAmount
    if (buffered.value)
      timer = window.setInterval(() => {
        if (socket === ws) buffered.value = ws.bufferedAmount
        if (!buffered.value) clearInterval(timer)
      }, 100)
  }
  return {
    active,
    state,
    entries,
    draft,
    buffered,
    requestID,
    reason,
    closeCode,
    invalid,
    send,
    connect,
    reset,
    stop,
  }
}
