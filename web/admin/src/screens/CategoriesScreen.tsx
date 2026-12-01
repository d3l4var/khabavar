// KHABAVAR admin panel — CategoriesScreen.
//
// The category tree is what the storefront navigates and what every product is filed under. The
// API has had GET and POST /admin/categories since the catalogue landed; the panel had no screen,
// so a category could only be created by calling the API by hand.
//
// There is no status machine here: a category is ACTIVE or not, and the tree carries it.
import { useState } from 'react'
import { Badge, Button, Card, Container, StateBlock, useAsync } from '../../../shared/components'
import {
  adminListCategories,
  adminCreateCategory,
  type AdminCategoryNode,
} from '../../../shared/api'

type FlatCategory = { id: string; name: string; slug: string; status: string; sort_order: number; depth: number }

// The tree comes back nested; the screen needs it flat once, with depth for indentation, and the
// create form needs the same list to pick a parent.
function flatten(nodes: AdminCategoryNode[], depth = 0): FlatCategory[] {
  const out: FlatCategory[] = []
  for (const n of nodes) {
    out.push({ id: n.id, name: n.name, slug: n.slug, status: n.status, sort_order: n.sort_order, depth })
    if (n.children && n.children.length > 0) {
      out.push(...flatten(n.children, depth + 1))
    }
  }
  return out
}

export function CategoriesScreen() {
  const [creating, setCreating] = useState(false)
  const [form, setForm] = useState({ name: '', slug: '', parent_id: '', description: '' })
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<string | null>(null)
  const tree = useAsync(() => adminListCategories(), [])
  const flat = flatten(tree.data?.data ?? [])

  const create = async () => {
    setBusy(true)
    setMsg(null)
    try {
      await adminCreateCategory({
        name: form.name.trim(),
        slug: form.slug.trim(),
        parent_id: form.parent_id || undefined,
        description: form.description.trim() || undefined,
      })
      setForm({ name: '', slug: '', parent_id: '', description: '' })
      setCreating(false)
      tree.retry()
    } catch (e) {
      setMsg(e instanceof Error ? e.message : 'ایجاد دسته ناموفق بود.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Container>
      <h1 style={{ marginTop: 'var(--kh-space-5)' }}>دسته‌بندی‌ها</h1>
      <div style={{ display: 'flex', gap: 'var(--kh-space-2)', marginBottom: 'var(--kh-space-4)' }}>
        <Button variant="primary" onClick={() => setCreating((v) => !v)}>
          دستهٔ جدید
        </Button>
      </div>

      {creating ? (
        <Card>
          <div style={{ display: 'grid', gap: 'var(--kh-space-2)', maxWidth: 480 }}>
            <label htmlFor="cat-name">نام</label>
            <input id="cat-name" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
            <label htmlFor="cat-slug">اسلاگ</label>
            <input
              id="cat-slug"
              value={form.slug}
              onChange={(e) => setForm({ ...form, slug: e.target.value })}
              placeholder="mattresses"
            />
            <label htmlFor="cat-parent">دستهٔ والد (اختیاری)</label>
            <select
              id="cat-parent"
              value={form.parent_id}
              onChange={(e) => setForm({ ...form, parent_id: e.target.value })}
            >
              <option value="">— بدون والد (ریشه) —</option>
              {flat.map((c) => (
                <option key={c.id} value={c.id}>
                  {'—'.repeat(c.depth)} {c.name}
                </option>
              ))}
            </select>
            <label htmlFor="cat-desc">توضیح (اختیاری)</label>
            <input
              id="cat-desc"
              value={form.description}
              onChange={(e) => setForm({ ...form, description: e.target.value })}
            />
            {msg ? <StateBlock kind="error" message={msg} /> : null}
            <Button variant="primary" onClick={create} disabled={busy || !form.name.trim() || !form.slug.trim()}>
              {busy ? 'در حال ایجاد…' : 'ایجاد'}
            </Button>
          </div>
        </Card>
      ) : null}

      {tree.loading ? <StateBlock kind="loading" /> : null}
      {tree.error ? <StateBlock kind="error" message={tree.error} onRetry={tree.retry} /> : null}
      {tree.data && flat.length === 0 ? <StateBlock kind="empty" message="دسته‌بندی‌ای ثبت نشده است." /> : null}
      {flat.length > 0 ? (
        <table style={{ width: '100%', borderCollapse: 'collapse' }}>
          <thead>
            <tr style={{ textAlign: 'start', color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>
              <th>نام</th>
              <th>اسلاگ</th>
              <th>وضعیت</th>
              <th>ترتیب</th>
            </tr>
          </thead>
          <tbody>
            {flat.map((c) => (
              <tr key={c.id} style={{ borderTop: '1px solid var(--kh-border)' }}>
                <td style={{ padding: 'var(--kh-space-2)', paddingInlineStart: `${c.depth * 1.5}rem` }}>{c.name}</td>
                <td style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>/{c.slug}</td>
                <td>
                  <Badge tone={c.status === 'ACTIVE' ? 'success' : 'neutral'}>{c.status}</Badge>
                </td>
                <td style={{ color: 'var(--kh-text-muted)', fontSize: 'var(--kh-text-sm)' }}>{c.sort_order}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
    </Container>
  )
}
