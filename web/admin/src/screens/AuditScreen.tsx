// KHABAVAR admin panel — AuditScreen.
//
// Lifted verbatim out of main.tsx (C.2 prep): one screen per file, so the remaining
// panel screens do not grow a 1300-line module.
import { Badge, Card, Container, StateBlock, useAsync } from '../../../shared/components'
import {
  adminListAudit,
} from '../../../shared/api'

export function AuditScreen() {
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

export function formatAuditTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  try {
    return new Intl.DateTimeFormat('fa-IR', { dateStyle: 'short', timeStyle: 'short' }).format(d)
  } catch {
    return d.toISOString()
  }
}

export function auditDetail(nv: unknown): string {
  if (!nv || typeof nv !== 'object') return ''
  const o = nv as Record<string, unknown>
  const parts: string[] = []
  for (const k of ['permission', 'path', 'amount', 'status', 'refund_id', 'reason']) {
    const v = o[k]
    if (typeof v === 'string' || typeof v === 'number') parts.push(`${k}: ${v}`)
  }
  return parts.join(' · ')
}
