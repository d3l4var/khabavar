// KHABAVAR — admin panel (admin.khabavar.ir).
//
// The API enforces RBAC per route (authorization.Require + the seeded permission
// matrix), so this app never decides permissions itself: it shows whatever the API
// allows and surfaces a 403 verbatim. That keeps the single source of truth in the
// seed (IAM §۱) instead of duplicating the matrix in the client.
//
// Auth: the OIDC Authorization-Code + PKCE client is a later step, so for now the
// operator pastes a session token; it is kept in sessionStorage and sent as Bearer.
import { useEffect, useMemo, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { Badge, Button, Card, Container, Footer, Grid, Header, StateBlock, useAsync } from '../../shared/components'
import {
  adminListAudit,
  adminListArticles,
  adminGetArticle,
  adminCreateArticle,
  adminUpdateArticle,
  adminArticleAction,
  adminListTopics,
  adminCreateTopic,
  type AdminArticle,
  type AdminTopic,
  type ArticleAction,
  adminListOrders,
  beginOIDCLogin,
  completeOIDCLogin,
  adminListProducts,
  adminCreateProduct,
  adminListRoles,
  adminListStock,
  adminListWarehouses,
  adminListReturns,
  adminDecideReturn,
  adminReceiveReturn,
  adminRefundReturn,
  adminPatchProduct,
  adminPublishProduct,
  adminRecordMovement,
  adminToken,
  formatToman,
  setAdminToken,
  type AdminOrder,
  type AdminProductRow,
  getDashboard,
  type DaySales,
} from '../../shared/api'
import { ErrorBoundary } from '../../shared/ErrorBoundary'
import '../../shared/tokens.css'
import { ProductDetailScreen } from './ProductDetail'

const NAV = [
  { label: 'داشبورد', href: '#/dashboard' },
  { label: 'سفارش‌ها', href: '#/orders' },
  { label: 'محصولات', href: '#/products' },
  { label: 'انبار', href: '#/stock' },
  { label: 'مرجوعی‌ها', href: '#/returns' },
  { label: 'مقالات', href: '#/articles' },
  { label: 'موضوعات', href: '#/topics' },
  { label: 'Audit', href: '#/audit' },
  { label: 'نقش‌ها', href: '#/roles' },
]

function useHashRoute() {
  const [hash, setHash] = useState(() => window.location.hash || '#/orders')
  useEffect(() => {
    const onChange = () => setHash(window.location.hash || '#/orders')
    window.addEventListener('hashchange', onChange)
    return () => window.removeEventListener('hashchange', onChange)
  }, [])
  return hash
}

function LoginScreen({ initialError, onAuthed }: { initialError?: string | null; onAuthed: () => void }) {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(initialError ?? null)

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError(null)
    setBusy(true)
    try {
      // Full-page navigation: authorize authenticates with the HttpOnly cookie the
      // login just set, which a fetch cannot carry across a redirect.
      const target = await beginOIDCLogin(email, password)
      if (target) {
        window.location.href = target
        return
      }
      // No secure context, so no PKCE. The password login already stored a session token;
      // go straight in instead of showing an error over a working session.
      onAuthed()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'ورود ناموفق بود.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-6)' }}>ورود به پنل مدیریت</h1>
      <p style={{ color: 'var(--kh-text-muted)' }}>
        ورود با ایمیل و گذرواژهٔ سازمانی. توکن نشست در همین تب نگه داشته می‌شود.
      </p>
      <form onSubmit={submit} style={{ display: 'grid', gap: 'var(--kh-space-3)', maxWidth: '420px' }}>
        <label>
          ایمیل
          <input
            type="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            required
            autoComplete="username"
            style={{ width: '100%', padding: 'var(--kh-space-3)', marginTop: 'var(--kh-space-1)' }}
          />
        </label>
        <label>
          گذرواژه
          <input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
            autoComplete="current-password"
            style={{ width: '100%', padding: 'var(--kh-space-3)', marginTop: 'var(--kh-space-1)' }}
          />
        </label>
        {error ? <StateBlock kind="error" message={error} /> : null}
        <Button type="submit" disabled={busy}>
          {busy ? 'در حال ورود…' : 'ورود'}
        </Button>
      </form>
    </Container>
  )
}

