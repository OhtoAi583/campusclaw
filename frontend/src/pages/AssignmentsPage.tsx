import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, describeError } from '../api'
import type { Assignment, Identity, Submission } from '../types'
import { ThemeToggle } from '../components/ThemeToggle'
import { useToast } from '../components/Toast'

function statusLabel(status: string): string {
  switch (status) {
    case 'graded':
      return '已批改'
    case 'grading':
      return '批改中'
    case 'grading_failed':
      return '批改失败'
    case 'submitted':
      return '已提交'
    default:
      return status || '未提交'
  }
}

function fmtDeadline(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString()
}

export default function AssignmentsPage({ identity, onExpired }: { identity: Identity; onExpired: () => void }) {
  const toast = useToast()
  const [items, setItems] = useState<Assignment[]>([])
  const [activeId, setActiveId] = useState<number | null>(null)
  const [submissions, setSubmissions] = useState<Submission[]>([])
  const [mine, setMine] = useState<Submission | null>(null)
  const [explaining, setExplaining] = useState(false)
  const [busy, setBusy] = useState(false)
  const [answer, setAnswer] = useState('')

  const [title, setTitle] = useState('')
  const [prompt, setPrompt] = useState('')
  const [deadline, setDeadline] = useState('')
  const [expanded, setExpanded] = useState<number | null>(null)
  const [scoreDraft, setScoreDraft] = useState<Record<number, string>>({})

  const load = useCallback(async () => {
    try {
      const d = await api.listAssignments()
      setItems(d.items)
      if (d.items[0] && activeId === null) setActiveId(d.items[0].id)
    } catch (e) {
      if ((e as { status?: number }).status === 401) onExpired()
      else toast(describeError(e), 'error')
    }
  }, [activeId, onExpired, toast])

  const loadDetail = useCallback(async () => {
    const active = items.find((a) => a.id === activeId)
    if (!active) {
      setSubmissions([])
      setMine(null)
      return
    }
    try {
      if (identity.role === 'teacher') {
        const d = await api.listSubmissions(active.id)
        setSubmissions(d.items)
      } else if (active.my_status) {
        // 学生重进页面：把自己的提交与批改结果拉回来显示。
        try {
          setMine(await api.getMySubmission(active.id))
        } catch {
          setMine(null)
        }
      }
    } catch (e) {
      if ((e as { status?: number }).status === 401) onExpired()
      else toast(describeError(e), 'error')
    }
  }, [activeId, identity.role, items, onExpired, toast])

  useEffect(() => { void load() }, [load])
  useEffect(() => { void loadDetail() }, [loadDetail])

  const active = items.find((a) => a.id === activeId) ?? null

  async function create() {
    if (!title.trim() || !prompt.trim() || !deadline) return
    setBusy(true)
    try {
      // <input type="datetime-local"> 拿到的是本地时间，拼秒与偏移，服务端按 RFC3339 解析。
      const due = new Date(deadline)
      await api.createAssignment(title.trim(), prompt.trim(), due.toISOString())
      toast('作业已发布', 'success')
      setTitle('')
      setPrompt('')
      setDeadline('')
      await load()
    } catch (e) {
      toast(describeError(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  async function submit() {
    if (!active || !answer.trim()) return
    setBusy(true)
    setMine(null)
    try {
      // 迭代 5：批改异步执行。先 202 受理，再轮询队列任务直到完成。
      const accepted = await api.submitAssignment(active.id, answer.trim())
      toast('已受理，正在排队批改…', 'success')
      setAnswer('')
      const deadline = Date.now() + 45_000
      let status: string | undefined
      while (Date.now() < deadline) {
        const job = await api.getJob(accepted.job_id)
        status = job.status
        if (status === 'succeeded' || status === 'failed') break
        await new Promise((resolve) => setTimeout(resolve, 1000))
      }
      const sub = await api.getSubmission(accepted.submission_id)
      setMine(sub)
      if (sub.status === 'graded') toast('批改完成', 'success')
      else if (status === 'failed' || sub.status === 'grading_failed') {
        toast('批改暂时失败（可稍后重试或联系教师）', 'error')
      } else {
        toast('批改仍在排队，稍后刷新查看', 'success')
      }
      await load()
    } catch (e) {
      const err = e as { status?: number; code?: string }
      if (err.status === 401) onExpired()
      else if (err.code === 'deadline_passed') toast('已过截止时间，无法提交', 'error')
      else toast(describeError(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  async function regrade(id: number) {
    const raw = (scoreDraft[id] ?? '').trim()
    const score = Number(raw)
    if (raw === '' || !Number.isInteger(score) || score < 0 || score > 100) {
      toast('分数必须是 0–100 的整数', 'error')
      return
    }
    try {
      await api.gradeSubmission(id, score)
      toast('改分已保存', 'success')
      await loadDetail()
      await load()
    } catch (e) {
      toast(describeError(e), 'error')
    }
  }

  async function explain(id: number) {
    setExplaining(true)
    try {
      const d = await api.explainSubmission(id)
      if (identity.role === 'teacher') {
        setSubmissions((cur) => cur.map((s) => (s.id === id ? { ...s, explanation: d.explanation } : s)))
      } else if (mine && mine.id === id) {
        setMine({ ...mine, explanation: d.explanation })
      }
      toast('错题讲解已生成', 'success')
    } catch (e) {
      const err = e as { status?: number; code?: string }
      if (err.code === 'not_mistaken') toast('该提交不低于判错阈值，无需生成讲解', 'error')
      else if (err.code === 'skill_disabled') toast('「错题讲解」技能已被停用', 'error')
      else toast(describeError(e), 'error')
    } finally {
      setExplaining(false)
    }
  }

  return (
    <div className="app-shell">
      <header className="topbar">
        <div className="brand">
          <Link to="/" className="brand-mark">CampusClaw</Link>
          <span className="brand-sub">{identity.class_name} 班 · 作业</span>
        </div>
        <div className="topbar-actions">
          <span className="identity">{identity.username}（{identity.role === 'teacher' ? '教师' : '学生'}）</span>
          <ThemeToggle />
          <Link to="/" className="ghost">返回材料</Link>
        </div>
      </header>

      <main className="content platform">
        {identity.role === 'teacher' && (
          <section className="panel">
            <h2>发布作业</h2>
            <div className="form-grid">
              <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="作业标题" />
              <input type="datetime-local" value={deadline} onChange={(e) => setDeadline(e.target.value)} />
              <textarea value={prompt} onChange={(e) => setPrompt(e.target.value)} placeholder="作业要求（题目、字数、评分口径等）" rows={3} />
              <button type="button" className="primary" onClick={() => void create()} disabled={busy || !title.trim() || !prompt.trim() || !deadline}>
                发布
              </button>
            </div>
          </section>
        )}

        <section className="panel">
          <h2>作业列表</h2>
          {items.length === 0 && <p className="muted">本班还没有作业。</p>}
          <div className="list">
            {items.map((a) => (
              <div
                key={a.id}
                className={`item clickable ${a.id === activeId ? 'active' : ''}`}
                onClick={() => { setActiveId(a.id); setMine(null) }}
              >
                <b>{a.title}</b>{' '}
                <span className={`chip ${a.closed ? '' : 'chip-open'}`}>{a.closed ? '已截止' : '进行中'}</span>{' '}
                <span className="muted small">截止 {fmtDeadline(a.deadline)}</span>{' '}
                {identity.role === 'teacher' ? (
                  <span className="muted small">提交 {a.submission_count} 份</span>
                ) : (
                  <span className="muted small">
                    {a.my_status ? statusLabel(a.my_status) : '未提交'}
                    {a.my_score !== undefined && a.my_score !== null ? ` · 分数 ${a.my_score}` : ''}
                  </span>
                )}
              </div>
            ))}
          </div>
        </section>

        {active && (
          <section className="panel">
            <h2>{active.title}</h2>
            <pre className="prompt-block">{active.prompt}</pre>
            <p className="muted small">截止 {fmtDeadline(active.deadline)}</p>

            {identity.role === 'teacher' && (
              <div className="list">
                <h3>提交（{submissions.length} 份）</h3>
                {submissions.length === 0 && <p className="muted">暂未有学生提交。</p>}
                {submissions.map((s) => (
                  <div key={s.id} className="item submission">
                    <div className="submission-head" onClick={() => setExpanded(expanded === s.id ? null : s.id)}>
                      <b>{s.student_name}</b>{' '}
                      <span className="chip">{statusLabel(s.status)}</span>{' '}
                      <span className="muted small">
                        AI 分 {s.ai_score ?? '—'}
                        {s.score != null ? ` · 教师分 ${s.score}` : ''}
                      </span>
                    </div>
                    {expanded === s.id && (
                      <div className="submission-body">
                        <h4>作答</h4>
                        <pre className="prompt-block">{s.content}</pre>
                        {s.ai_feedback && <><h4>AI 评语</h4><div className="answer-text">{s.ai_feedback}</div></>}
                        <div className="regrade-row">
                          <input
                            value={scoreDraft[s.id] ?? ''}
                            onChange={(e) => setScoreDraft((cur) => ({ ...cur, [s.id]: e.target.value }))}
                            placeholder="教师改分 0-100"
                            type="number"
                            min={0}
                            max={100}
                          />
                          <button type="button" className="primary" onClick={(e) => { e.stopPropagation(); void regrade(s.id) }}>改分</button>
                          {s.is_mistake && (
                            <button type="button" className="ghost" onClick={(e) => { e.stopPropagation(); void explain(s.id) }} disabled={explaining}>
                              {s.explanation ? '查看错题讲解' : '生成错题讲解'}
                            </button>
                          )}
                        </div>
                        {s.explanation && <><h4>错题讲解</h4><div className="answer-text">{s.explanation}</div></>}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            )}

            {identity.role === 'student' && (
              <>
                {!active.closed && (
                  <div className="form-grid">
                    <textarea value={answer} onChange={(e) => setAnswer(e.target.value)} rows={6}
                      placeholder={active.my_status ? '重新作答会自动覆盖上一份并重批（教师改分保留）' : '写下你的作答…'} />
                    <button type="button" className="primary" onClick={() => void submit()} disabled={busy || !answer.trim()}>
                      {busy ? '提交并批改中…' : active.my_status ? '覆盖重交' : '提交作业'}
                    </button>
                  </div>
                )}
                {mine && (
                  <div className="answer-block">
                    <h3>批改结果</h3>
                    <div className="chips">
                      <span className="chip">状态 {statusLabel(mine.status)}</span>
                      {mine.ai_score != null && <span className="chip">AI 分 {mine.ai_score}</span>}
                      {mine.score != null && <span className="chip">教师分 {mine.score}</span>}
                      {mine.effective_score != null && <span className="chip">当前分数 {mine.effective_score}</span>}
                    </div>
                    {mine.ai_feedback ? <div className="answer-text">{mine.ai_feedback}</div> : <p className="muted">暂无评语。</p>}
                    {mine.is_mistake && (
                      <div className="regrade-row">
                        <button type="button" className="primary" onClick={() => void explain(mine.id)} disabled={explaining}>
                          {mine.explanation ? '错题讲解' : '生成错题讲解'}
                        </button>
                      </div>
                    )}
                    {mine.explanation && <div className="answer-text">{mine.explanation}</div>}
                  </div>
                )}
              </>
            )}
          </section>
        )}
      </main>
    </div>
  )
}
