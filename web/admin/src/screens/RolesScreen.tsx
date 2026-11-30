// KHABAVAR admin panel — RolesScreen.
//
// Lifted verbatim out of main.tsx (C.2 prep): one screen per file, so the remaining
// panel screens do not grow a 1300-line module.
import { Card, Container, StateBlock, useAsync } from '../../../shared/components'
import {
  adminListRoles,
} from '../../../shared/api'

export function RolesScreen() {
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
