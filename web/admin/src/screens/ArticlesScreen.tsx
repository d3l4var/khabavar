// KHABAVAR admin panel — ArticlesScreen.
//
// Lifted verbatim out of main.tsx (C.2 prep): one screen per file, so the remaining
// panel screens do not grow a 1300-line module.
import { useState } from 'react'
import { Badge, Button, Card, Container, StateBlock, useAsync } from '../../../shared/components'
import {
  AdminArticle,
  adminCreateArticle,
  adminListArticles,
} from '../../../shared/api'
import { ARTICLE_STATUSES, statusTone } from './articleStatus'

export function ArticlesScreen() {
  const [status, setStatus] = useState('')
  const [creating, setCreating] = useState(false)
  const [title, setTitle] = useState('')
  const [slug, setSlug] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<string | null>(null)
  const articles = useAsync(() => adminListArticles(status), [status])

  const create = async () => {
    setBusy(true)
    setErr(null)
    try {
      await adminCreateArticle({ title, slug, body: '', summary: '', language: 'fa' })
      setCreating(false)
      setTitle('')
      setSlug('')
      articles.retry()
    } catch (e) {
      setErr(e instanceof Error ? e.message : 'ایجاد مقاله ناموفق بود.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>مقالات</h1>
      <div style={{ display: 'flex', gap: 'var(--kh-space-2)', marginBottom: 'var(--kh-space-4)', flexWrap: 'wrap' }}>
        {['', ...ARTICLE_STATUSES].map((s) => (
          <Button key={s || 'all'} variant={status === s ? 'primary' : 'ghost'} onClick={() => setStatus(s)}>
            {s || 'همه'}
          </Button>
        ))}
        <Button variant="primary" onClick={() => setCreating((v) => !v)}>
          مقالهٔ جدید
        </Button>
      </div>

      {creating ? (
        <Card>
          <div style={{ display: 'grid', gap: 'var(--kh-space-2)', maxWidth: 480 }}>
            <label htmlFor="new-article-title">عنوان</label>
            <input id="new-article-title" value={title} onChange={(e) => setTitle(e.target.value)} />
            <label htmlFor="new-article-slug">اسلاگ</label>
            <input id="new-article-slug" value={slug} onChange={(e) => setSlug(e.target.value)} placeholder="deep-sleep" />
            {err ? <StateBlock kind="error" message={err} /> : null}
            <Button variant="primary" onClick={create} disabled={busy || !title || !slug}>
              {busy ? 'در حال ایجاد…' : 'ایجاد'}
            </Button>
          </div>
        </Card>
      ) : null}

      {articles.loading ? <StateBlock kind="loading" /> : null}
      {articles.error ? <StateBlock kind="error" message={articles.error} onRetry={articles.retry} /> : null}
      {articles.data && (articles.data.data ?? []).length === 0 ? (
        <StateBlock kind="empty" message="مقاله‌ای با این فیلتر نیست." />
      ) : null}
      {articles.data && (articles.data.data ?? []).length > 0 ? (
        <table style={{ width: '100%', borderCollapse: 'collapse' }}>
          <thead>
            <tr style={{ textAlign: 'start', color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
              <th>عنوان</th>
              <th>اسلاگ</th>
              <th>وضعیت</th>
              <th>به‌روزرسانی</th>
            </tr>
          </thead>
          <tbody>
            {(articles.data.data ?? []).map((a: AdminArticle) => (
              <tr key={a.id} style={{ borderTop: '1px solid var(--kh-border)' }}>
                <td style={{ padding: 'var(--kh-space-2)' }}>
                  <a href={`#/article/${encodeURIComponent(a.id)}`} style={{ color: 'var(--kh-text)' }}>
                    {a.title}
                  </a>
                </td>
                <td style={{ color: 'var(--kh-text-muted)' }}>/{a.slug}</td>
                <td>
                  <Badge tone={statusTone(a.status)}>{a.status}</Badge>
                </td>
                <td style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
                  {new Date(a.updated_at).toLocaleDateString('fa-IR')}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
    </Container>
  )
}
