import type { Assignment, Identity, Material, SearchResponse, Submission } from './types'

// 统一错误：把服务端状态码与错误码带给界面，
// 但界面只按状态码决定"回登录页"还是"提示失败"，不改写服务端语义。
export class ApiError extends Error {
  constructor(readonly status: number, readonly code: string) {
    super(`${status} ${code}`)
    this.name = 'ApiError'
  }
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await fetch(path, {
    ...init,
    credentials: 'same-origin',
    headers: {
      ...(init.body && !(init.body instanceof FormData) ? { 'Content-Type': 'application/json' } : {}),
      ...(init.headers ?? {}),
    },
  })

  if (response.status === 204) {
    return undefined as T
  }

  const text = await response.text()
  const payload = text ? JSON.parse(text) : null

  if (!response.ok) {
    const code = payload && typeof payload.error === 'string' ? payload.error : 'unknown_error'
    throw new ApiError(response.status, code)
  }
  return payload as T
}

export const api = {
  // 通用请求助手（平台页面使用）
  get: <T>(path: string) => request<T>(path),
  post: <T>(path: string, body: unknown) =>
    request<T>(path, { method: 'POST', body: JSON.stringify(body) }),
  postForm: <T>(path: string, form: FormData) =>
    request<T>(path, { method: 'POST', body: form }),
  patch: <T>(path: string, body: unknown) =>
    request<T>(path, { method: 'PATCH', body: JSON.stringify(body) }),

  me: () => request<Identity>('/api/me'),

  login: (username: string, password: string) =>
    request<Identity>('/api/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),

  logout: () => request<void>('/api/logout', { method: 'POST' }),

  listMaterials: () => request<{ items: Material[]; class_id: number }>('/api/materials'),

  getMaterial: (id: number) => request<Material>(`/api/materials/${id}`),

  // 下载必须先带会话 Cookie 请求鉴权接口，拿到内容后再由前端触发保存。
  // 页面上不出现任何指向上传目录的静态 URL。
  download: async (material: Material) => {
    const response = await fetch(`/api/materials/${material.id}/file`, { credentials: 'same-origin' })
    if (!response.ok) {
      const text = await response.text()
      let code = 'unknown_error'
      try {
        code = JSON.parse(text).error ?? code
      } catch {
        /* 空响应体时保留默认错误码 */
      }
      throw new ApiError(response.status, code)
    }
    const blob = await response.blob()
    const url = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = material.original_name
    document.body.appendChild(anchor)
    anchor.click()
    anchor.remove()
    URL.revokeObjectURL(url)
  },

  // 本班范围内的知识库检索。范围由服务端会话决定，前端不传班级。
  search: (query: string, topK = 5) =>
    request<SearchResponse>('/api/search', {
      method: 'POST',
      body: JSON.stringify({ query, top_k: topK }),
    }),

  // 上传走 XHR，为了拿到进度事件（R10.5）。
  upload: (file: File, onProgress: (percent: number) => void) =>
    new Promise<Material>((resolve, reject) => {
      const form = new FormData()
      form.append('file', file)
      const xhr = new XMLHttpRequest()
      xhr.open('POST', '/api/materials')
      xhr.withCredentials = true
      xhr.upload.onprogress = (event) => {
        if (event.lengthComputable) {
          onProgress(Math.round((event.loaded / event.total) * 100))
        }
      }
      xhr.onload = () => {
        let payload: unknown = null
        try {
          payload = JSON.parse(xhr.responseText)
        } catch {
          payload = null
        }
        if (xhr.status >= 200 && xhr.status < 300) {
          resolve(payload as Material)
          return
        }
        const code =
          payload && typeof (payload as { error?: string }).error === 'string'
            ? (payload as { error: string }).error
            : 'unknown_error'
        reject(new ApiError(xhr.status, code))
      }
      xhr.onerror = () => reject(new ApiError(0, 'network_error'))
      xhr.send(form)
    }),

  // ---- 作业主线 ----
  listAssignments: () => request<{ items: Assignment[]; class_id: number }>('/api/assignments'),

  createAssignment: (title: string, prompt: string, deadline: string) =>
    request<Assignment>('/api/assignments', {
      method: 'POST',
      body: JSON.stringify({ title, prompt, deadline }),
    }),

  submitAssignment: (assignmentId: number, content: string) =>
    request<{ job_id: number; submission_id: number; status: string }>(`/api/assignments/${assignmentId}/submit`, {
      method: 'POST',
      body: JSON.stringify({ content }),
    }),

  getJob: (id: number) =>
    request<{ id: number; status: string; attempts: number; error?: string }>(`/api/jobs/${id}`),

  listAudit: (filters: { action?: string; result?: string; page?: number }) => {
    const params = new URLSearchParams()
    if (filters.action) params.set('action', filters.action)
    if (filters.result) params.set('result', filters.result)
    if (filters.page) params.set('page', String(filters.page))
    const qs = params.toString()
    return request<{ items: AuditEntry[]; total: number; page: number; page_size: number }>(
      `/api/audit${qs ? `?${qs}` : ''}`,
    )
  },

  listSubmissions: (assignmentId: number) =>
    request<{ items: Submission[] }>(`/api/assignments/${assignmentId}/submissions`),

  getSubmission: (id: number) => request<Submission>(`/api/submissions/${id}`),

  getMySubmission: (assignmentId: number) =>
    request<Submission>(`/api/assignments/${assignmentId}/submissions/me`),

  gradeSubmission: (id: number, score: number) =>
    request<Submission>(`/api/submissions/${id}/grade`, {
      method: 'POST',
      body: JSON.stringify({ score }),
    }),

  explainSubmission: (id: number) =>
    request<{ explanation: string }>(`/api/submissions/${id}/explain`, { method: 'POST' }),
}

// AuditEntry 是一条可查询审计记录（教师视角）。
export interface AuditEntry {
  id: number
  actor_id: number
  actor: string
  role: string
  class_id: number
  action: string
  resource: string
  result: string
  detail?: Record<string, unknown>
  ip: string
  created_at: string
}

// SSEStreamHandlers 是流式会话的回调集合；每帧 data 均为 JSON。
export interface SSEHandlers {
  onEvent: (event: string, payload: Record<string, unknown>) => void
}

// streamChat 走 POST + ReadableStream 读 SSE（EventSource 只能 GET，用不了）。
// 任意一帧到达即回调；解析逐帧进行，不攒全文，保证打字机效果真实来自模型增量。
export async function streamChat(
  appId: string,
  question: string,
  handlers: SSEHandlers,
): Promise<void> {
  const response = await fetch('/api/chat/stream', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream' },
    body: JSON.stringify({ app_id: appId, question }),
  })
  if (!response.ok) {
    const text = await response.text()
    let code = 'unknown_error'
    try {
      code = JSON.parse(text).error ?? code
    } catch {
      /* 非 JSON 错误体（如反代 502）保留默认码 */
    }
    throw new ApiError(response.status, code)
  }
  if (!response.body) {
    throw new ApiError(0, 'stream_unsupported')
  }

  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  let done = false
  while (!done) {
    const chunk = await reader.read()
    done = chunk.done
    buffer += decoder.decode(chunk.value ?? new Uint8Array(), { stream: !done })
    // SSE 帧以空行分隔，逐帧解析并丢弃不完整的尾巴。
    let idx: number
    while ((idx = buffer.indexOf('\n\n')) >= 0) {
      const frame = buffer.slice(0, idx)
      buffer = buffer.slice(idx + 2)
      let event = 'message'
      let data = ''
      for (const line of frame.split('\n')) {
        if (line.startsWith('event:')) event = line.slice(6).trim()
        else if (line.startsWith('data:')) data += line.slice(5).trim()
      }
      if (!data) continue
      try {
        handlers.onEvent(event, JSON.parse(data) as Record<string, unknown>)
      } catch {
        /* 单帧坏数据不影响后续帧 */
      }
    }
  }
}

// 把错误码翻成给用户看的中文提示；401 单独处理为"回登录页"。
export function describeError(error: unknown): string {
  if (error instanceof ApiError) {
    switch (error.status) {
      case 400:
        return '请求不符合要求（检索词不能为空或过长；上传只支持 .txt / .md 的非空 UTF-8 文本）'
      case 401:
        return '登录状态已失效，请重新登录'
      case 403:
        return '当前角色没有这个操作权限'
      case 404:
        return '材料不存在或不属于你所在的班级'
      case 413:
        return '文件超过大小上限'
      default:
        return '操作失败，请稍后再试'
    }
  }
  return '操作失败，请稍后再试'
}
