// KHABAVAR admin panel — StockScreen.
//
// Lifted verbatim out of main.tsx (C.2 prep): one screen per file, so the remaining
// panel screens do not grow a 1300-line module.
import { useState } from 'react'
import { Badge, Button, Container, StateBlock, useAsync } from '../../../shared/components'
import {
  adminListStock,
  adminListWarehouses,
  adminRecordMovement,
} from '../../../shared/api'

export function StockScreen() {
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
