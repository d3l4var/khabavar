// KHABAVAR admin panel — FulfillmentScreen.
//
// The fulfillment lifecycle is a state machine the API owns (fulfillment.transitionFulfillment):
// PENDING → CONFIRMED → PROCESSING → READY → SHIPPED → DELIVERED, with CANCELLED reachable from
// the four pre-ship states and REJECTED from the first two. The panel offers only the
// transitions the current status admits, so an operator cannot send a request the API answers
// with 409 — and a shipment is only legal once the order is READY.
import { useState } from 'react'
import { Badge, Button, Container, StateBlock, useAsync } from '../../../shared/components'
import {
  adminListFulfillmentOrders,
  adminFulfillmentAction,
  type AdminFulfillmentOrder,
  type FulfillmentAction,
} from '../../../shared/api'

const FULFILLMENT_TRANSITIONS: Record<string, FulfillmentAction[]> = {
  PENDING: ['confirm', 'cancel', 'reject'],
  CONFIRMED: ['processing', 'cancel', 'reject'],
  PROCESSING: ['ready', 'cancel'],
  READY: ['shipped', 'cancel'],
  SHIPPED: ['delivered'],
  DELIVERED: [],
  CANCELLED: [],
  REJECTED: [],
}

const FULFILLMENT_STATUS_LABEL: Record<string, string> = {
  PENDING: 'در انتظار',
  CONFIRMED: 'تأییدشده',
  PROCESSING: 'در حال آماده‌سازی',
  READY: 'آمادهٔ ارسال',
  SHIPPED: 'ارسال‌شده',
  DELIVERED: 'تحویل‌شده',
  CANCELLED: 'لغوشده',
  REJECTED: 'ردشده',
}

const ACTION_LABEL: Record<FulfillmentAction, string> = {
  confirm: 'تأیید',
  processing: 'شروع آماده‌سازی',
  ready: 'آماده شد',
  shipped: 'ارسال',
  delivered: 'تحویل',
  cancel: 'لغو',
  reject: 'رد',
}

function fulfillmentTone(status: string) {
  if (status === 'DELIVERED') return 'success' as const
  if (status === 'CANCELLED' || status === 'REJECTED') return 'error' as const
  if (status === 'SHIPPED' || status === 'READY') return 'warning' as const
  return 'neutral' as const
}

export function FulfillmentScreen() {
  const [status, setStatus] = useState('')
  const [msg, setMsg] = useState<string | null>(null)
  const [busyId, setBusyId] = useState<string | null>(null)
  const orders = useAsync(() => adminListFulfillmentOrders(status), [status])

  const act = async (id: string, action: FulfillmentAction) => {
    setBusyId(id)
    setMsg(null)
    try {
      await adminFulfillmentAction(id, action)
      orders.retry()
    } catch (e) {
      setMsg(e instanceof Error ? e.message : 'تغییر وضعیت ناموفق بود.')
    } finally {
      setBusyId(null)
    }
  }

  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>سفارش‌های ارسال</h1>
      <div style={{ display: 'flex', gap: 'var(--kh-space-2)', marginBottom: 'var(--kh-space-4)', flexWrap: 'wrap' }}>
        {['', 'PENDING', 'CONFIRMED', 'PROCESSING', 'READY', 'SHIPPED', 'DELIVERED', 'CANCELLED', 'REJECTED'].map((s) => (
          <Button key={s || 'all'} variant={status === s ? 'primary' : 'ghost'} onClick={() => setStatus(s)}>
            {s ? FULFILLMENT_STATUS_LABEL[s] : 'همه'}
          </Button>
        ))}
      </div>

      {msg ? <StateBlock kind="error" message={msg} /> : null}
      {orders.loading ? <StateBlock kind="loading" /> : null}
      {orders.error ? <StateBlock kind="error" message={orders.error} onRetry={orders.retry} /> : null}
      {orders.data && (orders.data.data ?? []).length === 0 ? (
        <StateBlock kind="empty" message="سفارش ارسالی با این فیلتر نیست." />
      ) : null}
      {orders.data && (orders.data.data ?? []).length > 0 ? (
        <table style={{ width: '100%', borderCollapse: 'collapse' }}>
          <thead>
            <tr style={{ textAlign: 'start', color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
              <th>سفارش</th>
              <th>منبع</th>
              <th>وضعیت</th>
              <th>به‌روزرسانی</th>
              <th>اقدام</th>
            </tr>
          </thead>
          <tbody>
            {(orders.data.data ?? []).map((fo: AdminFulfillmentOrder) => (
              <tr key={fo.id} style={{ borderTop: '1px solid var(--kh-border)' }}>
                <td style={{ padding: 'var(--kh-space-2)', fontSize: 'var(--kh-text-sm)' }}>
                  {fo.order_id.slice(0, 8)}…
                </td>
                <td style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
                  {fo.source_type === 'OWNED_INVENTORY' ? 'انبار خودی' : 'تأمین‌کننده'}
                </td>
                <td>
                  <Badge tone={fulfillmentTone(fo.status)}>
                    {FULFILLMENT_STATUS_LABEL[fo.status] ?? fo.status}
                  </Badge>
                </td>
                <td style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
                  {new Date(fo.updated_at).toLocaleDateString('fa-IR')}
                </td>
                <td style={{ display: 'flex', gap: 'var(--kh-space-2)', flexWrap: 'wrap' }}>
                  {(FULFILLMENT_TRANSITIONS[fo.status] ?? []).map((action) => (
                    <Button
                      key={action}
                      variant={action === 'cancel' || action === 'reject' ? 'ghost' : 'primary'}
                      disabled={busyId === fo.id}
                      onClick={() => act(fo.id, action)}
                    >
                      {ACTION_LABEL[action]}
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
