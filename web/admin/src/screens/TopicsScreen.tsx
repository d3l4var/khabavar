// KHABAVAR admin panel — TopicsScreen.
//
// Lifted verbatim out of main.tsx (C.2 prep): one screen per file, so the remaining
// panel screens do not grow a 1300-line module.
import { useState } from 'react'
import { Badge, Button, Card, Container, StateBlock, useAsync } from '../../../shared/components'
import {
  AdminTopic,
  adminCreateTopic,
  adminListTopics,
} from '../../../shared/api'

export function TopicsScreen() {
  const topics = useAsync(() => adminListTopics(), [])
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<string | null>(null)

  const create = async () => {
    setBusy(true)
    setErr(null)
    try {
      await adminCreateTopic({ name, slug, status: 'ACTIVE' })
      setName('')
      setSlug('')
      topics.retry()
    } catch (e) {
      setErr(e instanceof Error ? e.message : 'ایجاد موضوع ناموفق بود.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>موضوعات</h1>
      <Card>
        <div style={{ display: 'grid', gap: 'var(--kh-space-2)', maxWidth: 420 }}>
          <label htmlFor="topic-name">نام</label>
          <input id="topic-name" value={name} onChange={(e) => setName(e.target.value)} />
          <label htmlFor="topic-slug">اسلاگ</label>
          <input id="topic-slug" value={slug} onChange={(e) => setSlug(e.target.value)} />
          {err ? <StateBlock kind="error" message={err} /> : null}
          <Button variant="primary" onClick={create} disabled={busy || !name || !slug}>
            {busy ? 'در حال ایجاد…' : 'افزودن موضوع'}
          </Button>
        </div>
      </Card>

      {topics.loading ? <StateBlock kind="loading" /> : null}
      {topics.error ? <StateBlock kind="error" message={topics.error} onRetry={topics.retry} /> : null}
      {topics.data && (topics.data.data ?? []).length === 0 ? <StateBlock kind="empty" message="موضوعی نیست." /> : null}
      {topics.data && (topics.data.data ?? []).length > 0 ? (
        <table style={{ width: '100%', borderCollapse: 'collapse', marginTop: 'var(--kh-space-4)' }}>
          <thead>
            <tr style={{ textAlign: 'start', color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
              <th>نام</th>
              <th>اسلاگ</th>
              <th>وضعیت</th>
            </tr>
          </thead>
          <tbody>
            {(topics.data.data ?? []).map((t: AdminTopic) => (
              <tr key={t.id} style={{ borderTop: '1px solid var(--kh-border)' }}>
                <td style={{ padding: 'var(--kh-space-2)' }}>{t.name}</td>
                <td style={{ color: 'var(--kh-text-muted)' }}>/{t.slug}</td>
                <td>
                  <Badge tone={t.status === 'ACTIVE' ? 'success' : 'neutral'}>{t.status}</Badge>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
    </Container>
  )
}
