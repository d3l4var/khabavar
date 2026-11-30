// KHABAVAR admin panel — DashboardScreen.
//
// Lifted verbatim out of main.tsx (C.2 prep): one screen per file, so the remaining
// panel screens do not grow a 1300-line module.
import { Card, Container, Grid, StateBlock, useAsync } from '../../../shared/components'
import {
  DaySales,
  formatToman,
  getDashboard,
} from '../../../shared/api'

export function SalesChart({ days }: { days: DaySales[] }) {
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

export function DashboardScreen() {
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
