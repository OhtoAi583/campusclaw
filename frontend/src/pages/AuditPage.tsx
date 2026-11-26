import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, describeError } from '../api'
import type { Identity } from '../types'
import { ThemeToggle } from '../components/ThemeToggle'
import { useToast } from '../components/Toast'
import type { AuditEntry } from '../api'

const ACTIONS = [
  'login.ok', 'login.fail', 'material.upload', 'material.read_denied',
  'assignment.create', 'assignment.submit', 'grading.enqueue',
  'grading.done', 'grading.failed', 'grade.override',
]

export default function AuditPage({ identity, onExpired }: { identity: Identity; onExpired: () => void }) {
  const toast = useToast()
  const [items, setItems] = useState<AuditEntry[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [action, setAction] = useState('')
  const [result, setResult] = useState('')
  const [pageSize, setPageSize] = useState(50)

  const load = useCallback(async (p = 1) => {
    try {
      const d = await api.listAudit({ action, result, page: p })
      setItems(d.items)
      setTotal(d.total)
      setPage(d.page)
      setPageSize(d.page_size)
    } catch (e) {
      if ((e as { status?: number }).status === 401) onExpired()
      else toast(describeError(e), 'error')
    }
  }, [action, result, onExpired, toast])

  useEffect(() => { void load(1) }, [load])

  const pages = Math.max(1, Math.ceil(total / pageSize))

  if (identity.role !== 'teacher') {
    return <div className="boot">审计只有教师可见。</div>
  }

  return (
    <div className="app-shell">
      <header className="topbar">
        <div className="brand">
          <Link to="/" className="brand-mark">CampusClaw</Link>
          <span className="brand-sub">{identity.class_name} 班 · 审计</span>
        </div>
        <div className="topbar-actions">
          <span className="identity">{identity.username}（教师）</span>
          <ThemeToggle />
          <Link to="/" className="ghost">返回材料</Link>
        </div>
      </header>

      <main className="content platform">
        <section className="panel">
          <div className="regrade-row">
            <select value={action} onChange={(e) => setAction(e.target.value)}>
              <option value="">全部动作</option>
              {ACTIONS.map((a) => <option key={a} value={a}>{a}</option>)}
            </select>
            <select value={result} onChange={(e) => setResult(e.target.value)}>
              <option value="">全部结果</option>
              <option value="ok">ok</option>
              <option value="denied">denied</option>
              <option value="failed">failed</option>
            </select>
            <span className="muted small">共 {total} 条</span>
          </div>

          {items.length === 0 && <p className="muted">暂无记录。</p>}
          {items.map((e) => (
            <details key={e.id} className="item">
              <summary>
                <b>{e.action}</b>{' '}
                <span className={`chip chip-${e.result}`}>{e.result}</span>{' '}
                <span className="muted small">
                  {e.actor || '（未登录）'} · {e.resource} · {new Date(e.created_at).toLocaleString()}
                  {e.ip ? ` · ${e.ip}` : ''}
                </span>
              </summary>
              {e.detail && <pre>{JSON.stringify(e.detail, null, 2)}</pre>}
            </details>
          ))}

          {pages > 1 && (
            <div className="regrade-row">
              <button type="button" className="ghost" disabled={page <= 1} onClick={() => void load(page - 1)}>上一页</button>
              <span className="muted small">第 {page} / {pages} 页</span>
              <button type="button" className="ghost" disabled={page >= pages} onClick={() => void load(page + 1)}>下一页</button>
            </div>
          )}
        </section>
      </main>
    </div>
  )
}