function OrdersScreen() {
  const [status, setStatus] = useState('')
  const orders = useAsync(() => adminListOrders(status), [status])
  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>سفارش‌ها</h1>
      <div style={{ display: 'flex', gap: 'var(--kh-space-2)', marginBottom: 'var(--kh-space-4)', flexWrap: 'wrap' }}>
        {['', 'PENDING_PAYMENT', 'PAID', 'CANCELLED', 'CLOSED'].map((s) => (
          <Button key={s || 'all'} variant={status === s ? 'primary' : 'ghost'} onClick={() => setStatus(s)}>
            {s || 'همه'}
          </Button>
        ))}
      </div>
      {orders.loading ? <StateBlock kind="loading" /> : null}
      {orders.error ? <StateBlock kind="error" message={orders.error} onRetry={orders.retry} /> : null}
      {orders.data && (orders.data.data ?? []).length === 0 ? <StateBlock kind="empty" message="سفارشی نیست." /> : null}
      {orders.data && (orders.data.data ?? []).length > 0 ? (
        <table style={{ width: '100%', borderCollapse: 'collapse' }}>
          <thead>
            <tr style={{ textAlign: 'start', color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
              <th>شماره</th>
              <th>وضعیت</th>
              <th>مبلغ</th>
              <th>پرداخت‌شده</th>
              <th>بازپرداخت</th>
            </tr>
          </thead>
          <tbody>
            {(orders.data.data ?? []).map((o: AdminOrder) => (
              <tr key={o.id} style={{ borderTop: '1px solid var(--kh-border)' }}>
                <td style={{ padding: 'var(--kh-space-2)' }}>{o.order_number}</td>
                <td>
                  <Badge tone={o.status === 'PAID' ? 'success' : o.status === 'CANCELLED' ? 'error' : 'neutral'}>{o.status}</Badge>
                </td>
                <td>{formatToman(o.grand_total)}</td>
                <td>{formatToman(o.paid_total)}</td>
                <td>{formatToman(o.refunded_total)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
    </Container>
  )
}

function ProductsScreen() {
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

function StockScreen() {
  const [q, setQ] = useState('')
  const [submitted, setSubmitted] = useState('')
  const stock = useAsync(() => adminListStock(submitted), [submitted])
  const [form, setForm] = useState({ warehouse_id: '', variant_id: '', movement_type: 'RECEIPT', quantity: 1 })
  // The form used to ask for raw UUIDs with English placeholders. An operator cannot paste a
  // uuid; both fields are pickers now, filled from the API.
  const warehouses = useAsync(() => adminListWarehouses(), [])
  const [msg, setMsg] = useState<string | null>(null)

  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>انبار</h1>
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
          placeholder="SKU یا عنوان…"
          aria-label="جست‌وجوی موجودی"
          style={{ flex: 1, padding: 'var(--kh-space-3)', borderRadius: 'var(--kh-radius-sm)', border: '1px solid var(--kh-border)', background: 'var(--kh-surface)', color: 'var(--kh-text)', font: 'inherit' }}
        />
        <Button type="submit">جست‌وجو</Button>
      </form>

      {stock.loading ? <StateBlock kind="loading" /> : null}
      {stock.error ? <StateBlock kind="error" message={stock.error} onRetry={stock.retry} /> : null}
      {stock.data && (stock.data.items ?? []).length === 0 ? <StateBlock kind="empty" message="موجودی ثبت نشده است." /> : null}
      {stock.data && (stock.data.items ?? []).length > 0 ? (
        <table style={{ width: '100%', borderCollapse: 'collapse', marginBottom: 'var(--kh-space-5)' }}>
          <thead>
            <tr style={{ textAlign: 'start', color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
              <th>SKU</th>
              <th>انبار</th>
              <th>موجود</th>
              <th>رزرو</th>
              <th>قابل فروش</th>
            </tr>
          </thead>
          <tbody>
            {(stock.data.items ?? []).map((r) => (
              <tr key={`${r.warehouse_code}-${r.variant_id}`} style={{ borderTop: '1px solid var(--kh-border)' }}>
                <td style={{ padding: 'var(--kh-space-2)' }}>{r.sku}</td>
                <td>{r.warehouse_code}</td>
                <td>{r.on_hand_quantity}</td>
                <td>{r.reserved_quantity}</td>
                <td>
                  <Badge tone={r.available_quantity > 0 ? 'success' : 'warning'}>{r.available_quantity}</Badge>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}

      <h2>ثبت حرکت موجودی</h2>
      <form
        onSubmit={async (e) => {
          e.preventDefault()
          setMsg(null)
          try {
            await adminRecordMovement({
              warehouse_id: form.warehouse_id,
              variant_id: form.variant_id,
              movement_type: form.movement_type,
              quantity: Number(form.quantity),
            })
            setMsg('حرکت ثبت شد.')
            stock.retry()
          } catch (err) {
            setMsg(err instanceof Error ? err.message : 'ثبت حرکت ناموفق بود.')
          }
        }}
        style={{ display: 'grid', gap: 'var(--kh-space-2)', maxWidth: '520px' }}
      >
        <select
          aria-label="انبار"
          value={form.warehouse_id}
          onChange={(e) => setForm({ ...form, warehouse_id: e.target.value })}
          required
          style={{ padding: 'var(--kh-space-2)' }}
        >
          <option value="">انتخاب انبار…</option>
          {(warehouses.data?.items ?? []).map((w) => (
            <option key={w.id} value={w.id}>
              {w.name} ({w.warehouse_code})
            </option>
          ))}
        </select>
        <select
          aria-label="کالا"
          value={form.variant_id}
          onChange={(e) => setForm({ ...form, variant_id: e.target.value })}
          required
          style={{ padding: 'var(--kh-space-2)' }}
        >
          <option value="">انتخاب کالا…</option>
          {/* The variants already on this screen are the ones an operator can move. */}
          {[...new Map((stock.data?.items ?? []).map((r) => [r.variant_id, r])).values()].map((r) => (
            <option key={r.variant_id} value={r.variant_id}>
              {r.sku}
            </option>
          ))}
        </select>
        <select
          aria-label="نوع حرکت"
          value={form.movement_type}
          onChange={(e) => setForm({ ...form, movement_type: e.target.value })}
          style={{ padding: 'var(--kh-space-2)' }}
        >
          {['RECEIPT', 'RETURN', 'ADJUSTMENT', 'DAMAGE', 'TRANSFER'].map((t) => (
            <option key={t} value={t}>
              {t}
            </option>
          ))}
        </select>
        <input
          type="number"
          aria-label="مقدار"
          value={form.quantity}
          onChange={(e) => setForm({ ...form, quantity: Number(e.target.value) })}
          required
          style={{ padding: 'var(--kh-space-2)' }}
        />
        <Button type="submit">ثبت</Button>
      </form>
      {msg ? <p style={{ color: 'var(--kh-text-muted)' }}>{msg}</p> : null}
    </Container>
  )
}

function AuditScreen() {
  const audit = useAsync(() => adminListAudit(), [])
  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>Audit Log</h1>
      {audit.loading ? <StateBlock kind="loading" /> : null}
      {audit.error ? <StateBlock kind="error" message={audit.error} onRetry={audit.retry} /> : null}
      {audit.data && (audit.data.data ?? []).length === 0 ? <StateBlock kind="empty" message="رکوردی نیست." /> : null}
      {audit.data && (audit.data.data ?? []).length > 0 ? (
        <ul style={{ listStyle: 'none', padding: 0, display: 'grid', gap: 'var(--kh-space-2)' }}>
          {(audit.data.data ?? []).map((e) => (
            <li key={e.id}>
              <Card>
                <div style={{ display: 'flex', gap: 'var(--kh-space-3)', flexWrap: 'wrap', alignItems: 'center' }}>
                  <Badge>{e.action}</Badge>
                  {/* Who and what: an audit row without the actor answers nothing. */}
                  <span style={{ fontSize: 'var(--kh-text-sm)' }} title={e.actor_id || ''}>
                    {e.actor_type === 'ADMIN' ? 'کارمند' : e.actor_type === 'CUSTOMER' ? 'مشتری' : e.actor_type}
                    {e.actor_id ? ` · ${e.actor_id.slice(0, 8)}…` : ''}
                  </span>
                  <span style={{ fontSize: 'var(--kh-text-sm)' }} title={e.entity_id || ''}>
                    {e.entity_type}
                    {e.entity_id ? ` · ${e.entity_id.slice(0, 8)}…` : ''}
                  </span>
                  <span style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>{formatAuditTime(e.created_at)}</span>
                </div>
                {auditDetail(e.new_values) ? (
                  <p style={{ margin: 'var(--kh-space-2) 0 0', color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
                    {auditDetail(e.new_values)}
                  </p>
                ) : null}
              </Card>
            </li>
          ))}
        </ul>
      ) : null}
    </Container>
  )
}

// formatAuditTime renders the audit timestamp in the reader's calendar and timezone. The raw
// ISO UTC string ("2026-11-27T20:31:03Z") is not readable for a Persian-speaking operator.
function formatAuditTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  try {
    return new Intl.DateTimeFormat('fa-IR', { dateStyle: 'short', timeStyle: 'short' }).format(d)
  } catch {
    return d.toISOString()
  }
}

// auditDetail pulls the one or two fields that make an entry meaningful, without dumping the
// whole new_values blob into the list.
function auditDetail(nv: unknown): string {
  if (!nv || typeof nv !== 'object') return ''
  const o = nv as Record<string, unknown>
  const parts: string[] = []
  for (const k of ['permission', 'path', 'amount', 'status', 'refund_id', 'reason']) {
    const v = o[k]
    if (typeof v === 'string' || typeof v === 'number') parts.push(`${k}: ${v}`)
  }
  return parts.join(' · ')
}

// productCreateMessage turns the API's machine error into something an operator can act on.
// The server message is English and names the constraint, not the fix.
function productCreateMessage(err: unknown): string {
  const raw = err instanceof Error ? err.message : ''
  if (raw.includes('duplicate_slug') || raw.includes('slug already exists')) {
    return 'این اسلاگ قبلاً استفاده شده است. اسلاگ دیگری انتخاب کنید.'
  }
  if (raw.includes('slug required')) return 'اسلاگ الزامی است.'
  if (raw.includes('invalid_body')) return 'اطلاعات فرم کامل نیست.'
  return raw || 'ایجاد محصول ناموفق بود.'
}

function RolesScreen() {
  const roles = useAsync(() => adminListRoles(), [])
  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>نقش‌ها و مجوزها</h1>
      {roles.loading ? <StateBlock kind="loading" /> : null}
      {roles.error ? <StateBlock kind="error" message={roles.error} onRetry={roles.retry} /> : null}
      {roles.data && (roles.data.data ?? []).length > 0 ? (
        <div style={{ display: 'grid', gap: 'var(--kh-space-3)' }}>
          {(roles.data.data ?? []).map((r) => (
            <Card key={r.code}>
              <strong>
                {r.code} — {r.name}
              </strong>
              <p style={{ margin: 0, color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>{r.description}</p>
              <p style={{ margin: 0, fontSize: 'var(--kh-text-sm)' }}>{r.permissions.length} مجوز: {r.permissions.join(' · ')}</p>
            </Card>
          ))}
        </div>
      ) : null}
    </Container>
  )
}


// ReturnsScreen is the staff queue for return claims. The API had approve/reject/receive by id
// but no list, so a claim could only be handled by someone who already knew its id.
function ReturnsScreen() {
  const [status, setStatus] = useState('')
  const [submitted, setSubmitted] = useState('')
  const returns = useAsync(() => adminListReturns(submitted), [submitted])
  const [msg, setMsg] = useState<string | null>(null)
  const [note, setNote] = useState('')
  // The amount is the operator's call: a claim records a quantity but no line item.
  const [amount, setAmount] = useState('')

  // act runs one decision and reloads the queue: a stale row is a wrong decision.
  const act = async (fn: () => Promise<unknown>, ok: string) => {
    setMsg(null)
    try {
      await fn()
      setMsg(ok)
      returns.retry()
    } catch (err) {
      setMsg(err instanceof Error ? err.message : 'اقدام ناموفق بود.')
    }
  }

  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>مرجوعی‌ها</h1>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          setSubmitted(status)
        }}
        style={{ display: 'flex', gap: 'var(--kh-space-2)', margin: 'var(--kh-space-3) 0' }}
      >
        <select
          value={status}
          onChange={(e) => setStatus(e.target.value)}
          aria-label="فیلتر وضعیت"
          style={{ padding: 'var(--kh-space-3)', borderRadius: 'var(--kh-radius-sm)', border: '1px solid var(--kh-border)', background: 'var(--kh-surface)', color: 'var(--kh-text)', font: 'inherit' }}
        >
          <option value="">همه</option>
          <option value="REQUESTED">در انتظار</option>
          <option value="APPROVED">تأییدشده</option>
          <option value="REJECTED">ردشده</option>
          <option value="RECEIVED">دریافت‌شده</option>
          <option value="REFUNDED">بازپرداخت‌شده</option>
        </select>
        <Button type="submit">اعمال</Button>
      </form>

      {msg ? <p role="status" style={{ color: 'var(--kh-text-muted)' }}>{msg}</p> : null}
      {returns.loading ? <StateBlock kind="loading" /> : null}
      {returns.error ? <StateBlock kind="error" message={returns.error} onRetry={returns.retry} /> : null}
      {returns.data && (returns.data.items ?? []).length === 0 ? <StateBlock kind="empty" message="درخواست مرجوعی وجود ندارد." /> : null}
      {returns.data && (returns.data.items ?? []).length > 0 ? (
        <table style={{ width: '100%', borderCollapse: 'collapse', marginBottom: 'var(--kh-space-5)' }}>
          <thead>
            <tr style={{ textAlign: 'start', color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
              <th>وضعیت</th>
              <th>سفارش</th>
              <th>تعداد</th>
              <th>دلیل</th>
              <th>اقدام</th>
            </tr>
          </thead>
          <tbody>
            {(returns.data.items ?? []).map((r) => (
              <tr key={r.id} style={{ borderTop: '1px solid var(--kh-border)' }}>
                <td style={{ padding: 'var(--kh-space-2)' }}>{r.status}</td>
                <td style={{ fontSize: 'var(--kh-text-sm)' }}>{r.order_id.slice(0, 8)}…</td>
                <td>{r.quantity}</td>
                <td>{r.reason}</td>
                <td style={{ display: 'flex', gap: 'var(--kh-space-2)', flexWrap: 'wrap' }}>
                  {r.status === 'REQUESTED' ? (
                    <>
                      <Button onClick={() => act(() => adminDecideReturn(r.id, true, note), 'تأیید شد.')}>تأیید</Button>
                      <Button onClick={() => act(() => adminDecideReturn(r.id, false, note), 'رد شد.')}>رد</Button>
                    </>
                  ) : null}
                  {r.status === 'APPROVED' ? (
                    <Button onClick={() => act(() => adminReceiveReturn(r.id, note), 'دریافت ثبت شد.')}>ثبت دریافت</Button>
                  ) : null}
                  {r.status === 'RECEIVED' ? (
                    <Button
                      // Number('') is 0, which the API rejects as invalid_amount. Say so here
                      // instead of sending a request we know is wrong.
                      disabled={!amount}
                      onClick={() => {
                        if (!amount) {
                          setMsg('مبلغ بازپرداخت را وارد کنید.')
                          return
                        }
                        act(() => adminRefundReturn(r.id, Number(amount), note), 'بازپرداخت صادر شد.')
                      }}
                    >
                      بازپرداخت
                    </Button>
                  ) : null}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}

      <label style={{ display: 'block', marginBottom: 'var(--kh-space-3)' }}>
        <span style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>مبلغ بازپرداخت (ریال) — برای بازپرداخت الزامی است</span>
        <input
          inputMode="numeric"
          value={amount}
          onChange={(e) => setAmount(e.target.value.replace(/[^0-9]/g, ''))}
          aria-label="مبلغ بازپرداخت به ریال"
          style={{ display: 'block', width: '100%', marginTop: 'var(--kh-space-1)', padding: 'var(--kh-space-3)', borderRadius: 'var(--kh-radius-sm)', border: '1px solid var(--kh-border)', background: 'var(--kh-surface)', color: 'var(--kh-text)', font: 'inherit' }}
        />
      </label>
      <label style={{ display: 'block', marginBottom: 'var(--kh-space-5)' }}>
        <span style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>یادداشت تصمیم (برای رد الزامی است)</span>
        <input
          value={note}
          onChange={(e) => setNote(e.target.value)}
          style={{ display: 'block', width: '100%', marginTop: 'var(--kh-space-1)', padding: 'var(--kh-space-3)', borderRadius: 'var(--kh-radius-sm)', border: '1px solid var(--kh-border)', background: 'var(--kh-surface)', color: 'var(--kh-text)', font: 'inherit' }}
        />
      </label>
    </Container>
  )
}


// A bar chart, drawn. Seven rectangles and two labels do not justify a charting library, and a
// canvas would be invisible to a screen reader — this SVG carries a name and the numbers are also
// rendered as a table.
function SalesChart({ days }: { days: DaySales[] }) {
  if (days.length === 0) return null
  const max = Math.max(...days.map((d) => d.revenue), 1)
  const w = 42
  const gap = 14
  const height = 120
  const totalW = days.length * (w + gap)

  return (
    <figure style={{ margin: 0 }}>
      <svg
        role="img"
        aria-label={`فروش هفت روز گذشته، بیشترین روز ${formatToman(max)}`}
        viewBox={`0 0 ${totalW} ${height + 26}`}
        style={{ width: '100%', maxWidth: 460, height: 'auto' }}
      >
        {days.map((d, i) => {
          const h = Math.round((d.revenue / max) * height)
          const x = i * (w + gap)
          return (
            <g key={d.date}>
              <rect
                x={x}
                y={height - h}
                width={w}
                height={Math.max(h, 1)}
                rx={4}
                fill="var(--kh-accent, #6b4f3a)"
                opacity={d.revenue > 0 ? 1 : 0.25}
              />
              <text x={x + w / 2} y={height + 16} textAnchor="middle" fontSize="10" fill="currentColor">
                {d.date.slice(8)}
              </text>
            </g>
          )
        })}
      </svg>
      <figcaption style={{ fontSize: 'var(--kh-text-sm)', color: 'var(--kh-text-muted)' }}>
        فروش روزانه (ریال) — روزهای بدون فروش هم آمده‌اند
      </figcaption>
    </figure>
  )
}


// ── editorial ────────────────────────────────────────────────────────────────
//
// The backend owns the workflow. Each status admits a fixed set of transitions, and the panel
// offers exactly those: a button that cannot succeed is a button that teaches the editor the
// wrong model. The map below is the state machine from ADR-CONTENT-001, not a guess.

const ARTICLE_STATUSES = ['DRAFT', 'IN_REVIEW', 'APPROVED', 'SCHEDULED', 'PUBLISHED', 'UNPUBLISHED', 'ARCHIVED'] as const

// Transcribed from allowedTransitions in internal/modules/content/content.go.
// scripts/audit-article-statuses.py fails the build if the two drift.
const TRANSITIONS: Record<string, ArticleAction[]> = {
  DRAFT: ['submit'],
  IN_REVIEW: ['approve', 'reject'],
  APPROVED: ['schedule', 'publish', 'reject'],
  SCHEDULED: ['publish'],
  PUBLISHED: ['unpublish', 'archive'],
  UNPUBLISHED: ['publish', 'archive'],
  ARCHIVED: [],
}

const ACTION_LABEL: Record<ArticleAction, string> = {
  submit: 'ارسال به بازبینی',
  review: 'بازبینی',
  approve: 'تأیید',
  schedule: 'زمان‌بندی',
  publish: 'انتشار',
  unpublish: 'لغو انتشار',
  archive: 'بایگانی',
  reject: 'رد',
}

function statusTone(status: string) {
  if (status === 'PUBLISHED') return 'success' as const
  if (status === 'ARCHIVED' || status === 'IN_REVIEW' || status === 'UNPUBLISHED') return 'neutral' as const
  if (status === 'DRAFT') return 'warning' as const
  return 'neutral' as const
}

function ArticlesScreen() {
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

function ArticleScreen({ id }: { id: string }) {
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

function TopicsScreen() {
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

function DashboardScreen() {
  const dash = useAsync(() => getDashboard(), [])

  if (dash.loading) return <Container><StateBlock kind="loading" /></Container>
  if (dash.error) return <Container><StateBlock kind="error" message={dash.error} onRetry={dash.retry} /></Container>
  if (!dash.data) return <Container><StateBlock kind="empty" /></Container>

  const d = dash.data.data
  const kpis = [
    { label: 'فروش امروز', value: formatToman(d.orders.sales_today), hint: 'پرداخت‌شده، نه سفارش‌شده' },
    { label: 'سفارش‌های باز', value: d.orders.open.toLocaleString('fa-IR'), hint: 'نیازمند اقدام' },
    { label: 'موجودی کم', value: d.inventory.low_stock.toLocaleString('fa-IR'), hint: 'زیر حد هشدار' },
    { label: 'ناموجود', value: d.inventory.out_of_stock.toLocaleString('fa-IR'), hint: 'قابل فروش نیست' },
  ]

  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>داشبورد</h1>
      <p style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
        {d.inventory.tracked.toLocaleString('fa-IR')} ردیف موجودی ردیابی می‌شود.
      </p>

      <Grid>
        {kpis.map((k) => (
          <Card key={k.label}>
            <p style={{ margin: 0, fontSize: 'var(--kh-text-sm)', color: 'var(--kh-text-muted)' }}>{k.label}</p>
            <p style={{ margin: 'var(--kh-space-2) 0 0', fontSize: 'var(--kh-text-lg)', fontWeight: 700 }}>{k.value}</p>
            <p style={{ margin: 'var(--kh-space-1) 0 0', fontSize: 'var(--kh-text-sm)', color: 'var(--kh-text-muted)' }}>{k.hint}</p>
          </Card>
        ))}
      </Grid>

      <Card>
        <h2 style={{ marginTop: 0, fontSize: 'var(--kh-text-md)' }}>فروش هفت روز گذشته</h2>
        <SalesChart days={d.orders.last_7_days} />
        <table style={{ width: '100%', borderCollapse: 'collapse', marginTop: 'var(--kh-space-3)', fontSize: 'var(--kh-text-sm)' }}>
          <caption style={{ textAlign: 'start', color: 'var(--kh-text-muted)', paddingBottom: 'var(--kh-space-2)' }}>
            همان داده، به‌صورت جدول
          </caption>
          <thead>
            <tr>
              <th scope="col" style={{ textAlign: 'start', padding: 'var(--kh-space-1)' }}>تاریخ</th>
              <th scope="col" style={{ textAlign: 'start', padding: 'var(--kh-space-1)' }}>سفارش</th>
              <th scope="col" style={{ textAlign: 'start', padding: 'var(--kh-space-1)' }}>فروش</th>
            </tr>
          </thead>
          <tbody>
            {d.orders.last_7_days.map((day) => (
              <tr key={day.date}>
                <td style={{ padding: 'var(--kh-space-1)' }}>{day.date}</td>
                <td style={{ padding: 'var(--kh-space-1)' }}>{day.orders.toLocaleString('fa-IR')}</td>
                <td style={{ padding: 'var(--kh-space-1)' }}>{formatToman(day.revenue)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </Card>

      <Card>
        <h2 style={{ marginTop: 0, fontSize: 'var(--kh-text-md)' }}>سفارش‌ها بر اساس وضعیت</h2>
        <ul style={{ margin: 0, paddingInlineStart: 'var(--kh-space-4)' }}>
          {Object.entries(d.orders.by_status).sort().map(([st, n]) => (
            <li key={st}>
              {st}: {n.toLocaleString('fa-IR')}
            </li>
          ))}
        </ul>
      </Card>
    </Container>
  )
}

function App() {
  const hash = useHashRoute()
  const [authed, setAuthed] = useState(() => Boolean(adminToken()))
  const [booting, setBooting] = useState(() => new URL(window.location.href).searchParams.has('code'))
  const [bootError, setBootError] = useState<string | null>(null)

  useEffect(() => {
    if (!booting) return
    completeOIDCLogin()
      .then((ok) => ok && setAuthed(true))
      .catch((err: unknown) => setBootError(err instanceof Error ? err.message : 'ورود ناموفق بود.'))
      .finally(() => setBooting(false))
  }, [booting])
  const route = useMemo(() => {
    const segs = hash.replace(/^#\/?/, '').split('/').filter(Boolean)
    return { name: segs[0] || 'orders', param: segs[1] ? decodeURIComponent(segs[1]) : '' }
  }, [hash])

  if (!authed) {
    return (
      <div style={{ minHeight: '100%', display: 'flex', flexDirection: 'column' }}>
        <Header items={[]} />
        <main style={{ flex: 1 }}>
          <LoginScreen initialError={bootError} onAuthed={() => setAuthed(true)} />
        </main>
        <Footer />
      </div>
    )
  }

  let screen: JSX.Element
  switch (route.name) {
    case 'dashboard':
      screen = <DashboardScreen />
      break
    case 'products':
      screen = <ProductsScreen />
      break
    case 'product':
      screen = <ProductDetailScreen id={route.param} />
      break
    case 'stock':
      screen = <StockScreen />
      break
    case 'returns':
      screen = <ReturnsScreen />
      break
    case 'articles':
      screen = <ArticlesScreen />
      break
    case 'article':
      screen = <ArticleScreen id={route.param ?? ''} />
      break
    case 'topics':
      screen = <TopicsScreen />
      break
    case 'audit':
      screen = <AuditScreen />
      break
    case 'roles':
      screen = <RolesScreen />
      break
    default:
      screen = <OrdersScreen />
  }

  return (
    <div style={{ minHeight: '100%', display: 'flex', flexDirection: 'column' }}>
      <Header items={NAV} />
      <main style={{ flex: 1 }}>{screen}</main>
      <div style={{ padding: '0 var(--kh-space-4)' }}>
        <Button
          variant="ghost"
          onClick={() => {
            setAdminToken('')
            setAuthed(false)
          }}
        >
          خروج
        </Button>
      </div>
      <Footer />
    </div>
  )
}

createRoot(document.getElementById('root')!).render(
  <ErrorBoundary>
    <App />
  </ErrorBoundary>,
)

// NewProductForm creates a DRAFT product and jumps to its detail page, where the
// publish gate, categories, variants and pricing live. The slug is derived from the
// title when left blank, and the API rejects a duplicate.
function NewProductForm({ onCreated }: { onCreated: (id: string) => void }) {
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
