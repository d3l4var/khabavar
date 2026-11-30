// KHABAVAR admin panel — SuppliersScreen.
//
// The supplier lifecycle is a state machine the API owns (suppliers.UpdateSupplierStatus):
// ACTIVE → PROBATION | SUSPENDED, PROBATION → ACTIVE | SUSPENDED, SUSPENDED → PROBATION |
// RETIRED, RETIRED → PROBATION. The panel offers only the transitions the current status
// admits, so an operator cannot send a request the API will answer with 409.
//
// The list route only exists since H-003 B.1b: before it the panel could create a supplier
// blind and never read one back.
import { useState } from 'react'
import { Badge, Button, Card, Container, StateBlock, useAsync } from '../../../shared/components'
import {
  adminListSuppliers,
  adminCreateSupplier,
  adminSetSupplierStatus,
  type AdminSupplier,
} from '../../../shared/api'

const SUPPLIER_TRANSITIONS: Record<string, string[]> = {
  ACTIVE: ['PROBATION', 'SUSPENDED'],
  PROBATION: ['ACTIVE', 'SUSPENDED'],
  SUSPENDED: ['PROBATION', 'RETIRED'],
  RETIRED: ['PROBATION'],
}

const SUPPLIER_STATUS_LABEL: Record<string, string> = {
  ACTIVE: 'فعال',
  PROBATION: 'آزمایشی',
  SUSPENDED: 'تعلیق',
  RETIRED: 'بازنشسته',
}

const SUPPLIER_TYPES = [
  { value: 'MANUFACTURER', label: 'تولیدکننده' },
  { value: 'IMPORTER', label: 'واردکننده' },
  { value: 'DISTRIBUTOR', label: 'توزیع‌کننده' },
]

function supplierStatusTone(status: string) {
  if (status === 'ACTIVE') return 'success' as const
  if (status === 'SUSPENDED' || status === 'RETIRED') return 'error' as const
  return 'warning' as const
}

export function SuppliersScreen() {
  const [status, setStatus] = useState('')
  const [creating, setCreating] = useState(false)
  const [form, setForm] = useState({
    name: '',
    supplier_type: 'MANUFACTURER',
    contact_name: '',
    phone: '',
    email: '',
  })
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<string | null>(null)
  const suppliers = useAsync(() => adminListSuppliers(status), [status])

  const create = async () => {
    setBusy(true)
    setMsg(null)
    try {
      await adminCreateSupplier({
        name: form.name.trim(),
        supplier_type: form.supplier_type,
        contact_name: form.contact_name.trim() || undefined,
        phone: form.phone.trim() || undefined,
        email: form.email.trim() || undefined,
      })
      setForm({ name: '', supplier_type: 'MANUFACTURER', contact_name: '', phone: '', email: '' })
      setCreating(false)
      suppliers.retry()
    } catch (e) {
      setMsg(e instanceof Error ? e.message : 'ایجاد تأمین‌کننده ناموفق بود.')
    } finally {
      setBusy(false)
    }
  }

  const transition = async (id: string, next: string) => {
    setMsg(null)
    try {
      await adminSetSupplierStatus(id, next)
      suppliers.retry()
    } catch (e) {
      setMsg(e instanceof Error ? e.message : 'تغییر وضعیت ناموفق بود.')
    }
  }

  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>تأمین‌کنندگان</h1>
      <div style={{ display: 'flex', gap: 'var(--kh-space-2)', marginBottom: 'var(--kh-space-4)', flexWrap: 'wrap' }}>
        {['', 'ACTIVE', 'PROBATION', 'SUSPENDED', 'RETIRED'].map((s) => (
          <Button key={s || 'all'} variant={status === s ? 'primary' : 'ghost'} onClick={() => setStatus(s)}>
            {s ? SUPPLIER_STATUS_LABEL[s] : 'همه'}
          </Button>
        ))}
        <Button variant="primary" onClick={() => setCreating((v) => !v)}>
          تأمین‌کنندهٔ جدید
        </Button>
      </div>

      {creating ? (
        <Card>
          <div style={{ display: 'grid', gap: 'var(--kh-space-2)', maxWidth: 480 }}>
            <label htmlFor="sup-name">نام</label>
            <input id="sup-name" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
            <label htmlFor="sup-type">نوع</label>
            <select
              id="sup-type"
              value={form.supplier_type}
              onChange={(e) => setForm({ ...form, supplier_type: e.target.value })}
            >
              {SUPPLIER_TYPES.map((t) => (
                <option key={t.value} value={t.value}>
                  {t.label}
                </option>
              ))}
            </select>
            <label htmlFor="sup-contact">شخص تماس</label>
            <input
              id="sup-contact"
              value={form.contact_name}
              onChange={(e) => setForm({ ...form, contact_name: e.target.value })}
            />
            <label htmlFor="sup-phone">تلفن</label>
            <input id="sup-phone" value={form.phone} onChange={(e) => setForm({ ...form, phone: e.target.value })} />
            <label htmlFor="sup-email">ایمیل</label>
            <input
              id="sup-email"
              type="email"
              value={form.email}
              onChange={(e) => setForm({ ...form, email: e.target.value })}
            />
            {msg ? <StateBlock kind="error" message={msg} /> : null}
            <Button variant="primary" onClick={create} disabled={busy || !form.name.trim()}>
              {busy ? 'در حال ایجاد…' : 'ایجاد'}
            </Button>
          </div>
        </Card>
      ) : null}

      {msg && !creating ? <StateBlock kind="error" message={msg} /> : null}
      {suppliers.loading ? <StateBlock kind="loading" /> : null}
      {suppliers.error ? <StateBlock kind="error" message={suppliers.error} onRetry={suppliers.retry} /> : null}
      {suppliers.data && (suppliers.data.data ?? []).length === 0 ? (
        <StateBlock kind="empty" message="تأمین‌کننده‌ای با این فیلتر نیست." />
      ) : null}
      {suppliers.data && (suppliers.data.data ?? []).length > 0 ? (
        <table style={{ width: '100%', borderCollapse: 'collapse' }}>
          <thead>
            <tr style={{ textAlign: 'start', color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
              <th>نام</th>
              <th>نوع</th>
              <th>وضعیت</th>
              <th>تماس</th>
              <th>اقدام</th>
            </tr>
          </thead>
          <tbody>
            {(suppliers.data.data ?? []).map((s: AdminSupplier) => (
              <tr key={s.id} style={{ borderTop: '1px solid var(--kh-border)' }}>
                <td style={{ padding: 'var(--kh-space-2)' }}>{s.name}</td>
                <td style={{ color: 'var(--kh-text-muted)' }}>
                  {SUPPLIER_TYPES.find((t) => t.value === s.supplier_type)?.label ?? s.supplier_type}
                </td>
                <td>
                  <Badge tone={supplierStatusTone(s.status)}>{SUPPLIER_STATUS_LABEL[s.status] ?? s.status}</Badge>
                </td>
                <td style={{ fontSize: 'var(--kh-text-sm)', color: 'var(--kh-text-muted)' }}>
                  {[s.contact_name, s.phone].filter(Boolean).join(' · ') || '—'}
                </td>
                <td style={{ display: 'flex', gap: 'var(--kh-space-2)', flexWrap: 'wrap' }}>
                  {(SUPPLIER_TRANSITIONS[s.status] ?? []).map((next) => (
                    <Button key={next} variant="ghost" onClick={() => transition(s.id, next)}>
                      {SUPPLIER_STATUS_LABEL[next] ?? next}
                    </Button>
                  ))}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
    </Container>
  )
}
