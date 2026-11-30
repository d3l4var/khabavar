// KHABAVAR admin panel — ProductsScreen.
//
// Lifted verbatim out of main.tsx (C.2 prep): one screen per file, so the remaining
// panel screens do not grow a 1300-line module.
import { useState } from 'react'
import { Badge, Button, Card, Container, StateBlock, useAsync } from '../../../shared/components'
import {
  AdminProductRow,
  adminCreateProduct,
  adminListProducts,
  adminPatchProduct,
  adminPublishProduct,
} from '../../../shared/api'

export function ProductsScreen() {
  const [q, setQ] = useState('')
  const [submitted, setSubmitted] = useState('')
  const products = useAsync(() => adminListProducts('', submitted), [submitted])
  const [busy, setBusy] = useState<string | null>(null)
  const [msg, setMsg] = useState<string | null>(null)

  const publish = async (id: string) => {
    setBusy(id)
    setMsg(null)
    try {
      await adminPublishProduct(id)
      setMsg('محصول منتشر شد.')
      products.retry()
    } catch (err) {
      setMsg(err instanceof Error ? err.message : 'انتشار ناموفق بود.')
    } finally {
      setBusy(null)
    }
  }

  const fillGate = async (id: string) => {
    setBusy(id)
    setMsg(null)
    try {
      await adminPatchProduct(id, {
        sleep_relevance: 'SLEEP_RELATED',
        spec_source: 'برگه فنی سازنده',
        spec_last_reviewed_at: new Date().toISOString(),
      })
      setMsg('فیلدهای دروازهٔ انتشار ثبت شد.')
      products.retry()
    } catch (err) {
      setMsg(err instanceof Error ? err.message : 'ویرایش ناموفق بود.')
    } finally {
      setBusy(null)
    }
  }

  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>محصولات</h1>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          setSubmitted(q.trim())
        }}
        style={{ display: 'flex', gap: 'var(--kh-space-2)', margin: 'var(--kh-space-3) 0' }}
      >
        <input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="عنوان یا اسلاگ…"
          aria-label="جست‌وجوی محصول"
          style={{ flex: 1, padding: 'var(--kh-space-3)', borderRadius: 'var(--kh-radius-sm)', border: '1px solid var(--kh-border)', background: 'var(--kh-surface)', color: 'var(--kh-text)', font: 'inherit' }}
        />
        <Button type="submit">جست‌وجو</Button>
      </form>

      <NewProductForm onCreated={(id) => { window.location.hash = `#/product/${encodeURIComponent(id)}` }} />

      {msg ? <p style={{ color: 'var(--kh-text-muted)' }}>{msg}</p> : null}
      {products.loading ? <StateBlock kind="loading" /> : null}
      {products.error ? <StateBlock kind="error" message={products.error} onRetry={products.retry} /> : null}
      {products.data && (products.data.data ?? []).length === 0 ? <StateBlock kind="empty" message="محصولی نیست." /> : null}
      {products.data && (products.data.data ?? []).length > 0 ? (
        <div style={{ display: 'grid', gap: 'var(--kh-space-3)' }}>
          {(products.data.data ?? []).map((p: AdminProductRow) => (
            <Card key={p.id}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 'var(--kh-space-3)', flexWrap: 'wrap' }}>
                <a href={`#/product/${encodeURIComponent(p.id)}`} style={{ color: 'var(--kh-text)' }}>
                  <strong>{p.title}</strong>
                </a>
                <Badge tone={p.status === 'PUBLISHED' ? 'success' : p.status === 'PAUSED' ? 'warning' : 'neutral'}>{p.status}</Badge>
                <Badge tone={p.publish_gate_satisfied ? 'success' : 'error'}>
                  {p.publish_gate_satisfied ? 'دروازهٔ انتشار کامل' : 'دروازهٔ انتشار ناقص'}
                </Badge>
                <span style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>{p.slug}</span>
                <div style={{ marginInlineStart: 'auto', display: 'flex', gap: 'var(--kh-space-2)' }}>
                  {!p.publish_gate_satisfied ? (
                    <Button variant="ghost" onClick={() => fillGate(p.id)} disabled={busy === p.id}>
                      تکمیل دروازه
                    </Button>
                  ) : null}
                  {p.status !== 'PUBLISHED' ? (
                    <Button onClick={() => publish(p.id)} disabled={busy === p.id || !p.publish_gate_satisfied}>
                      انتشار
                    </Button>
                  ) : null}
                </div>
              </div>
            </Card>
          ))}
        </div>
      ) : null}
    </Container>
  )
}

export function productCreateMessage(err: unknown): string {
  const raw = err instanceof Error ? err.message : ''
  if (raw.includes('duplicate_slug') || raw.includes('slug already exists')) {
    return 'این اسلاگ قبلاً استفاده شده است. اسلاگ دیگری انتخاب کنید.'
  }
  if (raw.includes('slug required')) return 'اسلاگ الزامی است.'
  if (raw.includes('invalid_body')) return 'اطلاعات فرم کامل نیست.'
  return raw || 'ایجاد محصول ناموفق بود.'
}

export function NewProductForm({ onCreated }: { onCreated: (id: string) => void }) {
  const [open, setOpen] = useState(false)
  const [form, setForm] = useState({ title: '', slug: '', short_description: '' })
  const [msg, setMsg] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const field: React.CSSProperties = {
    width: '100%',
    padding: 'var(--kh-space-2)',
    borderRadius: 'var(--kh-radius-sm)',
    border: '1px solid var(--kh-border)',
    background: 'var(--kh-surface)',
    color: 'var(--kh-text)',
    font: 'inherit',
  }

  if (!open) {
    return (
      <div style={{ margin: 'var(--kh-space-3) 0' }}>
        <Button onClick={() => setOpen(true)}>محصول جدید</Button>
      </div>
    )
  }

  return (
    <form
      onSubmit={async (e) => {
        e.preventDefault()
        setBusy(true)
        setMsg(null)
        try {
          const slug =
            form.slug.trim() ||
            form.title
              .trim()
              .toLowerCase()
              .replace(/[^\p{L}\p{N}]+/gu, '-')
              .replace(/^-|-$/g, '')
          const created = await adminCreateProduct({
            title: form.title.trim(),
            slug,
            short_description: form.short_description.trim() || undefined,
          })
          setForm({ title: '', slug: '', short_description: '' })
          setOpen(false)
          onCreated(created.id)
        } catch (err) {
          setMsg(productCreateMessage(err))
        } finally {
          setBusy(false)
        }
      }}
      style={{ display: 'grid', gap: 'var(--kh-space-2)', maxWidth: '520px', margin: 'var(--kh-space-3) 0' }}
    >
      <label>
        عنوان
        <input value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} required style={field} />
      </label>
      <label>
        اسلاگ (اختیاری)
        <input value={form.slug} onChange={(e) => setForm({ ...form, slug: e.target.value })} style={field} placeholder="auto" />
      </label>
      <label>
        خلاصه
        <input
          value={form.short_description}
          onChange={(e) => setForm({ ...form, short_description: e.target.value })}
          style={field}
        />
      </label>
      {msg ? <p style={{ color: 'var(--kh-text-muted)' }}>{msg}</p> : null}
      <div style={{ display: 'flex', gap: 'var(--kh-space-2)' }}>
        <Button type="submit" disabled={busy}>
          ایجاد
        </Button>
        <Button type="button" variant="ghost" onClick={() => setOpen(false)}>
          انصراف
        </Button>
      </div>
    </form>
  )
}
