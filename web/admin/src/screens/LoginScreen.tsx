// KHABAVAR admin panel — LoginScreen.
//
// Lifted verbatim out of main.tsx (C.2 prep): one screen per file, so the remaining
// panel screens do not grow a 1300-line module.
import { useState } from 'react'
import { Button, Container, StateBlock } from '../../../shared/components'
import {
  beginOIDCLogin,
} from '../../../shared/api'

export function LoginScreen({ initialError, onAuthed }: { initialError?: string | null; onAuthed: () => void }) {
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
