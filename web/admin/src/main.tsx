// KHABAVAR — admin panel (admin.khabavar.ir).
//
// The API enforces RBAC per route (authorization.Require + the seeded permission
// matrix), so this app never decides permissions itself: it shows whatever the API
// allows and surfaces a 403 verbatim. That keeps the single source of truth in the
// seed (IAM §۱) instead of duplicating the matrix in the client.
//
// Screens live in ./screens (one file each). This module owns the shell: the auth
// boot, the nav, and the hash router.
import { useEffect, useMemo, useState } from 'react'
import { Button, Footer, Header } from '../../shared/components'
import {
  adminToken,
  completeOIDCLogin,
  setAdminToken,
} from '../../shared/api'
import { ArticleScreen } from './screens/ArticleScreen'
import { ArticlesScreen } from './screens/ArticlesScreen'
import { AuditScreen } from './screens/AuditScreen'
import { DashboardScreen } from './screens/DashboardScreen'
import { CategoriesScreen } from './screens/CategoriesScreen'
import { UsersScreen } from './screens/UsersScreen'
import { MediaScreen } from './screens/MediaScreen'
import { FulfillmentScreen } from './screens/FulfillmentScreen'
import { LoginScreen } from './screens/LoginScreen'
import { OrdersScreen } from './screens/OrdersScreen'
import { ProductsScreen } from './screens/ProductsScreen'
import { PricingScreen } from './screens/PricingScreen'
import { ReturnsScreen } from './screens/ReturnsScreen'
import { RolesScreen } from './screens/RolesScreen'
import { StockScreen } from './screens/StockScreen'
import { SuppliersScreen } from './screens/SuppliersScreen'
import { TopicsScreen } from './screens/TopicsScreen'
import { createRoot } from 'react-dom/client'
import { ProductDetailScreen } from './ProductDetail'
import { ErrorBoundary } from '../../shared/ErrorBoundary'
import '../../shared/tokens.css'

const NAV = [
  { label: 'داشبورد', href: '#/dashboard' },
  { label: 'سفارش‌ها', href: '#/orders' },
  { label: 'محصولات', href: '#/products' },
  { label: 'تأمین‌کنندگان', href: '#/suppliers' },
  { label: 'قیمت‌گذاری', href: '#/pricing' },
  { label: 'دسته‌بندی‌ها', href: '#/categories' },
  { label: 'رسانه', href: '#/media' },
  { label: 'انبار', href: '#/stock' },
  { label: 'مرجوعی‌ها', href: '#/returns' },
  { label: 'ارسال', href: '#/fulfillment' },
  { label: 'مقالات', href: '#/articles' },
  { label: 'موضوعات', href: '#/topics' },
  { label: 'Audit', href: '#/audit' },
  { label: 'کاربران', href: '#/users' },
  { label: 'نقش‌ها', href: '#/roles' },
]

function useHashRoute() {
  const [hash, setHash] = useState(() => window.location.hash || '#/orders')
  useEffect(() => {
    const onChange = () => setHash(window.location.hash || '#/orders')
    window.addEventListener('hashchange', onChange)
    return () => window.removeEventListener('hashchange', onChange)
  }, [])
  return hash
}






// formatAuditTime renders the audit timestamp in the reader's calendar and timezone. The raw
// ISO UTC string ("2026-11-27T20:31:03Z") is not readable for a Persian-speaking operator.

// auditDetail pulls the one or two fields that make an entry meaningful, without dumping the
// whole new_values blob into the list.

// productCreateMessage turns the API's machine error into something an operator can act on.
// The server message is English and names the constraint, not the fix.



// ReturnsScreen is the staff queue for return claims. The API had approve/reject/receive by id
// but no list, so a claim could only be handled by someone who already knew its id.


// A bar chart, drawn. Seven rectangles and two labels do not justify a charting library, and a
// canvas would be invisible to a screen reader — this SVG carries a name and the numbers are also
// rendered as a table.


// ── editorial ────────────────────────────────────────────────────────────────
//
// The backend owns the workflow. Each status admits a fixed set of transitions, and the panel
// offers exactly those: a button that cannot succeed is a button that teaches the editor the
// wrong model. The map below is the state machine from ADR-CONTENT-001, not a guess.


// Transcribed from allowedTransitions in internal/modules/content/content.go.
// scripts/audit-article-statuses.py fails the build if the two drift.







function App() {
  const hash = useHashRoute()
  const [authed, setAuthed] = useState(() => Boolean(adminToken()))
  const [booting, setBooting] = useState(() => new URL(window.location.href).searchParams.has('code'))
  const [bootError, setBootError] = useState<string | null>(null)

  useEffect(() => {
    if (!booting) return
    completeOIDCLogin()
      .then((ok) => ok && setAuthed(true))
      .catch((err: unknown) => setBootError(err instanceof Error ? err.message : 'ورود ناموفق بود.'))
      .finally(() => setBooting(false))
  }, [booting])
  const route = useMemo(() => {
    const segs = hash.replace(/^#\/?/, '').split('/').filter(Boolean)
    return { name: segs[0] || 'orders', param: segs[1] ? decodeURIComponent(segs[1]) : '' }
  }, [hash])

  if (!authed) {
    return (
      <div style={{ minHeight: '100%', display: 'flex', flexDirection: 'column' }}>
        <Header items={[]} />
        <main style={{ flex: 1 }}>
          <LoginScreen initialError={bootError} onAuthed={() => setAuthed(true)} />
        </main>
        <Footer />
      </div>
    )
  }

  let screen: JSX.Element
  switch (route.name) {
    case 'dashboard':
      screen = <DashboardScreen />
      break
    case 'products':
      screen = <ProductsScreen />
      break
    case 'product':
      screen = <ProductDetailScreen id={route.param} />
      break
    case 'stock':
      screen = <StockScreen />
      break
    case 'fulfillment':
      screen = <FulfillmentScreen />
      break
    case 'returns':
      screen = <ReturnsScreen />
      break
    case 'articles':
      screen = <ArticlesScreen />
      break
    case 'article':
      screen = <ArticleScreen id={route.param ?? ''} />
      break
    case 'topics':
      screen = <TopicsScreen />
      break
    case 'media':
      screen = <MediaScreen />
      break
    case 'categories':
      screen = <CategoriesScreen />
      break
    case 'users':
      screen = <UsersScreen />
      break
    case 'pricing':
      screen = <PricingScreen />
      break
    case 'suppliers':
      screen = <SuppliersScreen />
      break
    case 'audit':
      screen = <AuditScreen />
      break
    case 'roles':
      screen = <RolesScreen />
      break
    default:
      screen = <OrdersScreen />
  }

  return (
    <div style={{ minHeight: '100%', display: 'flex', flexDirection: 'column' }}>
      <Header items={NAV} />
      <main style={{ flex: 1 }}>{screen}</main>
      <div style={{ padding: '0 var(--kh-space-4)' }}>
        <Button
          variant="ghost"
          onClick={() => {
            setAdminToken('')
            setAuthed(false)
          }}
        >
          خروج
        </Button>
      </div>
      <Footer />
    </div>
  )
}

createRoot(document.getElementById('root')!).render(
  <ErrorBoundary>
    <App />
  </ErrorBoundary>,
)

// NewProductForm creates a DRAFT product and jumps to its detail page, where the
// publish gate, categories, variants and pricing live. The slug is derived from the
// title when left blank, and the API rejects a duplicate.
