// KHABAVAR admin panel — OrdersScreen.
//
// Lifted verbatim out of main.tsx (C.2 prep): one screen per file, so the remaining
// panel screens do not grow a 1300-line module.
import { useState } from 'react'
import { Badge, Button, Container, StateBlock, useAsync } from '../../../shared/components'
import {
  AdminOrder,
  adminListOrders,
  formatToman,
} from '../../../shared/api'

export function OrdersScreen() {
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
