// Product detail: edit fields, variants, and the pricing chain (cost → price → approve).
//
// The publish gate is enforced server-side (MA-1/MA-6), so this screen never decides
// whether a product may publish: it shows the gate state the API reports and lets the
// operator fill the missing fields.
import { useState } from 'react'
import { Badge, Button, Card, Container, StateBlock, useAsync } from '../../shared/components'
import {
  adminApprovePriceRecord,
  adminCreateCostRecord,
  adminCreatePriceRecord,
  adminAttachProductMedia,
  adminCreateVariant,
  adminDetachProductMedia,
  adminGetProduct,
  adminListMedia,
  adminListPriceRecords,
  adminListProductMedia,
  adminPatchProduct,
  adminPublishProduct,
  formatToman,
  listCategories,
  type CategoryNode,
  type AdminVariant,
} from '../../shared/api'

const field: React.CSSProperties = {
  width: '100%',
  padding: 'var(--kh-space-2)',
  borderRadius: 'var(--kh-radius-sm)',
  border: '1px solid var(--kh-border)',
  background: 'var(--kh-surface)',
  color: 'var(--kh-text)',
  font: 'inherit',
}

function VariantPanel({ v }: { v: AdminVariant }) {
  const prices = useAsync(() => adminListPriceRecords(v.id), [v.id])
  const [cost, setCost] = useState({ purchase_cost: '', supply_type: 'OWNED_INVENTORY' })
  const [price, setPrice] = useState('')
  const [msg, setMsg] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const run = async (fn: () => Promise<unknown>, ok: string) => {
    setBusy(true)
    setMsg(null)
    try {
      await fn()
      setMsg(ok)
      prices.retry()
    } catch (err) {
      setMsg(err instanceof Error ? err.message : 'عملیات ناموفق بود.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Card>
      <div style={{ display: 'flex', gap: 'var(--kh-space-3)', alignItems: 'center', flexWrap: 'wrap' }}>
        <strong>{v.sku}</strong>
        <Badge tone="neutral">{v.status}</Badge>
      </div>

      <div style={{ display: 'grid', gap: 'var(--kh-space-2)', marginTop: 'var(--kh-space-3)', maxWidth: '420px' }}>
        <div style={{ display: 'flex', gap: 'var(--kh-space-2)' }}>
          <input
            placeholder="بهای تمام‌شده (ریال)"
            value={cost.purchase_cost}
            onChange={(e) => setCost({ ...cost, purchase_cost: e.target.value })}
            style={field}
            inputMode="numeric"
          />
          <Button
            variant="ghost"
            disabled={busy || !cost.purchase_cost}
            onClick={() =>
              run(
                () =>
                  adminCreateCostRecord(v.id, {
                    supply_type: cost.supply_type,
                    purchase_cost: Number(cost.purchase_cost),
                  }),
                'بهای تمام‌شده ثبت شد.',
              )
            }
          >
            ثبت هزینه
          </Button>
        </div>
        <div style={{ display: 'flex', gap: 'var(--kh-space-2)' }}>
          <input
            placeholder="قیمت فروش (ریال)"
            value={price}
            onChange={(e) => setPrice(e.target.value)}
            style={field}
            inputMode="numeric"
          />
          <Button
            variant="ghost"
            disabled={busy || !price}
            onClick={() => run(() => adminCreatePriceRecord(v.id, { selling_price: Number(price) }), 'قیمت پیشنهادی ثبت شد.')}
          >
            ثبت قیمت
          </Button>
        </div>
      </div>

      {msg ? <p style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>{msg}</p> : null}

      {prices.loading ? <StateBlock kind="loading" /> : null}
      {prices.error ? <StateBlock kind="error" message={prices.error} onRetry={prices.retry} /> : null}
      {prices.data && (prices.data.data ?? []).length === 0 ? (
        <p style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>قیمتی ثبت نشده — این گزینه قابل فروش نیست.</p>
      ) : null}
      {prices.data && (prices.data.data ?? []).length > 0 ? (
        <ul style={{ listStyle: 'none', padding: 0, display: 'grid', gap: 'var(--kh-space-2)', marginTop: 'var(--kh-space-3)' }}>
          {(prices.data.data ?? []).map((p) => (
            <li key={p.id} style={{ display: 'flex', gap: 'var(--kh-space-3)', alignItems: 'center', flexWrap: 'wrap' }}>
              <span>{formatToman(p.selling_price)}</span>
              <Badge tone={p.approved_by ? 'success' : 'warning'}>{p.approved_by ? 'APPROVED' : 'PENDING_APPROVAL'}</Badge>
              {!p.approved_by ? (
                <Button
                  variant="ghost"
                  disabled={busy}
                  onClick={() => run(() => adminApprovePriceRecord(p.id), 'قیمت تأیید شد.')}
                >
                  تأیید قیمت
                </Button>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
    </Card>
  )
}

export function ProductDetailScreen({ id }: { id: string }) {
  const product = useAsync(() => adminGetProduct(id), [id])
  const [form, setForm] = useState<Record<string, string>>({})
  const [sku, setSku] = useState('')
  const [msg, setMsg] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  if (product.loading) return <Container><StateBlock kind="loading" /></Container>
  if (product.error) return <Container><StateBlock kind="error" message={product.error} onRetry={product.retry} /></Container>
  if (!product.data) return <Container><StateBlock kind="empty" message="محصول پیدا نشد." /></Container>

  const p = product.data
  const value = (k: string, fallback?: string) => (form[k] !== undefined ? form[k] : fallback ?? '')

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setMsg(null)
    try {
      const patch: Record<string, unknown> = {}
      for (const [k, v] of Object.entries(form)) if (v !== '') patch[k] = v
      if (Object.keys(patch).length === 0) {
        setMsg('تغییری وارد نشده است.')
        return
      }
      await adminPatchProduct(id, patch)
      setMsg('ذخیره شد.')
      setForm({})
      product.retry()
    } catch (err) {
      setMsg(err instanceof Error ? err.message : 'ذخیره ناموفق بود.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Container>
      <p style={{ marginTop: 'var(--kh-space-5)' }}>
        <a href="#/products">‹ محصولات</a>
      </p>
      <h1>{p.title}</h1>
      <p style={{ display: 'flex', gap: 'var(--kh-space-3)', alignItems: 'center', flexWrap: 'wrap' }}>
        <Badge tone={p.status === 'PUBLISHED' ? 'success' : 'neutral'}>{p.status}</Badge>
        <Badge tone={p.publish_gate_satisfied ? 'success' : 'error'}>
          {p.publish_gate_satisfied ? 'دروازهٔ انتشار کامل' : 'دروازهٔ انتشار ناقص'}
        </Badge>
        <span style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>{p.slug}</span>
        {p.status !== 'PUBLISHED' ? (
          <Button
            disabled={busy || !p.publish_gate_satisfied}
            onClick={async () => {
              setBusy(true)
              try {
                await adminPublishProduct(id)
                setMsg('محصول منتشر شد.')
                product.retry()
              } catch (err) {
                setMsg(err instanceof Error ? err.message : 'انتشار ناموفق بود.')
              } finally {
                setBusy(false)
              }
            }}
          >
            انتشار
          </Button>
        ) : null}
      </p>

      <h2>ویرایش</h2>
      <form onSubmit={save} style={{ display: 'grid', gap: 'var(--kh-space-2)', maxWidth: '560px' }}>
        <label>
          عنوان
          <input value={value('title', p.title)} onChange={(e) => setForm({ ...form, title: e.target.value })} style={field} />
        </label>
        <label>
          خلاصه
          <input
            value={value('short_description', p.short_description)}
            onChange={(e) => setForm({ ...form, short_description: e.target.value })}
            style={field}
          />
        </label>
        <label>
          توضیح
          <textarea
            value={value('description', p.description)}
            onChange={(e) => setForm({ ...form, description: e.target.value })}
            rows={3}
            style={field}
          />
        </label>
        <label>
          منبع مشخصات
          <input value={value('spec_source', p.spec_source)} onChange={(e) => setForm({ ...form, spec_source: e.target.value })} style={field} />
        </label>
        <label>
          ارتباط با خواب
          <select value={value('sleep_relevance', p.sleep_relevance)} onChange={(e) => setForm({ ...form, sleep_relevance: e.target.value })} style={field}>
            <option value="">—</option>
            <option value="SLEEP_RELATED">SLEEP_RELATED</option>
            <option value="SLEEP_ADJACENT">SLEEP_ADJACENT</option>
            <option value="NOT_RELATED">NOT_RELATED</option>
          </select>
        </label>
        {msg ? <p style={{ color: 'var(--kh-text-muted)' }}>{msg}</p> : null}
        <Button type="submit" disabled={busy}>
          ذخیره
        </Button>
      </form>

      <CategoryPicker productId={id} selected={p.category_ids ?? []} onSaved={() => product.retry()} />

      <ProductMediaPanel productId={id} />

      <h2 style={{ marginTop: 'var(--kh-space-6)' }}>گزینه‌ها و قیمت</h2>
      <div style={{ display: 'grid', gap: 'var(--kh-space-3)' }}>
        {(p.variants ?? []).map((v) => (
          <VariantPanel key={v.id} v={v} />
        ))}
        {(p.variants ?? []).length === 0 ? (
          <StateBlock kind="empty" message="این محصول هنوز گزینه‌ای ندارد؛ بدون گزینه قابل فروش نیست." />
        ) : null}
      </div>

      <form
        onSubmit={async (e) => {
          e.preventDefault()
          setBusy(true)
          try {
            await adminCreateVariant({ product_id: id, sku: sku.trim() })
            setSku('')
            setMsg('گزینه اضافه شد.')
            product.retry()
          } catch (err) {
            setMsg(err instanceof Error ? err.message : 'افزودن گزینه ناموفق بود.')
          } finally {
            setBusy(false)
          }
        }}
        style={{ display: 'flex', gap: 'var(--kh-space-2)', marginTop: 'var(--kh-space-3)', maxWidth: '420px' }}
      >
        <input placeholder="SKU گزینهٔ جدید" value={sku} onChange={(e) => setSku(e.target.value)} style={field} required />
        <Button type="submit" disabled={busy}>
          افزودن گزینه
        </Button>
      </form>
    </Container>
  )
}

// CategoryPicker edits the product's category set. The list is the public category
// tree; PATCH replaces the whole set, so the current selection is loaded from the
// product first — an operator can never silently wipe categories they cannot see.
function CategoryPicker({
  productId,
  selected,
  onSaved,
}: {
  productId: string
  selected: string[]
  onSaved: () => void
}) {
  const tree = useAsync(() => listCategories(), [])
  const [picked, setPicked] = useState<string[]>(selected)
  const [msg, setMsg] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const flat = (nodes: CategoryNode[], depth = 0): Array<{ id: string; label: string }> =>
    nodes.flatMap((n) => [
      { id: n.id, label: `${'— '.repeat(depth)}${n.name}` },
      ...(n.children ? flat(n.children, depth + 1) : []),
    ])

  const toggle = (id: string) =>
    setPicked((cur) => (cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id]))

  return (
    <section style={{ marginTop: 'var(--kh-space-5)' }}>
      <h2>دسته‌بندی‌ها</h2>
      {tree.loading ? <StateBlock kind="loading" /> : null}
      {tree.error ? <StateBlock kind="error" message={tree.error} onRetry={tree.retry} /> : null}
      {tree.data ? (
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 'var(--kh-space-2)', maxWidth: '640px' }}>
          {flat(tree.data.data ?? []).map((c) => (
            <label
              key={c.id}
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: 'var(--kh-space-1)',
                padding: 'var(--kh-space-1) var(--kh-space-2)',
                border: '1px solid var(--kh-border)',
                borderRadius: 'var(--kh-radius-sm)',
                fontSize: 'var(--kh-text-sm)',
              }}
            >
              <input type="checkbox" checked={picked.includes(c.id)} onChange={() => toggle(c.id)} />
              {c.label}
            </label>
          ))}
        </div>
      ) : null}
      <div style={{ marginTop: 'var(--kh-space-2)', display: 'flex', gap: 'var(--kh-space-2)', alignItems: 'center' }}>
        <Button
          variant="ghost"
          disabled={busy}
          onClick={async () => {
            setBusy(true)
            setMsg(null)
            try {
              await adminPatchProduct(productId, { category_ids: picked })
              setMsg('دسته‌بندی‌ها ذخیره شد.')
              onSaved()
            } catch (err) {
              setMsg(err instanceof Error ? err.message : 'ذخیره ناموفق بود.')
            } finally {
              setBusy(false)
            }
          }}
        >
          ذخیرهٔ دسته‌بندی
        </Button>
        {msg ? <span style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>{msg}</span> : null}
      </div>
    </section>
  )
}

// ProductMediaPanel is the product↔media relation the panel could not reach before: the media
// library (GET /admin/media) lists the files, and this section says which of them belong to
// this product. Until it existed, a product in this shop could not carry an image at all —
// product_media had been in the schema since 000002_catalog with no code touching it.
//
// The picker is the library, not a free-text storage_key, so an operator cannot attach a key
// that points at nothing.
function ProductMediaPanel({ productId }: { productId: string }) {
  const attached = useAsync(() => adminListProductMedia(productId), [productId])
  const library = useAsync(() => adminListMedia('', 1, 100), [])
  const [pick, setPick] = useState('')
  const [alt, setAlt] = useState('')
  const [msg, setMsg] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const attach = async () => {
    const asset = (library.data?.data ?? []).find((a) => a.id === pick)
    if (!asset) {
      setMsg('یک فایل از کتابخانه انتخاب کنید.')
      return
    }
    setBusy(true)
    setMsg(null)
    try {
      await adminAttachProductMedia(productId, {
        storage_key: asset.storage_key,
        media_type: asset.media_type,
        alt_text: alt,
      })
      setMsg('رسانه به محصول متصل شد.')
      setPick('')
      setAlt('')
      attached.retry()
    } catch (err) {
      setMsg(err instanceof Error ? err.message : 'اتصال ناموفق بود.')
    } finally {
      setBusy(false)
    }
  }

  const detach = async (mediaId: string) => {
    setBusy(true)
    setMsg(null)
    try {
      await adminDetachProductMedia(productId, mediaId)
      setMsg('رسانه از محصول جدا شد؛ فایل در کتابخانه باقی است.')
      attached.retry()
    } catch (err) {
      setMsg(err instanceof Error ? err.message : 'جداسازی ناموفق بود.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <section style={{ marginTop: 'var(--kh-space-6)' }}>
      <h2>رسانه</h2>
      {attached.loading ? <StateBlock kind="loading" /> : null}
      {attached.error ? <StateBlock kind="error" message={attached.error} onRetry={attached.retry} /> : null}
      {attached.data ? (
        attached.data.data.length === 0 ? (
          <StateBlock kind="empty" message="این محصول هنوز تصویری ندارد." />
        ) : (
          <ul style={{ listStyle: 'none', padding: 0, margin: 0, display: 'grid', gap: 'var(--kh-space-2)' }}>
            {attached.data.data.map((m) => (
              <li
                key={m.id}
                style={{
                  display: 'flex',
                  gap: 'var(--kh-space-3)',
                  alignItems: 'center',
                  padding: 'var(--kh-space-2)',
                  border: '1px solid var(--kh-border)',
                  borderRadius: 'var(--kh-radius-sm)',
                }}
              >
                <Badge tone="neutral">{m.media_type}</Badge>
                <code style={{ fontSize: 'var(--kh-text-xs)' }}>{m.storage_key}</code>
                {m.alt_text ? <span style={{ color: 'var(--kh-text-muted)' }}>{m.alt_text}</span> : null}
                <span style={{ marginInlineStart: 'auto' }}>
                  <Button variant="ghost" disabled={busy} onClick={() => detach(m.id)}>
                    جدا کردن
                  </Button>
                </span>
              </li>
            ))}
          </ul>
        )
      ) : null}

      <div style={{ marginTop: 'var(--kh-space-3)', display: 'flex', gap: 'var(--kh-space-2)', flexWrap: 'wrap', maxWidth: '720px' }}>
        <select value={pick} onChange={(e) => setPick(e.target.value)} style={{ ...field, flex: '1 1 260px' }}>
          <option value="">— انتخاب از کتابخانه —</option>
          {(library.data?.data ?? []).map((a) => (
            <option key={a.id} value={a.id}>
              {a.media_type} · {a.storage_key}
            </option>
          ))}
        </select>
        <input
          placeholder="متن جایگزین (alt)"
          value={alt}
          onChange={(e) => setAlt(e.target.value)}
          style={{ ...field, flex: '1 1 200px' }}
        />
        <Button disabled={busy || !pick} onClick={attach}>
          اتصال
        </Button>
      </div>
      {library.error ? (
        <p style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
          کتابخانه بارگذاری نشد: {library.error}
        </p>
      ) : null}
      {msg ? <p style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>{msg}</p> : null}
    </section>
  )
}
