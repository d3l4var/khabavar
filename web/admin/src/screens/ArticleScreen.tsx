// KHABAVAR admin panel — ArticleScreen.
//
// Lifted verbatim out of main.tsx (C.2 prep): one screen per file, so the remaining
// panel screens do not grow a 1300-line module.
import { useEffect, useState } from 'react'
import { Badge, Button, Card, Container, StateBlock, useAsync } from '../../../shared/components'
import {
  ArticleAction,
  adminArticleAction,
  adminGetArticle,
  adminUpdateArticle,
} from '../../../shared/api'
import { TRANSITIONS, ACTION_LABEL, statusTone } from './articleStatus'

export function ArticleScreen({ id }: { id: string }) {
  const detail = useAsync(() => adminGetArticle(id), [id])
  const [title, setTitle] = useState('')
  const [slug, setSlug] = useState('')
  const [summary, setSummary] = useState('')
  const [body, setBody] = useState('')
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState<string | null>(null)
  const [err, setErr] = useState<string | null>(null)

  // Seed the fields once the article arrives; the editor owns them after that.
  useEffect(() => {
    const a = detail.data?.data
    if (!a) return
    setTitle(a.title)
    setSlug(a.slug)
    setSummary(a.summary ?? '')
    setBody(a.body ?? '')
  }, [detail.data])

  const status = detail.data?.data?.status ?? ''
  const allowed = TRANSITIONS[status] ?? []

  const save = async () => {
    setBusy(true)
    setErr(null)
    setNote(null)
    try {
      await adminUpdateArticle(id, { title, slug, summary, body })
      setNote('ذخیره شد.')
      detail.retry()
    } catch (e) {
      setErr(e instanceof Error ? e.message : 'ذخیره ناموفق بود.')
    } finally {
      setBusy(false)
    }
  }

  const act = async (action: ArticleAction) => {
    setBusy(true)
    setErr(null)
    setNote(null)
    try {
      await adminArticleAction(id, action)
      setNote(`«${ACTION_LABEL[action]}» انجام شد.`)
      detail.retry()
    } catch (e) {
      setErr(e instanceof Error ? e.message : 'عملیات ناموفق بود.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Container>
      <p style={{ marginTop: 'var(--kh-space-5)' }}>
        <a href="#/articles" style={{ color: 'var(--kh-text-muted)' }}>‹ مقالات</a>
      </p>
      {detail.loading ? <StateBlock kind="loading" /> : null}
      {detail.error ? <StateBlock kind="error" message={detail.error} onRetry={detail.retry} /> : null}
      {detail.data ? (
        <>
          <h1 style={{ display: 'flex', alignItems: 'center', gap: 'var(--kh-space-2)' }}>
            {detail.data.data.title}
            <Badge tone={statusTone(status)}>{status}</Badge>
          </h1>

          <Card>
            <div style={{ display: 'grid', gap: 'var(--kh-space-2)', maxWidth: 720 }}>
              <label htmlFor="art-title">عنوان</label>
              <input id="art-title" value={title} onChange={(e) => setTitle(e.target.value)} />
              <label htmlFor="art-slug">اسلاگ</label>
              <input id="art-slug" value={slug} onChange={(e) => setSlug(e.target.value)} />
              <label htmlFor="art-summary">خلاصه</label>
              <textarea id="art-summary" rows={2} value={summary} onChange={(e) => setSummary(e.target.value)} />
              <label htmlFor="art-body">متن</label>
              <textarea id="art-body" rows={12} value={body} onChange={(e) => setBody(e.target.value)} />
              <div style={{ display: 'flex', gap: 'var(--kh-space-2)' }}>
                <Button variant="primary" onClick={save} disabled={busy}>
                  {busy ? 'در حال ذخیره…' : 'ذخیره'}
                </Button>
              </div>
            </div>
          </Card>

          <h2 style={{ marginTop: 'var(--kh-space-5)' }}>گردش کار</h2>
          {allowed.length === 0 ? (
            <StateBlock kind="empty" message={`وضعیت ${status} انتقالی ندارد.`} />
          ) : (
            <div style={{ display: 'flex', gap: 'var(--kh-space-2)', flexWrap: 'wrap' }}>
              {allowed.map((a) => (
                <Button key={a} variant={a === 'reject' || a === 'archive' ? 'ghost' : 'primary'} onClick={() => act(a)} disabled={busy}>
                  {ACTION_LABEL[a]}
                </Button>
              ))}
            </div>
          )}
          {note ? <p style={{ color: 'var(--kh-success, green)' }}>{note}</p> : null}
          {err ? <StateBlock kind="error" message={err} /> : null}

          <h2 style={{ marginTop: 'var(--kh-space-5)' }}>منابع</h2>
          {(detail.data.sources ?? []).length === 0 ? (
            <StateBlock kind="empty" message="منبعی ثبت نشده — مقاله بدون منبع منتشر نمی‌شود." />
          ) : (
            <ul>
              {detail.data.sources.map((src) => (
                <li key={src.id}>
                  {src.citation} <span style={{ color: 'var(--kh-text-muted)' }}>({src.source_type})</span>
                </li>
              ))}
            </ul>
          )}

          <h2 style={{ marginTop: 'var(--kh-space-5)' }}>موضوعات</h2>
          {(detail.data.topics ?? []).length === 0 ? (
            <StateBlock kind="empty" message="به هیچ موضوعی وصل نیست." />
          ) : (
            <div style={{ display: 'flex', gap: 'var(--kh-space-2)', flexWrap: 'wrap' }}>
              {detail.data.topics.map((t) => (
                <Badge key={t.id} tone="neutral">{t.name}</Badge>
              ))}
            </div>
          )}
        </>
      ) : null}
    </Container>
  )
}
