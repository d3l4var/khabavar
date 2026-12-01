// KHABAVAR admin panel — MediaScreen.
//
// The media library. Until this screen the panel could upload a file and then had no way to see
// it again: the only handle on an asset was the id the upload returned, so losing that id meant
// losing the file.
//
// There is no product filter because the schema has no product↔media relation — media_assets is
// referenced by categories.image_id and brands.logo_id only. A filter that pretended otherwise
// would be inventing a column.
import { useRef, useState } from 'react'
import { Badge, Button, Card, Container, StateBlock, useAsync } from '../../../shared/components'
import {
  adminListMedia,
  adminUploadMedia,
  adminDeleteMedia,
  type AdminMediaAsset,
} from '../../../shared/api'

const MEDIA_TYPES = ['IMAGE', 'VIDEO', 'DOCUMENT']

const MEDIA_LABEL: Record<string, string> = {
  IMAGE: 'تصویر',
  VIDEO: 'ویدیو',
  DOCUMENT: 'سند',
}

export function MediaScreen() {
  const [mediaType, setMediaType] = useState('')
  const [uploading, setUploading] = useState(false)
  const [form, setForm] = useState({ type: 'IMAGE', alt: '' })
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<string | null>(null)
  const fileRef = useRef<HTMLInputElement | null>(null)
  const assets = useAsync(() => adminListMedia(mediaType), [mediaType])

  const upload = async () => {
    const file = fileRef.current?.files?.[0]
    if (!file) {
      setMsg('یک فایل انتخاب کنید.')
      return
    }
    setBusy(true)
    setMsg(null)
    try {
      await adminUploadMedia(file, form.type, form.alt.trim())
      if (fileRef.current) fileRef.current.value = ''
      setForm({ type: form.type, alt: '' })
      setUploading(false)
      assets.retry()
    } catch (e) {
      setMsg(e instanceof Error ? e.message : 'بارگذاری ناموفق بود.')
    } finally {
      setBusy(false)
    }
  }

  const remove = async (id: string) => {
    setMsg(null)
    try {
      await adminDeleteMedia(id)
      assets.retry()
    } catch (e) {
      setMsg(e instanceof Error ? e.message : 'حذف ناموفق بود.')
    }
  }

  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>رسانه</h1>
      <div style={{ display: 'flex', gap: 'var(--kh-space-2)', marginBottom: 'var(--kh-space-4)', flexWrap: 'wrap' }}>
        {['', ...MEDIA_TYPES].map((t) => (
          <Button key={t || 'all'} variant={mediaType === t ? 'primary' : 'ghost'} onClick={() => setMediaType(t)}>
            {t ? MEDIA_LABEL[t] : 'همه'}
          </Button>
        ))}
        <Button variant="primary" onClick={() => setUploading((v) => !v)}>
          بارگذاری فایل
        </Button>
      </div>

      {uploading ? (
        <Card>
          <div style={{ display: 'grid', gap: 'var(--kh-space-2)', maxWidth: 480 }}>
            <label htmlFor="media-file">فایل (حداکثر ۲۵ مگابایت)</label>
            <input id="media-file" type="file" ref={fileRef} />
            <label htmlFor="media-type">نوع</label>
            <select id="media-type" value={form.type} onChange={(e) => setForm({ ...form, type: e.target.value })}>
              {MEDIA_TYPES.map((t) => (
                <option key={t} value={t}>
                  {MEDIA_LABEL[t]}
                </option>
              ))}
            </select>
            <label htmlFor="media-alt">متن جایگزین</label>
            <input id="media-alt" value={form.alt} onChange={(e) => setForm({ ...form, alt: e.target.value })} />
            {msg ? <StateBlock kind="error" message={msg} /> : null}
            <Button variant="primary" onClick={upload} disabled={busy}>
              {busy ? 'در حال بارگذاری…' : 'بارگذاری'}
            </Button>
          </div>
        </Card>
      ) : null}

      {msg && !uploading ? <StateBlock kind="error" message={msg} /> : null}
      {assets.loading ? <StateBlock kind="loading" /> : null}
      {assets.error ? <StateBlock kind="error" message={assets.error} onRetry={assets.retry} /> : null}
      {assets.data && (assets.data.data ?? []).length === 0 ? (
        <StateBlock kind="empty" message="رسانه‌ای با این فیلتر نیست." />
      ) : null}
      {assets.data && (assets.data.data ?? []).length > 0 ? (
        <table style={{ width: '100%', borderCollapse: 'collapse' }}>
          <thead>
            <tr style={{ textAlign: 'start', color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
              <th>نوع</th>
              <th>مسیر</th>
              <th>متن جایگزین</th>
              <th>تاریخ</th>
              <th>اقدام</th>
            </tr>
          </thead>
          <tbody>
            {(assets.data.data ?? []).map((a: AdminMediaAsset) => (
              <tr key={a.id} style={{ borderTop: '1px solid var(--kh-border)' }}>
                <td style={{ padding: 'var(--kh-space-2)' }}>
                  <Badge tone="neutral">{MEDIA_LABEL[a.media_type] ?? a.media_type}</Badge>
                </td>
                <td style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>{a.storage_key}</td>
                <td style={{ fontSize: 'var(--kh-text-sm)' }}>{a.alt_text || '—'}</td>
                <td style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
                  {new Date(a.created_at).toLocaleDateString('fa-IR')}
                </td>
                <td>
                  <Button variant="ghost" onClick={() => remove(a.id)}>
                    حذف
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
    </Container>
  )
}
