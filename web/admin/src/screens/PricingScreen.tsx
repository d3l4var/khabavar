// KHABAVAR admin panel — PricingScreen.
//
// The approval queue. The pricing chain itself (cost → price → approve) lives in the product
// detail screen, per variant; what was missing is the other direction: an approver holding
// pricing.price.approve had no way to find the prices waiting for them without opening products
// one at a time.
//
// Approval is the approver's id on the record (product_price_records.approved_by), so the queue
// is "approved_by IS NULL" — there is no status column that could disagree with it.
import { useState } from 'react'
import { Button, Container, StateBlock, useAsync } from '../../../shared/components'
import {
  adminListPendingPriceRecords,
  adminApprovePriceRecord,
  formatToman,
  type PendingPriceRow,
} from '../../../shared/api'

export function PricingScreen() {
  const [msg, setMsg] = useState<string | null>(null)
  const [busyId, setBusyId] = useState<string | null>(null)
  const pending = useAsync(() => adminListPendingPriceRecords(), [])

  const approve = async (id: string) => {
    setBusyId(id)
    setMsg(null)
    try {
      await adminApprovePriceRecord(id)
      pending.retry()
    } catch (e) {
      // A 403 is surfaced verbatim: the panel never decides permissions itself (IAM §۱).
      setMsg(e instanceof Error ? e.message : 'تأیید قیمت ناموفق بود.')
    } finally {
      setBusyId(null)
    }
  }

  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>صف تأیید قیمت</h1>
      <p style={{ color: 'var(--kh-text-muted)', marginTop: 0 }}>
        قیمت‌هایی که هنوز تأیید نشده‌اند. تأیید برای نقش دارای مجوز{' '}
        <code>pricing.price.approve</code> است؛ زنجیرهٔ هزینه → قیمت در صفحهٔ محصول هر واریانت است.
      </p>

      {msg ? <StateBlock kind="error" message={msg} /> : null}
      {pending.loading ? <StateBlock kind="loading" /> : null}
      {pending.error ? <StateBlock kind="error" message={pending.error} onRetry={pending.retry} /> : null}
      {pending.data && (pending.data.data ?? []).length === 0 ? (
        <StateBlock kind="empty" message="قیمتی در انتظار تأیید نیست." />
      ) : null}
      {pending.data && (pending.data.data ?? []).length > 0 ? (
        <table style={{ width: '100%', borderCollapse: 'collapse' }}>
          <thead>
            <tr style={{ textAlign: 'start', color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
              <th>محصول</th>
              <th>SKU</th>
              <th>قیمت پیشنهادی</th>
              <th>تاریخ ثبت</th>
              <th>اقدام</th>
            </tr>
          </thead>
          <tbody>
            {(pending.data.data ?? []).map((p: PendingPriceRow) => (
              <tr key={p.id} style={{ borderTop: '1px solid var(--kh-border)' }}>
                <td style={{ padding: 'var(--kh-space-2)' }}>
                  <a href={`#/product/${encodeURIComponent(p.product_id)}`} style={{ color: 'var(--kh-text)' }}>
                    {p.product_title}
                  </a>
                </td>
                <td style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>{p.sku}</td>
                <td>{formatToman(p.selling_price)}</td>
                <td style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
                  {new Date(p.created_at).toLocaleDateString('fa-IR')}
                </td>
                <td>
                  <Button variant="primary" disabled={busyId === p.id} onClick={() => approve(p.id)}>
                    تأیید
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
