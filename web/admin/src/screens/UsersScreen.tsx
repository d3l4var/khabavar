// KHABAVAR admin panel — UsersScreen.
//
// Staff accounts. The API has had list/create/update since the identity module landed; without a
// screen a new operator could only be created by calling the API by hand, which in practice means
// everyone shares one account.
//
// Two rules the API owns and the panel must not soften: the password is at least 12 characters
// (ErrAdminPasswordTooShort), and status is ACTIVE or SUSPENDED — there is no DELETE, because an
// operator who approved a refund must stay in the audit trail.
import { useState } from 'react'
import { Badge, Button, Card, Container, StateBlock, useAsync } from '../../../shared/components'
import {
  adminListAdminUsers,
  adminCreateAdminUser,
  adminUpdateAdminUser,
  adminListRoles,
  type AdminUserRow,
} from '../../../shared/api'

export function UsersScreen() {
  const [creating, setCreating] = useState(false)
  const [form, setForm] = useState({ email: '', full_name: '', password: '', roles: [] as string[] })
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<string | null>(null)
  const users = useAsync(() => adminListAdminUsers(), [])
  const roles = useAsync(() => adminListRoles(), [])

  const create = async () => {
    setBusy(true)
    setMsg(null)
    try {
      await adminCreateAdminUser({
        email: form.email.trim(),
        full_name: form.full_name.trim(),
        password: form.password,
        roles: form.roles,
      })
      setForm({ email: '', full_name: '', password: '', roles: [] })
      setCreating(false)
      users.retry()
    } catch (e) {
      // A 400 weak_password is surfaced verbatim: the panel does not invent its own rule.
      setMsg(e instanceof Error ? e.message : 'ایجاد کاربر ناموفق بود.')
    } finally {
      setBusy(false)
    }
  }

  const setStatus = async (id: string, status: 'ACTIVE' | 'SUSPENDED') => {
    setMsg(null)
    try {
      await adminUpdateAdminUser(id, { status })
      users.retry()
    } catch (e) {
      setMsg(e instanceof Error ? e.message : 'تغییر وضعیت ناموفق بود.')
    }
  }

  const toggleRole = (code: string) => {
    setForm((f) => ({
      ...f,
      roles: f.roles.includes(code) ? f.roles.filter((r) => r !== code) : [...f.roles, code],
    }))
  }

  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>کاربران پنل</h1>
      <div style={{ display: 'flex', gap: 'var(--kh-space-2)', marginBottom: 'var(--kh-space-4)' }}>
        <Button variant="primary" onClick={() => setCreating((v) => !v)}>
          کاربر جدید
        </Button>
      </div>

      {creating ? (
        <Card>
          <div style={{ display: 'grid', gap: 'var(--kh-space-2)', maxWidth: 480 }}>
            <label htmlFor="usr-email">ایمیل</label>
            <input
              id="usr-email"
              type="email"
              value={form.email}
              onChange={(e) => setForm({ ...form, email: e.target.value })}
            />
            <label htmlFor="usr-name">نام کامل</label>
            <input
              id="usr-name"
              value={form.full_name}
              onChange={(e) => setForm({ ...form, full_name: e.target.value })}
            />
            <label htmlFor="usr-pass">گذرواژه (حداقل ۱۲ نویسه)</label>
            <input
              id="usr-pass"
              type="password"
              value={form.password}
              onChange={(e) => setForm({ ...form, password: e.target.value })}
            />
            <fieldset style={{ border: '1px solid var(--kh-border)', borderRadius: 'var(--kh-radius-sm)', padding: 'var(--kh-space-2)' }}>
              <legend>نقش‌ها</legend>
              {(roles.data?.data ?? []).map((r) => (
                <label key={r.code} style={{ display: 'block' }}>
                  <input
                    type="checkbox"
                    checked={form.roles.includes(r.code)}
                    onChange={() => toggleRole(r.code)}
                  />{' '}
                  {r.name} <span style={{ color: 'var(--kh-text-muted)' }}>({r.code})</span>
                </label>
              ))}
            </fieldset>
            {msg ? <StateBlock kind="error" message={msg} /> : null}
            <Button
              variant="primary"
              onClick={create}
              disabled={busy || !form.email.trim() || !form.full_name.trim() || form.password.length < 12}
            >
              {busy ? 'در حال ایجاد…' : 'ایجاد'}
            </Button>
          </div>
        </Card>
      ) : null}

      {msg && !creating ? <StateBlock kind="error" message={msg} /> : null}
      {users.loading ? <StateBlock kind="loading" /> : null}
      {users.error ? <StateBlock kind="error" message={users.error} onRetry={users.retry} /> : null}
      {users.data && (users.data.data ?? []).length === 0 ? (
        <StateBlock kind="empty" message="کاربری ثبت نشده است." />
      ) : null}
      {users.data && (users.data.data ?? []).length > 0 ? (
        <table style={{ width: '100%', borderCollapse: 'collapse' }}>
          <thead>
            <tr style={{ textAlign: 'start', color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
              <th>ایمیل</th>
              <th>نام</th>
              <th>نقش‌ها</th>
              <th>وضعیت</th>
              <th>اقدام</th>
            </tr>
          </thead>
          <tbody>
            {(users.data.data ?? []).map((u: AdminUserRow) => (
              <tr key={u.id} style={{ borderTop: '1px solid var(--kh-border)' }}>
                <td style={{ padding: 'var(--kh-space-2)' }}>{u.email}</td>
                <td>{u.full_name}</td>
                <td style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
                  {(u.roles ?? []).join(' · ') || '—'}
                </td>
                <td>
                  <Badge tone={u.status === 'ACTIVE' ? 'success' : 'error'}>{u.status}</Badge>
                </td>
                <td>
                  {u.status === 'ACTIVE' ? (
                    <Button variant="ghost" onClick={() => setStatus(u.id, 'SUSPENDED')}>
                      تعلیق
                    </Button>
                  ) : (
                    <Button variant="ghost" onClick={() => setStatus(u.id, 'ACTIVE')}>
                      فعال‌سازی
                    </Button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
    </Container>
  )
}
